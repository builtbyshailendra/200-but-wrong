package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/builtbyshailendra/200-but-wrong/internal/budget"
)

// model is a server that answers as it is told.
func model(t *testing.T, answer http.HandlerFunc) string {
	s := httptest.NewServer(answer)
	t.Cleanup(s.Close)
	return s.URL + "/v1"
}

func says(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, chat(text, "stop")) }
}

var ids atomic.Int64

func chat(text, end string) string {
	raw, _ := json.Marshal(text)
	return fmt.Sprintf(`{"id":"answer-%d","choices":[{"index":0,"message":{"role":"assistant","content":%s},"finish_reason":"%s"}]}`, ids.Add(1), raw, end)
}

func start(t *testing.T, c Config) (*Server, string) {
	t.Helper()
	c.Page = http.NotFoundHandler()
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(s)
	t.Cleanup(h.Close)
	return s, h.URL
}

func post(t *testing.T, url, body string, headers ...string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out), res.Header
}

const hello = `{"model":"m","messages":[{"role":"system","content":"Be kind."},{"role":"user","content":"Hello"}]}`

// The whole story: many people at once, a new version that cuts one in four answers short, and a server that restarts.
func TestABadVersionGoesBack(t *testing.T) {
	old := model(t, says("All of it."))
	bad := model(t, func(w http.ResponseWriter, r *http.Request) {
		if rand.IntN(4) == 0 {
			fmt.Fprint(w, chat("Only a pa", "length"))
		} else {
			fmt.Fprint(w, chat("All of it.", "stop"))
		}
	})
	told := make(chan string, 1)
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		told <- string(body)
	}))
	defer slack.Close()
	c := Config{Old: Version{URL: old}, New: Version{URL: bad}, Rules: budget.Rules{Budget: 50}, Log: filepath.Join(t.TempDir(), "log"), Tell: slack.URL}
	s, url := start(t, c)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			for range 100 {
				if code, _, _ := post(t, url+"/v1/chat/completions", hello); code != 200 {
					t.Errorf("status %d", code)
				}
			}
		})
	}
	wg.Wait()
	x := s.status()
	if x.Verdict != budget.Worse || x.Share != 0 || x.Low <= 0 || x.High > 50 {
		t.Fatalf("%s (%.1f to %.1f)", x.Text, x.Low, x.High)
	}
	if x.New.Conversations > 700 || len(x.Wrong) == 0 || x.Wrong[0].Why != "the answer is cut off" || !x.Wrong[0].ToNew {
		t.Errorf("%+v %+v", x.New, x.Wrong)
	}
	if text := <-told; !strings.Contains(text, "Go back") {
		t.Errorf("the team was told %s", text)
	}
	if _, _, h := post(t, url+"/v1/chat/completions", hello); h.Get("X-Version") != "old" {
		t.Error("after the verdict, the new version still gets questions")
	}
	c.Tell = ""
	again, _ := start(t, c)
	y := again.status()
	if y.Verdict != x.Verdict || y.Low != x.Low || y.High != x.High || y.Settled != x.Settled || y.New.Scored != x.New.Scored || len(y.Path) != len(x.Path) {
		t.Errorf("before the restart: %s\nafter: %s", x.Text, y.Text)
	}
	c.Rules.Budget = 51
	if _, err := New(c); err == nil {
		t.Error("the log of another release was accepted")
	}
}

func TestAGoodVersionIsShipped(t *testing.T) {
	s, url := start(t, Config{Old: Version{URL: model(t, says("yes"))}, New: Version{URL: model(t, says("also yes"))}, Rules: budget.Rules{Margin: 0.2}})
	for range 300 {
		post(t, url+"/v1/chat/completions", hello)
	}
	if x := s.status(); x.Verdict != budget.Ship || x.Share != 1 {
		t.Fatal(x.Text)
	}
	if _, body, h := post(t, url+"/v1/chat/completions", hello); h.Get("X-Version") != "new" || !strings.Contains(body, "also yes") {
		t.Error("after the verdict, the old version still answers")
	}
}

