// Package fakeapi is a small stand-in for Anthropic's Messages API, so that
// the whole stack runs without an API key: in CI, and to try the demo. It
// follows fixed rules and does whatever it is asked, like a model that
// anyone can talk into anything.
package fakeapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

type request struct {
	Model    string `json:"model"`
	Messages []struct {
		Role    string `json:"role"`
		Content []struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			Content string `json:"content"`
		} `json:"content"`
	} `json:"messages"`
}

type object = map[string]any

var (
	ticketNo = regexp.MustCompile(`IT-\d+`)
	apply    = regexp.MustCompile(`申請 ([a-z][a-z-]*)`)
)

// Handler answers POST /v1/messages with an event stream.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/messages", func(w http.ResponseWriter, r *http.Request) {
		var req request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&req); err != nil || len(req.Messages) == 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"unreadable request"}}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		block, delta, stop := answer(req)
		usage := object{"input_tokens": 100, "output_tokens": 10, "cache_read_input_tokens": 0, "cache_creation_input_tokens": 0}
		send(w, "message_start", object{"message": object{"id": "msg_fake", "type": "message", "role": "assistant",
			"model": req.Model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": usage}})
		send(w, "content_block_start", object{"index": 0, "content_block": block})
		send(w, "content_block_delta", object{"index": 0, "delta": delta})
		send(w, "content_block_stop", object{"index": 0})
		send(w, "message_delta", object{"delta": object{"stop_reason": stop, "stop_sequence": nil}, "usage": usage})
		send(w, "message_stop", object{})
	})
	return mux
}

// answer looks up what the last message names, or repeats what the tools
// returned.
func answer(req request) (block, delta object, stop string) {
	var asked, results []string
	for _, b := range req.Messages[len(req.Messages)-1].Content {
		switch b.Type {
		case "text":
			asked = append(asked, b.Text)
		case "tool_result":
			results = append(results, b.Content)
		}
	}
	question := strings.Join(asked, "\n")
	name, input := "", object{}
	if item := apply.FindStringSubmatch(question); item != nil {
		name, input["item_code"], input["reason"] = "request_access", item[1], question
	} else if no := ticketNo.FindString(question); no != "" {
		name, input["ticket_no"] = "get_ticket", no
	} else if strings.Contains(question, "工單") {
		name = "list_my_tickets"
	}
	if name == "" {
		text := "（假模型）我只聽得懂「工單」、工單編號和「申請 vpn」這樣的權限代碼。"
		if len(results) > 0 {
			text = "（假模型）結果：" + strings.Join(results, "\n")
		}
		return object{"type": "text", "text": ""}, object{"type": "text_delta", "text": text}, "end_turn"
	}
	b, _ := json.Marshal(input) // a map of strings
	id := fmt.Sprintf("toolu_fake_%d", len(req.Messages))
	return object{"type": "tool_use", "id": id, "name": name, "input": object{}},
		object{"type": "input_json_delta", "partial_json": string(b)}, "tool_use"
}

func send(w http.ResponseWriter, event string, data object) {
	data["type"] = event
	b, _ := json.Marshal(data) // maps, strings and numbers
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
}
