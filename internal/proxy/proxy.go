// Package proxy stands between a program and two versions of an AI, and decides which one answers.
package proxy

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/builtbyshailendra/200-but-wrong/internal/budget"
)

// Version is one of the two. They may differ in the model, in the prompt, in the settings, or in where they run.
type Version struct {
	URL    string          `json:"url"`              // of an API like that of OpenAI, up to /v1
	Body   json.RawMessage `json:"body,omitempty"`   // fields to set in each request, like {"model": "..."}
	Prompt string          `json:"prompt,omitempty"` // to use instead of the system prompt in the request
	Key    string          `json:"-"`                // to use instead of the caller's
}

// Config is what the server needs to know.
type Config struct {
	Old, New Version
	Rules    budget.Rules
	Wait     time.Duration // how long after the last answer of a conversation a score can come
	Unknown  bool          // no score by then means that nobody knows, and not that all is well
	Judge    string        // a URL that gives a score for each answer
	Tell     string        // a URL that gets the verdict
	Key      string        // needed to send scores or to stop the release, if it isn't empty
	Log      string        // a file with everything that happened
	Page     http.Handler  // for people
}

// Server is a running release.
type Server struct {
	Config
	client *http.Client
	others *httputil.ReverseProxy
	mux    *http.ServeMux

	mu      sync.Mutex
	book    *budget.Book
	journal *journal
	talks   map[string]*talk // by the name of the conversation, and by the id of each answer
	numbers map[int]*talk    // those without a score, by the number in the book
	sweep   int              // tidy up when there are this many names
	kinds   map[string]bool
	totals  [2]totals
	path    []point
	wrong   []mistake
	started time.Time
	ended   time.Time
}

// talk is one conversation.
type talk struct {
	number int
	toNew  bool
	names  []string
	sticky bool // the caller gave it a name, so there can be more to come
	kind   string
	score  float64 // the worst so far, or -1
	why    string
	hungUp bool
	done   bool
	timer  *time.Timer
	seen   time.Time
}

type totals struct {
	Conversations int     `json:"conversations"`
	Scores        float64 `json:"scores"`
	Scored        int     `json:"scored"`
	Failed        int     `json:"failed"` // requests without a 200
}

type point struct {
	Settled int     `json:"n"`
	Sent    float64 `json:"sent"`
	Low     float64 `json:"low"`
	High    float64 `json:"high"`
	Best    float64 `json:"best"`
}

type mistake struct {
	At    time.Time `json:"at"`
	ToNew bool      `json:"new"`
	Kind  string    `json:"kind,omitempty"`
	Why   string    `json:"why"`
}