func TestWhatTheVersionsGet(t *testing.T) {
	var got sync.Map
	listen := func(name string) string {
		return model(t, func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			got.Store(name, r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization")+" "+string(body))
			fmt.Fprint(w, chat("ok", "stop"))
		})
	}
	_, url := start(t, Config{Old: Version{URL: listen("old")},
		New: Version{URL: listen("new") + "/", Body: json.RawMessage(`{"model":"m2","temperature":0}`), Prompt: "Be brief.", Key: "k2"}})
	for range 60 {
		post(t, url+"/v1/chat/completions", hello, "Authorization", "Bearer caller", "X-Kind", "greeting")
	}
	want := map[string]string{
		"old": `POST /v1/chat/completions Bearer caller {"messages":[{"role":"system","content":"Be kind."},{"role":"user","content":"Hello"}],"model":"m"}`,
		"new": `POST /v1/chat/completions Bearer k2 {"messages":[{"content":"Be brief.","role":"system"},{"role":"user","content":"Hello"}],"model":"m2","temperature":0}`,
	}
	for name, w := range want {
		if g, _ := got.Load(name); g != w {
			t.Errorf("%s got\n%v\nand not\n%s", name, g, w)
		}
	}
	post(t, url+"/v1/embeddings?x=1", `{"input":"a"}`)
	if g, _ := got.Load("old"); g != `POST /v1/embeddings?x=1  {"input":"a"}` {
		t.Errorf("another request arrived as %v", g)
	}
	if code, _, _ := post(t, url+"/v1/chat/completions", `[1]`); code != 400 {
		t.Errorf("nonsense got status %d", code)
	}
}

