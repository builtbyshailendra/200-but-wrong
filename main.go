// 200-but-wrong rolls out a new prompt or model with a budget for wrong answers.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/builtbyshailendra/200-but-wrong/internal/budget"
	"github.com/builtbyshailendra/200-but-wrong/internal/proxy"
	"github.com/builtbyshailendra/200-but-wrong/internal/study"
)

var version = "dev"

const usage = `200-but-wrong rolls out a new prompt or model with a budget for wrong answers.

  200-but-wrong serve --old URL --new URL    sits in front of both versions and decides who answers
  200-but-wrong wait URL                     waits for the verdict of such a server: 0 is ship, 1 is go back, 2 is no verdict
  200-but-wrong plan --right 0.9             what to expect from a budget, before you start
  200-but-wrong study                        releases real models with real mistakes, and compares ways to do it
  200-but-wrong version

Add --help to a command to see its options.`

func main() {
	log.SetFlags(log.Ltime)
	if len(os.Args) < 2 {
		fmt.Println(usage)
		os.Exit(2)
	}
	args := os.Args[2:]
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(args)
	case "wait":
		err = wait(args)
	case "plan":
		err = plan(args)
	case "study":
		err = compare(args)
	case "version":
		fmt.Println("200-but-wrong", version)
	case "help", "--help", "-h":
		fmt.Println(usage)
	default:
		err = fmt.Errorf("there is no command %q\n\n%s", os.Args[1], usage)
	}
	if errors.Is(err, errGoBack) {
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2) // 1 is kept for go back, so a failure never reads as a verdict
	}
}

// errGoBack is wait's answer when the release ended without shipping.
var errGoBack = errors.New("go back")

func rules(f *flag.FlagSet) *budget.Rules {
	r := budget.Rules{}.Usual()
	f.Float64Var(&r.Budget, "budget", r.Budget, "how many extra wrong answers the release may cause")
	f.Float64Var(&r.Margin, "margin", r.Margin, "ship it once it's clear that it is at most this much worse: 0.05 is 5 more wrong answers in 100")
	f.Float64Var(&r.Sure, "sure", r.Sure, "how sure to be")
	f.Float64Var(&r.MinShare, "min-share", r.MinShare, "the new version gets at least this share of the conversations")
	f.Float64Var(&r.MaxShare, "max-share", r.MaxShare, "and at most this one, until it has proven itself")
	return &r
}

func sound(r *budget.Rules) error {
	if !(r.Budget > 0 && r.Margin > 0 && r.Margin < 1 && r.Sure > 0.5 && r.Sure < 1 && r.MinShare > 0 && r.MinShare <= r.MaxShare && r.MaxShare <= 0.5) {
		return errors.New("the budget must be above 0, the margin between 0 and 1, sure between 0.5 and 1, and the shares above 0 and up to 0.5")
	}
	return nil
}

func serve(args []string) error {
	f := flag.NewFlagSet("serve", flag.ExitOnError)
	c := proxy.Config{Key: os.Getenv("OPERATOR_KEY")}
	r := rules(f)
	var prompts, bodies [2]string
	for i, v := range []*proxy.Version{&c.Old, &c.New} {
		name := [2]string{"old", "new"}[i]
		f.StringVar(&v.URL, name, "", "address of the "+name+" version, an API like that of OpenAI, up to and including /v1")
		f.StringVar(&bodies[i], name+"-body", "", `fields to set in each request to it, like '{"model": "..."}'`)
		f.StringVar(&prompts[i], name+"-prompt", "", "file with a system prompt to use instead of the one in the request")
		v.Key = os.Getenv(strings.ToUpper(name) + "_KEY")
	}
	f.DurationVar(&c.Wait, "wait", 0, "how long after the last answer of a conversation a score may still come")
	silence := f.String("no-news", "good", "what it means if no score comes: good or unknown")
	f.StringVar(&c.Judge, "judge", "", "address that gives a score for each answer")
	f.StringVar(&c.Tell, "tell", "", "address that gets the verdict, like a Slack webhook")
	f.StringVar(&c.Log, "log", "", "file for everything that happens. A restarted server goes on from there")
	listen := f.String("listen", "127.0.0.1:8200", "address to listen on")
	f.Usage = func() {
		fmt.Fprint(f.Output(), "200-but-wrong serve --old URL --new URL [options]\n\nKeys come from the caller, or from OLD_KEY and NEW_KEY. With OPERATOR_KEY, only its owner can send scores or stop the release.\n\n")
		f.PrintDefaults()
	}
	f.Parse(args)
	if c.New.URL == "" {
		c.New.URL = c.Old.URL
	}
	if c.Old.URL == "" {
		return errors.New("which version do you have now? Say --old URL")
	}
	for i, v := range []*proxy.Version{&c.Old, &c.New} {
		if bodies[i] != "" {
			v.Body = json.RawMessage(bodies[i])
		}
		if prompts[i] != "" {
			text, err := os.ReadFile(prompts[i])
			if err != nil {
				return err
			}
			v.Prompt = strings.TrimSpace(string(text))
		}
	}
	if *silence != "good" && *silence != "unknown" {
		return errors.New("--no-news is good or unknown")
	}
	if err := sound(r); err != nil {
		return err
	}
	c.Rules, c.Unknown, c.Page = *r, *silence == "unknown", page()
	s, err := proxy.New(c)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	fmt.Printf("Your program can talk to http://%s/v1 now, as it did to the old version. Open http://%s to watch the release.\n", l.Addr(), l.Addr())
	server := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() {
		<-stop.Done()
		late, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		server.Shutdown(late)
	}()
	if err := server.Serve(l); err != http.ErrServerClosed {
		return err
	}
	return nil
}

