package proxy

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
)

// question is the part of a request that says what a good answer looks like.
type question struct {
	Tools  []tool `json:"tools"`
	Format struct {
		Type   string `json:"type"`
		Schema struct {
			Schema any `json:"schema"`
		} `json:"json_schema"`
	} `json:"response_format"`
}

type tool struct {
	Function struct {
		Name       string `json:"name"`
		Parameters any    `json:"parameters"`
	} `json:"function"`
}

type call struct{ Name, Arguments string }

// answer is what the model said, put together from all the pieces of a stream.
type answer struct {
	ID, Text, Refusal, End string
	Calls                  []call
}

// message is an answer, or a piece of one.
type message struct {
	Content   string `json:"content"`
	Refusal   string `json:"refusal"`
	ToolCalls []struct {
		Index    int  `json:"index"`
		Function call `json:"function"`
	} `json:"tool_calls"`
}

type completion struct {
	ID      string `json:"id"`
	Choices []struct {
		Index   int     `json:"index"`
		Message message `json:"message"`
		Delta   message `json:"delta"`
		End     string  `json:"finish_reason"`
	} `json:"choices"`
}

// add takes one JSON object of the response.
func (a *answer) add(raw []byte) {
	var c completion
	if json.Unmarshal(raw, &c) != nil {
		return
	}
	if c.ID != "" {
		a.ID = c.ID
	}
	for _, choice := range c.Choices {
		if choice.Index != 0 {
			continue
		}
		if choice.End != "" {
			a.End = choice.End
		}
		for i, m := range []message{choice.Message, choice.Delta} {
			a.Text += m.Content
			a.Refusal += m.Refusal
			for j, t := range m.ToolCalls {
				if i == 0 {
					t.Index = j // only the pieces of a stream have a number
				}
				for t.Index >= len(a.Calls) && t.Index < 1000 {
					a.Calls = append(a.Calls, call{})
				}
				if t.Index >= 0 && t.Index < len(a.Calls) {
					a.Calls[t.Index].Name += t.Function.Name
					a.Calls[t.Index].Arguments += t.Function.Arguments
				}
			}
		}
	}
}

// problem says what is wrong with an answer, as far as a program can tell without knowing the right one.
func problem(q question, a answer) string {
	switch {
	case a.End == "length":
		return "the answer is cut off"
	case a.End == "content_filter":
		return "the answer was filtered out"
	case a.Refusal != "":
		return "the model refused"
	case strings.TrimSpace(a.Text) == "" && len(a.Calls) == 0:
		return "the answer is empty"
	}
	for _, c := range a.Calls {
		i := slices.IndexFunc(q.Tools, func(t tool) bool { return t.Function.Name == c.Name })
		if i < 0 {
			return fmt.Sprintf("there is no tool called %q", c.Name)
		}
		var args any
		if json.Unmarshal([]byte(c.Arguments), &args) != nil {
			return fmt.Sprintf("the arguments for %s are not JSON", c.Name)
		}
		if err := fits(q.Tools[i].Function.Parameters, args, c.Name); err != "" {
			return err
		}
	}
	if len(a.Calls) == 0 && strings.HasPrefix(q.Format.Type, "json") {
		var value any
		if json.Unmarshal([]byte(a.Text), &value) != nil {
			return "the answer is not JSON"
		}
		return fits(q.Format.Schema.Schema, value, "the answer")
	}
	return ""
}

// fits checks a value against the common part of JSON Schema. What it doesn't know, it lets through.
func fits(schema, value any, where string) string {
	s, ok := schema.(map[string]any)
	if !ok {
		return ""
	}
	if options, ok := s["enum"].([]any); ok && !slices.ContainsFunc(options, func(o any) bool { return reflect.DeepEqual(o, value) }) {
		return fmt.Sprintf("%s is %v, which is not one of the choices", where, short(value))
	}
	if any, ok := s["anyOf"].([]any); ok {
		first := ""
		for _, option := range any {
			err := fits(option, value, where)
			if err == "" {
				return ""
			}
			first = cmp.Or(first, err)
		}
		return first
	}
	kinds, _ := s["type"].([]any)
	if kind, ok := s["type"].(string); ok {
		kinds = []any{kind}
	}
	if len(kinds) > 0 && !slices.ContainsFunc(kinds, func(k any) bool { return is(k, value) }) {
		return fmt.Sprintf("%s should be a value of type %v, and it is %v", where, kinds[0], short(value))
	}
	switch v := value.(type) {
	case []any:
		for i, x := range v {
			if err := fits(s["items"], x, fmt.Sprintf("%s[%d]", where, i)); err != "" {
				return err
			}
		}
	case map[string]any:
		properties, _ := s["properties"].(map[string]any)
		required, _ := s["required"].([]any)
		for _, name := range required {
			if _, ok := v[fmt.Sprint(name)]; !ok {
				return fmt.Sprintf("%s has no %v", where, name)
			}
		}
		for name, x := range v {
			p, known := properties[name]
			if !known && s["additionalProperties"] == false {
				return fmt.Sprintf("%s has an unknown field %q", where, name)
			}
			if err := fits(p, x, where+"."+name); err != "" {
				return err
			}
		}
	}
	return ""
}

func is(kind, value any) bool {
	switch v := value.(type) {
	case nil:
		return kind == "null"
	case string:
		return kind == "string"
	case bool:
		return kind == "boolean"
	case float64:
		return kind == "number" || kind == "integer" && v == math.Trunc(v)
	case []any:
		return kind == "array"
	default:
		return kind == "object"
	}
}

func short(value any) string {
	raw, _ := json.Marshal(value)
	if len(raw) > 60 {
		return string(raw[:57]) + "..."
	}
	return string(raw)
}
