// Package answers holds real results: 109 AI models, 4,441 questions, and who got what right.
//
// They come from the Berkeley Function-Calling Leaderboard, which asks a model to call the right function with the right
// arguments. Its checker is strict, and some answers that it calls wrong would do no harm. But which model fails where is real.
package answers

import (
	"fmt"
	"strings"

	"github.com/builtbyshailendra/200-but-wrong/docs"
)

// Model is one line of the table.
type Model struct {
	Name  string
	Right string  // a '1' or a '0' for each question
	Share float64 // how much of it is right
}

// All reads the table. The second result says for each question what kind it is.
func All() (models []Model, kinds []string) {
	file, _ := docs.Files.ReadFile("answers.txt")
	for line := range strings.Lines(string(file)) {
		name, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch name {
		case "#":
		case "kinds":
			for _, field := range strings.Fields(rest) {
				kind, n, _ := strings.Cut(field, ":")
				count := 0
				fmt.Sscan(n, &count)
				for range count {
					kinds = append(kinds, kind)
				}
			}
		default:
			models = append(models, Model{name, rest, float64(strings.Count(rest, "1")) / float64(len(rest))})
		}
	}
	return
}
