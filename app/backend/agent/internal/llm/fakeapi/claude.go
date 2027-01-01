package fakeapi

import (
	"fmt"
	"net/http"
	"strings"
)

// messages speaks Anthropic's Messages API.
func messages(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model    string `json:"model"`
		Messages []struct {
			Content []struct {
				Type    string `json:"type"`
				Text    string `json:"text"`
				Content string `json:"content"`
			} `json:"content"`
		} `json:"messages"`
	}
	if !read(w, r, &req) {
		return
	}
	if len(req.Messages) == 0 {
		unreadable(w)
		return
	}
	var t turn
	var asked []string
	for _, b := range req.Messages[len(req.Messages)-1].Content {
		switch b.Type {
		case "text":
			asked = append(asked, b.Text)
		case "tool_result":
			t.results = append(t.results, b.Content)
		}
	}
	t.question = strings.Join(asked, "\n")

	a := t.answer()
	block, delta, stop := object{"type": "text", "text": ""}, object{"type": "text_delta", "text": "（假模型，claude 格式）" + a.text}, "end_turn"
	if a.tool != "" {
		block = object{"type": "tool_use", "id": fmt.Sprintf("toolu_fake_%d", len(req.Messages)), "name": a.tool, "input": object{}}
		delta, stop = object{"type": "input_json_delta", "partial_json": a.input}, "tool_use"
	}
	send := func(event string, d object) {
		d["type"] = event
		_, _ = fmt.Fprintf(w, "event: %s\n", event)
		data(w, d)
	}
	usage := object{"input_tokens": 100, "output_tokens": 10, "cache_read_input_tokens": 0, "cache_creation_input_tokens": 0}
	w.Header().Set("Content-Type", "text/event-stream")
	send("message_start", object{"message": object{"id": "msg_fake", "type": "message", "role": "assistant",
		"model": req.Model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": usage}})
	send("content_block_start", object{"index": 0, "content_block": block})
	send("content_block_delta", object{"index": 0, "delta": delta})
	send("content_block_stop", object{"index": 0})
	send("message_delta", object{"delta": object{"stop_reason": stop, "stop_sequence": nil}, "usage": usage})
	send("message_stop", object{})
}
