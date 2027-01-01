// Package fakeapi is a small stand-in for the model APIs, Anthropic's Messages
// API and OpenAI's Chat Completions and Embeddings, so that the whole stack runs without an
// API key: in CI, and to try the demo. It follows fixed rules and does
// whatever it is asked, like a model that anyone can talk into anything.
package fakeapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// Handler answers POST /v1/messages and POST /v1/chat/completions, each with
// an event stream, and POST /v1/embeddings.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/messages", messages)
	mux.HandleFunc("POST /v1/chat/completions", chatCompletions)
	mux.HandleFunc("POST /v1/embeddings", embeddings)
	return mux
}

// turn is the last message: what the employee wrote, or what the tools
// returned.
type turn struct {
	question string
	results  []string
}

// reply is a text, or a call of the tool with its input as a JSON object.
type reply struct {
	text, tool, input string
}

var (
	ticketNo = regexp.MustCompile(`IT-\d+`)
	apply    = regexp.MustCompile(`申請 ([a-z][a-z-]*)`)
)

// answer looks up what the turn names, or repeats what the tools returned.
func (t turn) answer() reply {
	call := func(tool string, input map[string]string) reply {
		b, _ := json.Marshal(input) // a map of strings
		return reply{tool: tool, input: string(b)}
	}
	if item := apply.FindStringSubmatch(t.question); item != nil {
		return call("request_access", map[string]string{"item_code": item[1], "reason": t.question})
	}
	if no := ticketNo.FindString(t.question); no != "" {
		return call("get_ticket", map[string]string{"ticket_no": no})
	}
	if strings.Contains(t.question, "文件") {
		return call("search_docs", map[string]string{"question": t.question})
	}
	if strings.Contains(t.question, "工單") {
		return call("list_my_tickets", map[string]string{})
	}
	if len(t.results) > 0 {
		return reply{text: "結果：" + strings.Join(t.results, "\n")}
	}
	return reply{text: "我只聽得懂「工單」、「文件」、工單編號和「申請 vpn」這樣的權限代碼。"}
}

type object = map[string]any

// read decodes the request, or answers that it is unreadable.
func read(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(req); err != nil {
		unreadable(w)
		return false
	}
	return true
}

func unreadable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	// both APIs put it there
	_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"unreadable request"}}`))
}

func data(w http.ResponseWriter, d object) {
	b, _ := json.Marshal(d) // maps, strings and numbers
	_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
}