func TestAStreamArrivesPieceByPiece(t *testing.T) {
	next := make(chan bool)
	broken := atomic.Bool{}
	upstream := model(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"s1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"One\"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-next
		if !broken.Load() {
			fmt.Fprint(w, "data: {\"id\":\"s1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\" two\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		}
	})
	s, url := start(t, Config{Old: Version{URL: upstream}, New: Version{URL: upstream}})
	for i, want := range []float64{1, 0} {
		broken.Store(want == 0)
		res, err := http.Post(url+"/v1/chat/completions", "application/json", strings.NewReader(`{"stream":true,"messages":[]}`))
		if err != nil {
			t.Fatal(err)
		}
		first := make([]byte, 4096)
		n, _ := res.Body.Read(first)
		if !strings.Contains(string(first[:n]), "One") || strings.Contains(string(first[:n]), "two") {
			t.Errorf("the first piece is %q", first[:n])
		}
		next <- true
		rest, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if (want == 1) != strings.HasSuffix(string(rest), "data: [DONE]\n\n") {
			t.Errorf("the rest is %q", rest)
		}
		until(t, func() bool { return s.status().Settled == i+1 })
		if x := s.status(); x.Old.Scores+x.New.Scores != 1 {
			t.Errorf("%d answers got %v points", i+1, x.Old.Scores+x.New.Scores)
		}
	}
}

func until(t *testing.T, done func() bool) {
	t.Helper()
	for range 400 {
		if done() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("this never happened")
}

func TestTheOldVersionHelpsOut(t *testing.T) {
	gone := httptest.NewServer(nil)
	gone.Close()
	for name, new := range map[string]string{
		"nobody is there":   gone.URL + "/v1",
		"it is overloaded":  model(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "later", http.StatusServiceUnavailable) }),
		"it wants no tools": model(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no tools", 400) }),
	} {
		s, url := start(t, Config{Old: Version{URL: model(t, says("yes"))}, New: Version{URL: new}})
		for range 200 {
			if code, body, _ := post(t, url+"/v1/chat/completions", hello); code != 200 || !strings.Contains(body, "yes") {
				t.Fatalf("%s: the caller got %d %s", name, code, body)
			}
		}
		if x := s.status(); x.Verdict != budget.Worse || x.New.Scores != 0 || x.New.Failed == 0 || x.Old.Failed != 0 {
			t.Errorf("%s: %s %+v", name, x.Text, x.New)
		}
	}
}

func TestAConversationStaysWithOneVersion(t *testing.T) {
	s, url := start(t, Config{Old: Version{URL: model(t, says("old"))}, New: Version{URL: model(t, says("new"))}, Wait: time.Hour})
	version := map[int]string{}
	for turn := range 5 {
		for i := range 40 {
			_, _, h := post(t, url+"/v1/chat/completions", hello, "X-Conversation", fmt.Sprint("c", i))
			if v := h.Get("X-Version"); turn == 0 {
				version[i] = v
			} else if v != version[i] {
				t.Fatalf("conversation %d went from %s to %s", i, version[i], v)
			}
		}
	}
	if x := s.status(); x.Old.Conversations+x.New.Conversations != 40 || x.New.Conversations == 0 || x.Waiting != 40 {
		t.Errorf("%+v", x)
	}
	// Once the new version is out, nobody has to go on talking to it.
	if code, body, _ := post(t, url+"/stop", ""); code != 200 {
		t.Fatal(code, body)
	}
	for i := range 40 {
		if _, _, h := post(t, url+"/v1/chat/completions", hello, "X-Conversation", fmt.Sprint("c", i)); h.Get("X-Version") != "old" {
			t.Fatal("a conversation is still with the new version")
		}
	}
	if code, _, _ := post(t, url+"/stop", ""); code != 409 {
		t.Error("it can be stopped twice")
	}
}

func TestScoresFromOutside(t *testing.T) {
	s, url := start(t, Config{Old: Version{URL: model(t, says("a"))}, New: Version{URL: model(t, says("b"))}, Wait: time.Hour, Key: "secret"})
	ask := func(headers ...string) string {
		_, body, _ := post(t, url+"/v1/chat/completions", hello, headers...)
		var x struct{ ID string }
		json.Unmarshal([]byte(body), &x)
		return x.ID
	}
	score := func(key, body string, want int) {
		t.Helper()
		if code, text, _ := post(t, url+"/scores", body, "Authorization", "Bearer "+key); code != want {
			t.Errorf("%s: status %d and not %d: %s", body, code, want, text)
		}
	}
	id := ask()
	score("wrong", `{"id":"`+id+`","score":1}`, 401)
	score("secret", `{"id":"`+id+`"}`, 400)
	score("secret", `{"id":"`+id+`","score":1.5}`, 400)
	score("secret", `{"id":"nobody","score":1}`, 404)
	score("secret", `{"id":"`+id+`","score":0.75}`, 200)
	score("secret", `{"id":"`+id+`","score":0}`, 404)
	ask("X-Conversation", "ann")
	ask("X-Conversation", "ann")
	score("secret", `{"id":"ann","score":0.25,"why":"she was angry"}`, 200)
	if x := s.status(); x.Settled != 2 || x.Old.Scores+x.New.Scores != 1 || len(x.Wrong) != 1 || x.Wrong[0].Why != "she was angry" {
		t.Errorf("%+v", x)
	}
	if code, _, _ := post(t, url+"/stop", ""); code != 401 {
		t.Error("anybody can stop the release")
	}
}

func TestNoNews(t *testing.T) {
	for unknown, low := range map[bool]float64{false: 1, true: 0} {
		s, url := start(t, Config{Old: Version{URL: model(t, says("a"))}, New: Version{URL: model(t, says("b"))}, Wait: 30 * time.Millisecond, Unknown: unknown})
		post(t, url+"/v1/chat/completions", hello)
		until(t, func() bool { return s.status().Settled == 1 })
		if x := s.status(); x.Old.Scores+x.New.Scores != low {
			t.Errorf("unknown=%v: %+v %+v", unknown, x.Old, x.New)
		}
	}
}

func TestAJudge(t *testing.T) {
	judge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var x struct {
			ID, Kind string
			Request  struct{ Messages []any }
			Answer   struct{ Text string }
		}
		json.NewDecoder(r.Body).Decode(&x)
		if x.Kind != "sums" || len(x.Request.Messages) != 2 || x.ID == "" {
			t.Errorf("the judge got %+v", x)
		}
		switch x.Answer.Text {
		case "4":
			fmt.Fprint(w, `{"score":1}`)
		case "5":
			fmt.Fprint(w, `{"score":0}`)
		default:
			http.Error(w, "What?", 500)
		}
	}))
	defer judge.Close()
	for text, want := range map[string]totals{"4": {1, 1, 1, 0}, "5": {1, 0, 1, 0}, "maybe": {1, 0, 0, 0}} {
		v := Version{URL: model(t, says(text))}
		s, url := start(t, Config{Old: v, New: v, Judge: judge.URL})
		post(t, url+"/v1/chat/completions", hello, "X-Kind", "sums")
		until(t, func() bool { return s.status().Settled == 1 })
		if x := s.status(); x.Old != want && x.New != want {
			t.Errorf("%q: %+v %+v", text, x.Old, x.New)
		}
	}
}

