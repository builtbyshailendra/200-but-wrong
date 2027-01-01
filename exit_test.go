package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

var (
	buildOnce sync.Once
	binary    string
	buildErr  error
)

func ourBinary(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		dir, err := filepath.Abs(filepath.Join("test", ".bin"))
		if err != nil {
			buildErr = err
			return
		}
		binary = filepath.Join(dir, "200-but-wrong")
		if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
			buildErr = errors.New(string(out))
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return binary
}

func exitCode(t *testing.T, args ...string) int {
	t.Helper()
	err := exec.Command(ourBinary(t), args...).Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ee):
		return ee.ExitCode()
	default:
		t.Fatal(err)
		return -1
	}
}

func verdictServer(t *testing.T, verdict string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/release" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"Verdict":"` + verdict + `","Text":"t","Settled":1}`))
	}))
	t.Cleanup(s.Close)
	return s.URL
}

// A deployment step reads wait's exit code: 0 ships, 1 goes back. Anything
// that isn't a verdict, like a typo or a server that never answers, must not
// look like either of them.
func TestWaitExitCodes(t *testing.T) {
	for _, c := range []struct {
		name string
		args []string
		want int
	}{
		{"ship", []string{"wait", verdictServer(t, "ship")}, 0},
		{"worse", []string{"wait", verdictServer(t, "worse")}, 1},
		{"budget spent", []string{"wait", verdictServer(t, "spent")}, 1},
		{"stopped by hand", []string{"wait", verdictServer(t, "stopped")}, 1},
		{"no URL", []string{"wait"}, 2},
		{"two URLs", []string{"wait", "http://a", "http://b"}, 2},
		{"no answer", []string{"wait", "--give-up", "0s", "http://127.0.0.1:1"}, 2},
		{"not a release server", []string{"wait", "--give-up", "0s", httptest.NewServer(http.NotFoundHandler()).URL}, 2},
		{"a typo in the command", []string{"wiat", verdictServer(t, "ship")}, 2},
		{"no command", nil, 2},
		{"help", []string{"help"}, 0},
		{"version", []string{"version"}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := exitCode(t, c.args...); got != c.want {
				t.Errorf("200-but-wrong %v exited %d, want %d", c.args, got, c.want)
			}
		})
	}
}