// New starts a release, or goes on with the one in the log.
func New(c Config) (*Server, error) {
	c.Rules = c.Rules.Usual()
	for _, v := range []*Version{&c.Old, &c.New} {
		u, err := url.Parse(v.URL)
		if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
			return nil, fmt.Errorf("%q is not a web address", v.URL)
		}
		v.URL = strings.TrimRight(v.URL, "/")
		if v.Body != nil && json.Unmarshal(v.Body, &map[string]json.RawMessage{}) != nil {
			return nil, fmt.Errorf("the fields to set must be a JSON object, and this is not one: %s", v.Body)
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 5 * time.Minute
	transport.MaxIdleConnsPerHost = 64
	s := &Server{Config: c, client: &http.Client{Transport: transport}, mux: http.NewServeMux(),
		book: budget.New(c.Rules), talks: map[string]*talk{}, numbers: map[int]*talk{}, sweep: 10000, kinds: map[string]bool{}, started: time.Now(), path: []point{{}}}
	s.others = &httputil.ReverseProxy{Transport: transport, Rewrite: func(r *httputil.ProxyRequest) {
		v := s.Old
		if s.verdict() == budget.Ship {
			v = s.New
		}
		u, _ := url.Parse(v.URL + strings.TrimPrefix(r.In.URL.EscapedPath(), "/v1"))
		u.RawQuery = r.In.URL.RawQuery
		r.Out.URL, r.Out.Host = u, ""
		if v.Key != "" {
			r.Out.Header.Set("Authorization", "Bearer "+v.Key)
		}
	}}
	if err := s.resume(); err != nil {
		return nil, err
	}
	s.mux.HandleFunc("POST /v1/chat/completions", s.chat)
	s.mux.Handle("/v1/", s.others)
	s.mux.HandleFunc("POST /scores", s.scores)
	s.mux.HandleFunc("POST /stop", s.stop)
	s.mux.HandleFunc("GET /release", s.release)
	s.mux.HandleFunc("GET /metrics", s.metrics)
	if c.Page != nil {
		s.mux.Handle("/", c.Page)
	}
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func (s *Server) verdict() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.book.Verdict
}

// open finds the conversation of a request, or starts one.
func (s *Server) open(name, kind string) *talk {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.talks[name]
	switch {
	case name != "" && t != nil:
		if s.over() {
			t.toNew = false // it's over for the new version, and for those who were talking to it as well
		}
	case s.book.Verdict != "":
		t = &talk{number: -1, toNew: s.book.Verdict == budget.Ship, done: true}
	default:
		if len(s.kinds) > 1000 && !s.kinds[kind] {
			kind = "" // that isn't a kind any more
		}
		coin, share := rand.Float64(), s.book.Share()
		number, toNew := s.book.Next(coin, kind)
		t = s.begin(number, toNew, kind)
		s.journal.write(event{N: &number, Coin: &coin, Share: &share, New: &toNew, Kind: kind, Name: name})
	}
	if name != "" && !t.sticky {
		t.sticky = true
		s.name(t, name)
	}
	t.seen = time.Now()
	if t.timer != nil {
		t.timer.Stop()
	}
	return t
}

// over says whether the new version is out.
func (s *Server) over() bool { return s.book.Verdict != "" && s.book.Verdict != budget.Ship }

func (s *Server) begin(number int, toNew bool, kind string) *talk {
	t := &talk{number: number, toNew: toNew, kind: kind, score: -1, seen: time.Now()}
	s.numbers[number] = t
	s.kinds[kind] = true
	s.totals[which(toNew)].Conversations++
	return t
}

func (s *Server) name(t *talk, name string) {
	if len(t.names) == 200 {
		return
	}
	s.talks[name] = t
	t.names = append(t.names, name)
	if len(s.talks) > s.sweep {
		for _, old := range s.talks {
			if time.Since(old.seen) > 24*time.Hour {
				s.forget(old)
			}
		}
		s.sweep = 10000 + 2*len(s.talks)
	}
}

func (s *Server) forget(t *talk) {
	for _, name := range t.names {
		delete(s.talks, name)
	}
	t.names = nil
}

func which(toNew bool) int {
	if toNew {
		return 1
	}
	return 0
}

func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
	fields := map[string]json.RawMessage{}
	if err != nil || json.Unmarshal(body, &fields) != nil {
		refuse(w, http.StatusBadRequest, "The request is not a JSON object.")
		return
	}
	var q question
	json.Unmarshal(body, &q)
	t := s.open(cut(r.Header.Get("X-Conversation")), cut(r.Header.Get("X-Kind")))
	s.mu.Lock()
	toNew := t.toNew
	s.mu.Unlock()

	res, err := s.ask(r, fields, toNew)
	if r.Context().Err() != nil {
		if err == nil {
			res.Body.Close()
		}
		s.hungUp(t)
		return
	}
	failed := ""
	if err != nil {
		failed = "no answer: " + err.Error()
	} else if res.StatusCode != http.StatusOK {
		failed = fmt.Sprintf("the answer has status %d", res.StatusCode)
	}
	if failed != "" {
		s.mu.Lock()
		s.totals[which(toNew)].Failed++
		s.mu.Unlock()
		s.grade(t, 0, failed)
		if toNew { // the caller shouldn't suffer from it
			if res != nil {
				res.Body.Close()
			}
			res, err = s.ask(r, fields, false)
			toNew = false
		}
		if err != nil {
			refuse(w, http.StatusBadGateway, "The model can't be reached.")
			return
		}
	}
	defer res.Body.Close()
	for name, values := range res.Header {
		if name != "Content-Length" && name != "Connection" && name != "Transfer-Encoding" {
			w.Header()[name] = values
		}
	}
	w.Header().Set("X-Version", [2]string{"old", "new"}[which(toNew)])
	w.WriteHeader(res.StatusCode)
	a, err := relay(w, res)
	s.mu.Lock()
	if a.ID != "" && !t.done && s.Wait > 0 { // the caller can use it to send a score
		s.name(t, a.ID)
		s.journal.write(event{N: &t.number, Name: a.ID})
	}
	s.mu.Unlock()
	switch {
	case failed != "": // it has its score
	case r.Context().Err() != nil:
		s.hungUp(t)
	case err != nil:
		s.grade(t, 0, "the answer broke off")
	default:
		if wrong := problem(q, a); wrong != "" {
			s.grade(t, 0, wrong)
		} else if s.Judge != "" {
			go func() { s.grade(t, s.judged(t, body, a), "the judge says so") }()
		} else {
			s.grade(t, -1, "")
		}
	}
}

func cut(s string) string { return s[:min(len(s), 200)] }

// refuse answers like the API that the caller expects.
func refuse(w http.ResponseWriter, code int, message string) {
	reply(w, code, map[string]any{"error": map[string]string{"message": message}})
}

