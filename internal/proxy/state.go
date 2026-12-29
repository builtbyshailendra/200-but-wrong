package proxy

import (
	"bufio"
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/builtbyshailendra/200-but-wrong/internal/budget"
)

// Stopped is the verdict if a person ends the release.
const Stopped = "stopped"

// event is a line in the log. With the coins and the scores, anybody can work out the whole release again.
type event struct {
	At      time.Time     `json:"at"`
	Rules   *budget.Rules `json:"rules,omitempty"`
	Old     *Version      `json:"old,omitempty"`
	To      *Version      `json:"to,omitempty"`
	N       *int          `json:"n,omitempty"` // number of the conversation
	Coin    *float64      `json:"coin,omitempty"`
	Share   *float64      `json:"share,omitempty"`
	New     *bool         `json:"new,omitempty"` // it goes to the new version
	Kind    string        `json:"kind,omitempty"`
	Name    string        `json:"name,omitempty"`
	Score   *float64      `json:"score,omitempty"`
	Lost    bool          `json:"lost,omitempty"`
	Why     string        `json:"why,omitempty"`
	Verdict string        `json:"verdict,omitempty"`
	Settled int           `json:"settled,omitempty"` // conversations before the verdict
}

type journal struct {
	mu   sync.Mutex
	file *os.File
}

func (j *journal) write(e event) {
	if j == nil {
		return
	}
	e.At = time.Now()
	line, _ := json.Marshal(e)
	j.mu.Lock()
	defer j.mu.Unlock()
	if _, err := j.file.Write(append(line, '\n')); err != nil {
		log.Printf("Can't write the log: %v", err)
	}
}

