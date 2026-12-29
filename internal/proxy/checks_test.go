package proxy

import (
	"encoding/json"
	"strings"
	"testing"
)

const tools = `{"tools":[{"type":"function","function":{"name":"pay","parameters":{"type":"object","additionalProperties":false,
 "properties":{"to":{"type":"string"},"amount":{"type":"number"},"currency":{"type":"string","enum":["EUR","USD"]},
 "times":{"type":"integer"},"tags":{"type":"array","items":{"type":"string"}},"note":{"anyOf":[{"type":"string"},{"type":"null"}]}},
 "required":["to","amount"]}}}]}`

func TestProblems(t *testing.T) {
	pay := func(args string) string {
		raw, _ := json.Marshal(args)
		return `{"choices":[{"message":{"content":null,"tool_calls":[{"function":{"name":"pay","arguments":` + string(raw) + `}}]},"finish_reason":"tool_calls"}]}`
	}
	text := func(s, end string) string {
		raw, _ := json.Marshal(s)
		return `{"choices":[{"message":{"content":` + string(raw) + `},"finish_reason":"` + end + `"}]}`
	}
	person := `{"response_format":{"type":"json_schema","json_schema":{"schema":{"type":"object","properties":{"age":{"type":"integer"}},"required":["age"]}}}}`
	for _, c := range []struct{ request, response, want string }{
		{`{}`, text("Rome.", "stop"), ""},
		{`{}`, text("Rome is the", "length"), "cut off"},
		{`{}`, text(" \n", "stop"), "empty"},
		{`{}`, text("", "content_filter"), "filtered"},
		{`{}`, `{"choices":[{"message":{"refusal":"I can't."},"finish_reason":"stop"}]}`, "refused"},
		{`{"response_format":{"type":"json_object"}}`, text(`{"a":1}`, "stop"), ""},
		{`{"response_format":{"type":"json_object"}}`, text("```json\n{\"a\":1}\n```", "stop"), "not JSON"},
		{person, text(`{"age":31}`, "stop"), ""},
		{person, text(`{"age":"31"}`, "stop"), `the answer.age should be a value of type integer, and it is "31"`},
		{person, text(`{}`, "stop"), "the answer has no age"},
		{tools, pay(`{"to":"Ann","amount":5,"currency":"EUR","times":2,"tags":["a"],"note":null}`), ""},
		{tools, pay(`{"to":"Ann","amount":5,"note":7}`), "pay.note should be"},
		{tools, pay(`{"to":"Ann"}`), "pay has no amount"},
		{tools, pay(`{"to":"Ann","amount":"5"}`), "pay.amount should be"},
		{tools, pay(`{"to":"Ann","amount":5,"currency":"euro"}`), "not one of the choices"},
		{tools, pay(`{"to":"Ann","amount":5,"times":1.5}`), "pay.times should be"},
		{tools, pay(`{"to":"Ann","amount":5,"tags":[1]}`), "pay.tags[0] should be"},
		{tools, pay(`{"to":"Ann","amount":5,"iban":"DE1"}`), `unknown field "iban"`},
		{tools, pay(`{"to":"Ann","amount":5`), "not JSON"},
		{`{}`, pay(`{}`), `no tool called "pay"`},
	} {
		var q question
		if err := json.Unmarshal([]byte(c.request), &q); err != nil {
			t.Fatal(err)
		}
		var a answer
		a.add([]byte(c.response))
		if got := problem(q, a); (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s\ngot  %q\nwant %q", c.response, got, c.want)
		}
	}
}

func TestPiecesOfAStream(t *testing.T) {
	var a answer
	for _, piece := range []string{
		`{"id":"x1","choices":[{"index":0,"delta":{"role":"assistant","content":"One "}}]}`,
		`{"id":"x1","choices":[{"index":0,"delta":{"content":"moment."}},{"index":1,"delta":{"content":"Another answer"}}]}`,
		`{"id":"x1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"name":"pay","arguments":""}}]}}]}`,
		`{"id":"x1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"to\":"}}]}}]}`,
		`{"id":"x1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"Ann\"}"}},{"index":1,"function":{"name":"pay","arguments":"{}"}}]}}]}`,
		`{"id":"x1","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{}}`,
		`[DONE]`, `{"choices":[{"delta":{"tool_calls":[{"index":-1},{"index":99999999}]}}]}`,
	} {
		a.add([]byte(piece))
	}
	if a.ID != "x1" || a.Text != "One moment." || a.End != "tool_calls" || len(a.Calls) < 2 || a.Calls[0] != (call{"pay", `{"to":"Ann"}`}) || a.Calls[1] != (call{"pay", "{}"}) {
		t.Errorf("%+v", a)
	}
}

func FuzzProblem(f *testing.F) {
	f.Add(tools, `{"choices":[{"message":{"tool_calls":[{"function":{"name":"pay","arguments":"{}"}}]}}]}`)
	f.Fuzz(func(t *testing.T, request, response string) {
		var q question
		json.Unmarshal([]byte(request), &q)
		var a answer
		a.add([]byte(response))
		problem(q, a)
	})
}