// ask sends the request to one of the versions.
func (s *Server) ask(r *http.Request, fields map[string]json.RawMessage, toNew bool) (*http.Response, error) {
	v := s.Old
	if toNew {
		v = s.New
	}
	out := map[string]json.RawMessage{}
	for k, x := range fields {
		out[k] = x
	}
	if v.Body != nil {
		json.Unmarshal(v.Body, &out)
	}
	if v.Prompt != "" {
		var messages []json.RawMessage
		json.Unmarshal(out["messages"], &messages)
		system, _ := json.Marshal(map[string]string{"role": "system", "content": v.Prompt})
		keep := []json.RawMessage{system}
		for _, m := range messages {
			var role struct{ Role string }
			if json.Unmarshal(m, &role); role.Role != "system" && role.Role != "developer" {
				keep = append(keep, m)
			}
		}
		out["messages"], _ = json.Marshal(keep)
	}
	body, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(r.Context(), "POST", v.URL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for name, values := range r.Header {
		switch name {
		case "Content-Length", "Connection", "Accept-Encoding", "X-Conversation", "X-Kind":
		default:
			req.Header[name] = values
		}
	}
	req.Header.Set("Content-Type", "application/json")
	if v.Key != "" {
		req.Header.Set("Authorization", "Bearer "+v.Key)
	}
	res, err := s.client.Do(req)
	if e := (*url.Error)(nil); errors.As(err, &e) {
		err = e.Err // without the address
	}
	return res, err
}

// relay hands the answer to the caller, piece by piece if it comes like that, and keeps a copy.
func relay(w http.ResponseWriter, res *http.Response) (a answer, err error) {
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		body, err := io.ReadAll(res.Body)
		w.Write(body)
		a.add(body)
		return a, err
	}
	flush := http.NewResponseController(w)
	lines := bufio.NewReader(res.Body)
	whole := false
	for {
		line, err := lines.ReadBytes('\n')
		if len(line) > 0 {
			w.Write(line)
			if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
				data = bytes.TrimSpace(data)
				whole = whole || string(data) == "[DONE]"
				a.add(data)
			}
			if lines.Buffered() == 0 {
				flush.Flush()
			}
		}
		if err == io.EOF && (whole || a.End != "") {
			return a, nil
		}
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		if err != nil {
			return a, err
		}
	}
}

// judged asks somebody else how good the answer is. It returns -1 if there is no score.
func (s *Server) judged(t *talk, request []byte, a answer) float64 {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	body, _ := json.Marshal(map[string]any{"id": a.ID, "kind": t.kind, "request": json.RawMessage(request),
		"answer": map[string]any{"text": a.Text, "calls": a.Calls}})
	req, err := http.NewRequestWithContext(ctx, "POST", s.Judge, bytes.NewReader(body))
	if err == nil {
		req.Header.Set("Content-Type", "application/json")
		var res *http.Response
		if res, err = s.client.Do(req); err == nil {
			defer res.Body.Close()
			var said struct{ Score *float64 }
			if err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&said); err == nil && said.Score != nil && *said.Score >= 0 && *said.Score <= 1 {
				return *said.Score
			}
			err = cmp.Or(err, fmt.Errorf("status %d, and no score from 0 to 1", res.StatusCode))
		}
	}
	log.Printf("The judge didn't say how good an answer is: %v", err)
	return -1
}

// hungUp is for callers that didn't wait for the answer. Nobody knows how good it was.
func (s *Server) hungUp(t *talk) {
	s.mu.Lock()
	t.hungUp = true
	s.mu.Unlock()
	s.grade(t, -1, "")
}

// grade takes a score for one answer. The worst answer counts for the whole conversation. Without a score, it is -1.
func (s *Server) grade(t *talk, score float64, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.done {
		return
	}
	if score >= 0 && (t.score < 0 || score < t.score) {
		t.score, t.why = score, why
	}
	if t.score == 0 || s.Wait == 0 {
		s.close(t)
		return
	}
	if t.timer != nil {
		t.timer.Stop()
	}
	t.timer = time.AfterFunc(s.Wait, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if time.Since(t.seen) >= s.Wait {
			s.close(t)
		}
	})
}

// close writes the conversation into the book.
func (s *Server) close(t *talk) {
	if t.done {
		return
	}
	lost := t.score < 0 && (s.Unknown || s.Judge != "" || t.hungUp)
	if t.score < 0 && !lost {
		t.score = 1 // no news is good news
	}
	s.journal.write(event{N: &t.number, Score: &t.score, Lost: lost, Why: t.why})
	s.settle(t, t.score, lost, t.why, time.Now())
}

func (s *Server) settle(t *talk, score float64, lost bool, why string, at time.Time) {
	t.done = true
	if t.timer != nil {
		t.timer.Stop()
	}
	delete(s.numbers, t.number)
	if !t.sticky {
		s.forget(t)
	}
	before := s.book.Verdict
	if lost {
		s.book.Lost(t.number)
	} else {
		s.book.Score(t.number, score)
		x := &s.totals[which(t.toNew)]
		x.Scored++
		x.Scores += score
		if score < 0.5 {
			s.wrong = append(s.wrong, mistake{at, t.toNew, t.kind, cmp.Or(why, "it got a low score")})
			if len(s.wrong) > 50 {
				s.wrong = s.wrong[len(s.wrong)-50:]
			}
		}
	}
	if last := s.path[len(s.path)-1]; last.Settled < s.book.Settled {
		s.path = append(s.path, point{s.book.Settled, s.book.Sent, s.book.Low, s.book.High, s.book.Best() * s.book.Sent})
		if len(s.path) > 1000 { // every other one will do
			for i := 0; 2*i < len(s.path); i++ {
				s.path[i] = s.path[2*i]
			}
			s.path = append(s.path[:len(s.path)/2], s.path[len(s.path)-1])
		}
	}
	if before == "" && s.book.Verdict != "" {
		s.end(at)
	}
}