// resume reads the log, if there is one, and plays the release again up to where it was.
func (s *Server) resume() error {
	if s.Log == "" {
		return nil
	}
	old, err := os.ReadFile(s.Log)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(old) > 0 && old[len(old)-1] != '\n' { // it stopped in the middle of a line
		old = old[:bytes.LastIndexByte(old, '\n')+1]
		if err := os.Truncate(s.Log, int64(len(old))); err != nil {
			return err
		}
	}
	lines := bufio.NewScanner(bytes.NewReader(old))
	lines.Buffer(nil, 1<<20)
	for n := 1; lines.Scan(); n++ {
		var e event
		if err := json.Unmarshal(lines.Bytes(), &e); err != nil {
			return fmt.Errorf("line %d of %s: %w", n, s.Log, err)
		}
		if err := s.again(e, n); err != nil {
			return fmt.Errorf("line %d of %s: %w", n, s.Log, err)
		}
	}
	file, err := os.OpenFile(s.Log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	s.journal = &journal{file: file}
	if len(old) == 0 {
		s.journal.write(event{Rules: &s.Rules, Old: &s.Old, To: &s.New})
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range slices.Sorted(mapKeys(s.numbers)) {
		if t := s.numbers[n]; s.Wait > 0 {
			t.timer = time.AfterFunc(s.Wait, func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.close(t)
			})
		} else { // the answer was on its way when the server stopped
			t.hungUp = true
			s.close(t)
		}
	}
	return nil
}

func mapKeys(m map[int]*talk) func(func(int) bool) {
	return func(yield func(int) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func (s *Server) again(e event, line int) error {
	switch {
	case line == 1:
		if e.Rules == nil || *e.Rules != s.Rules || !same(e.Old, &s.Old) || !same(e.To, &s.New) {
			return errors.New("this is the log of another release. Use a new file")
		}
		s.started = e.At
	case e.Coin != nil && e.N != nil && e.Share != nil && e.New != nil:
		share := s.book.Share()
		number, toNew := s.book.Next(*e.Coin, e.Kind)
		if number != *e.N || toNew != *e.New || math.Abs(share-*e.Share) > 1e-9 {
			return errors.New("the release doesn't come out as it did before")
		}
		t := s.begin(number, toNew, e.Kind)
		if t.seen = e.At; e.Name != "" {
			t.sticky = true
			s.name(t, e.Name)
		}
	case e.N != nil && e.Score != nil:
		if t := s.numbers[*e.N]; t != nil {
			s.settle(t, *e.Score, e.Lost, e.Why, e.At)
		}
	case e.N != nil && e.Name != "":
		if t := s.numbers[*e.N]; t != nil {
			s.name(t, e.Name)
		}
	case e.Verdict == Stopped:
		s.book.Verdict = Stopped
		s.ended = e.At
	}
	return nil
}

func same(a, b *Version) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// end tells everybody.
func (s *Server) end(at time.Time) {
	s.ended = at
	if s.journal == nil && s.Log != "" {
		return // this is old news from the log
	}
	s.journal.write(event{Verdict: s.book.Verdict, Settled: s.book.Settled})
	text := s.text()
	log.Print(text)
	if s.Tell != "" {
		go func() {
			body, _ := json.Marshal(map[string]string{"text": text}) // as Slack and others want it
			res, err := s.client.Post(s.Tell, "application/json", bytes.NewReader(body))
			if err != nil {
				log.Printf("Can't tell the verdict to %s: %v", s.Tell, err)
				return
			}
			res.Body.Close()
			if res.StatusCode >= 300 {
				log.Printf("Can't tell the verdict to %s: status %d", s.Tell, res.StatusCode)
			}
		}()
	}
}

// text says in words how it is going.
func (s *Server) text() string {
	b := s.book
	hundred := math.Round(1000*b.Best()) / 10
	guess := fmt.Sprintf("The best guess is %.1f more wrong answers in 100.", hundred)
	if hundred <= 0 {
		guess = fmt.Sprintf("The best guess is %.1f fewer wrong answers in 100.", -hundred)
	}
	after := fmt.Sprintf("after %d conversations, %d of them with the new version", b.Settled, b.Taken)
	switch b.Verdict {
	case budget.Ship:
		return fmt.Sprintf("Ship it: %s, it's clear that the new version makes less than %g more mistakes in 100 than the old one. %s", after, 100*b.Margin, guess)
	case budget.Worse:
		return fmt.Sprintf("Go back: %s, it's clear that the new version is worse. %s", after, guess)
	case budget.Spent:
		return fmt.Sprintf("Go back: %s, the rest of the budget won't be enough to prove that the new version is fine. %s", after, guess)
	case Stopped:
		return fmt.Sprintf("Stopped by hand %s. %s", after, guess)
	}
	return fmt.Sprintf("Still running, %s. %s The new version gets %.0f%% of the conversations.", after, guess, 100*b.Share())
}

// status is what GET /release says.
type status struct {
	Verdict string       `json:"verdict"`
	Text    string       `json:"text"`
	Rules   budget.Rules `json:"rules"`
	Share   float64      `json:"share"`
	Settled int          `json:"settled"`
	Waiting int          `json:"waiting"`
	Sent    float64      `json:"sent"`
	Low     float64      `json:"low"`
	Best    float64      `json:"best"`
	High    float64      `json:"high"`
	Old     totals       `json:"old"`
	New     totals       `json:"new"`
	Path    []point      `json:"path"`
	Wrong   []mistake    `json:"wrong"`
	Started time.Time    `json:"started"`
	Ended   *time.Time   `json:"ended,omitempty"`
}

func (s *Server) status() status {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.book
	x := status{b.Verdict, s.text(), s.Rules, b.Share(), b.Settled, len(s.numbers), b.Sent, b.Low, b.Best() * b.Sent, b.High,
		s.totals[0], s.totals[1], slices.Clone(s.path), slices.Clone(s.wrong), s.started, nil}
	if !s.ended.IsZero() {
		x.Ended = &s.ended
	}
	return x
}

func (s *Server) release(w http.ResponseWriter, r *http.Request) { reply(w, 200, s.status()) }

func reply(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(value)
}

func (s *Server) allowed(w http.ResponseWriter, r *http.Request) bool {
	if s.Key == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.Key)) == 1 {
		return true
	}
	reply(w, http.StatusUnauthorized, map[string]string{"error": "This needs the operator's key."})
	return false
}

func (s *Server) scores(w http.ResponseWriter, r *http.Request) {
	if !s.allowed(w, r) {
		return
	}
	var x struct {
		ID    string   `json:"id"`
		Score *float64 `json:"score"`
		Why   string   `json:"why"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&x); err != nil || x.ID == "" || x.Score == nil || !(*x.Score >= 0 && *x.Score <= 1) {
		reply(w, http.StatusBadRequest, map[string]string{"error": `Send {"id": "...", "score": 0.5}, with the id of an answer or the name of a conversation, and a score from 0 to 1.`})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.talks[x.ID]
	if t == nil || t.done {
		reply(w, http.StatusNotFound, map[string]string{"error": "There is no such conversation, or it has its score already. Use --wait to leave more time for scores."})
		return
	}
	t.score, t.why = *x.Score, x.Why
	s.close(t)
	reply(w, 200, map[string]string{"text": s.text()})
}

func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	if !s.allowed(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.book.Verdict != "" {
		reply(w, http.StatusConflict, map[string]string{"error": "It's over already.", "text": s.text()})
		return
	}
	s.book.Verdict = Stopped
	s.end(time.Now())
	reply(w, 200, map[string]string{"text": s.text()})
}

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	x := s.status()
	var out strings.Builder
	put := func(name, kind, help string, values ...any) {
		fmt.Fprintf(&out, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
		for i := 0; i < len(values); i += 2 {
			fmt.Fprintf(&out, "%s%s %v\n", name, values[i], values[i+1])
		}
	}
	old, new := `{version="old"}`, `{version="new"}`
	put("release_conversations_total", "counter", "Conversations that each version got.", old, x.Old.Conversations, new, x.New.Conversations)
	put("release_scored_total", "counter", "Conversations with a score.", old, x.Old.Scored, new, x.New.Scored)
	put("release_scores_total", "counter", "Sum of the scores, from 0 to 1 each.", old, x.Old.Scores, new, x.New.Scores)
	put("release_failed_requests_total", "counter", "Requests that didn't get a 200.", old, x.Old.Failed, new, x.New.Failed)
	put("release_waiting", "gauge", "Conversations without a score so far.", "", x.Waiting)
	put("release_share", "gauge", "The new version's share of the conversations.", "", x.Share)
	put("release_extra_wrong_answers", "gauge", "What the new version has cost so far.", `{bound="low"}`, x.Low, `{bound="best"}`, x.Best, `{bound="high"}`, x.High)
	put("release_budget", "gauge", "What it may cost.", "", x.Rules.Budget)
	var verdicts []any
	for _, v := range []string{budget.Ship, budget.Worse, budget.Spent, Stopped} {
		verdicts = append(verdicts, fmt.Sprintf("{verdict=%q}", v), which(x.Verdict == v))
	}
	put("release_verdict", "gauge", "How the release ended.", verdicts...)
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	io.WriteString(w, out.String())
}