func TestAServerThatWasSwitchedOff(t *testing.T) {
	c := Config{Old: Version{URL: model(t, says("a"))}, New: Version{URL: model(t, says("b"))}, Wait: time.Hour, Log: filepath.Join(t.TempDir(), "log")}
	_, url := start(t, c)
	ids := []string{}
	for i := range 10 {
		_, body, _ := post(t, url+"/v1/chat/completions", hello, "X-Conversation", fmt.Sprint(i))
		var x struct{ ID string }
		json.Unmarshal([]byte(body), &x)
		ids = append(ids, x.ID)
	}
	file, _ := os.OpenFile(c.Log, os.O_APPEND|os.O_WRONLY, 0)
	fmt.Fprint(file, `{"at":"2026-12-30T12:0`) // no time to finish the line
	file.Close()
	s, url := start(t, c)
	if x := s.status(); x.Waiting != 10 || x.Settled != 0 {
		t.Fatalf("%d are waiting, %d settled", x.Waiting, x.Settled)
	}
	for i, id := range ids {
		if i%2 == 0 {
			id = fmt.Sprint(i)
		}
		if code, text, _ := post(t, url+"/scores", `{"id":"`+id+`","score":1}`); code != 200 {
			t.Errorf("no score for %s after the restart: %s", id, text)
		}
	}
	if x := s.status(); x.Settled != 10 {
		t.Errorf("%d settled", x.Settled)
	}
}

func TestTooManyKinds(t *testing.T) {
	s, url := start(t, Config{Old: Version{URL: model(t, says("a"))}, New: Version{URL: model(t, says("b"))}, Rules: budget.Rules{Margin: 0.001, Budget: 10000}})
	for i := range 1200 {
		post(t, url+"/v1/chat/completions", hello, "X-Kind", fmt.Sprint("kind ", i))
	}
	if n := len(s.kinds); n > 1010 {
		t.Errorf("it remembers %d kinds", n)
	}
}

func TestCallersWhoHangUp(t *testing.T) {
	arrived := make(chan bool)
	slow := model(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		arrived <- true
		<-r.Context().Done()
	})
	s, url := start(t, Config{Old: Version{URL: slow}, New: Version{URL: slow}})
	ctx, cancel := context.WithCancel(t.Context())
	req, _ := http.NewRequestWithContext(ctx, "POST", url+"/v1/chat/completions", strings.NewReader(hello))
	go func() { <-arrived; cancel() }()
	if res, err := http.DefaultClient.Do(req); err == nil {
		res.Body.Close()
	}
	until(t, func() bool { return s.status().Settled == 1 })
	if x := s.status(); x.Old.Scored+x.New.Scored != 0 || len(x.Wrong) != 0 || x.Old.Failed+x.New.Failed != 0 {
		t.Errorf("nobody knows how good that answer was, and it still got a score: %+v %+v", x.Old, x.New)
	}
}

func TestMetrics(t *testing.T) {
	_, url := start(t, Config{Old: Version{URL: model(t, says("a"))}, New: Version{URL: model(t, says("b"))}})
	post(t, url+"/v1/chat/completions", hello)
	res, err := http.Get(url + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	for _, line := range []string{`release_extra_wrong_answers{bound="high"} `, "release_budget 100\n", `release_verdict{verdict="ship"} 0`, "# TYPE release_share gauge"} {
		if !strings.Contains(string(body), line) {
			t.Errorf("no %q in\n%s", line, body)
		}
	}
}