func wait(args []string) error {
	f := flag.NewFlagSet("wait", flag.ExitOnError)
	giveUp := f.Duration("give-up", 5*time.Minute, "stop with exit code 2 if the server gives no answer for this long")
	f.Usage = func() {
		fmt.Fprintln(f.Output(), "200-but-wrong wait URL\n\nExits 0 if the release ships, 1 if it goes back, and 2 if there is no verdict.")
		f.PrintDefaults()
	}
	_ = f.Parse(args)
	if f.NArg() != 1 {
		f.Usage()
		return errors.New("wait needs the address of one release server")
	}
	said, lastAnswer := "", time.Now()
	for {
		var x struct {
			Verdict, Text string
			Settled       int
		}
		res, err := http.Get(strings.TrimRight(f.Arg(0), "/") + "/release")
		if err == nil {
			if res.StatusCode != http.StatusOK {
				err = fmt.Errorf("%s/release answered %s", strings.TrimRight(f.Arg(0), "/"), res.Status)
			} else {
				err = json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(&x)
			}
			res.Body.Close()
		}
		if err != nil {
			if time.Since(lastAnswer) >= *giveUp {
				return fmt.Errorf("no verdict: no answer for %v: %w", giveUp.Round(time.Second), err)
			}
		} else {
			lastAnswer = time.Now()
			if x.Text != said {
				fmt.Println(x.Text)
				said = x.Text
			}
			switch x.Verdict {
			case "":
			case budget.Ship:
				return nil
			default:
				return errGoBack
			}
		}
		time.Sleep(5 * time.Second)
	}
}

func plan(args []string) error {
	f := flag.NewFlagSet("plan", flag.ExitOnError)
	r := rules(f)
	right := f.Float64("right", 0.9, "how often the old version is right")
	f.Parse(args)
	if err := sound(r); err != nil {
		return err
	}
	if !(*right > 0 && *right <= 1) {
		return errors.New("how often the old version is right must be between 0 and 1")
	}
	fmt.Printf("The old version is right in %g of 100 conversations. The new one may cause %g extra wrong answers, and it is\nshipped once it's clear that it makes less than %g more mistakes in 100. This is how 1,000 releases went:\n\n", 100**right, r.Budget, 100*r.Margin)
	fmt.Println("If the new version is        it is shipped    it takes              it causes")
	for _, d := range []float64{r.Margin, 0, -r.Margin / 2, -r.Margin, -2 * r.Margin, -4 * r.Margin} {
		if *right+d < 0 || *right+d > 1 {
			continue
		}
		name := "as good"
		if d != 0 {
			name = fmt.Sprintf("%g in 100 %s", 100*max(d, -d), map[bool]string{true: "better", false: "worse"}[d > 0])
		}
		g := study.Guess(*r, *right, *right+d, 1000)
		fmt.Printf("%-28s %5.1f%%       %6d conversations   %s\n", name, 100*float64(g.Shipped)/float64(g.Releases), g.Conversations, extra(g.Extra))
	}
	fmt.Println("\nIf it is as good, but the budget is")
	for _, b := range []float64{r.Budget / 4, r.Budget / 2, r.Budget, 2 * r.Budget, 4 * r.Budget} {
		x := *r
		x.Budget = b
		g := study.Guess(x, *right, *right, 1000)
		fmt.Printf("%-28g %5.1f%%       %6d conversations\n", b, 100*float64(g.Shipped)/float64(g.Releases), g.Conversations)
	}
	return nil
}

func extra(x float64) string {
	if x < 0 {
		return fmt.Sprintf("%.0f fewer wrong answers", -x)
	}
	return fmt.Sprintf("%.0f extra wrong answers", x)
}

func compare(args []string) error {
	f := flag.NewFlagSet("study", flag.ExitOnError)
	r := rules(f)
	repeat := f.Int("repeat", 1, "releases for each pair of models")
	pairs := f.Int("pairs", 1, "use only every n-th pair")
	raw := f.Bool("json", false, "print JSON")
	js := f.Bool("js", false, "print docs/study.js")
	f.Parse(args)
	if err := sound(r); err != nil {
		return err
	}
	methods := append([]study.Method{study.Budget(fmt.Sprintf("A budget of %g extra wrong answers", r.Budget), *r, false),
		study.Budget("The same, and it knows the kind of each question", *r, true)}, study.Others(r.Margin)...)
	results := study.Run(methods, r.Margin, r.Budget, *repeat, *pairs, 1)
	if *raw || *js {
		out, err := json.MarshalIndent(results, "", " ")
		if *js {
			fmt.Printf("// Written by: 200-but-wrong study --repeat %d --js\nexport const STUDY = %s;\n", *repeat, out)
		} else {
			fmt.Println(string(out))
		}
		return err
	}
	for _, x := range results {
		fmt.Printf("\n%s\n", x.Method)
		for i, g := range []study.Group{x.Good, x.Close, x.Bad} {
			name := []string{"as good or better", fmt.Sprintf("up to %g in 100 worse", 100*r.Margin), "worse than that"}[i]
			fmt.Printf("  %-22s %5d releases, %5.1f%% shipped, %5d conversations, %6.1f extra wrong answers (at most %d, above the budget in %d)\n",
				name, g.Releases, 100*float64(g.Shipped)/float64(g.Releases), g.Conversations, g.Extra, g.Most, g.Over)
		}
	}
	return nil
}
