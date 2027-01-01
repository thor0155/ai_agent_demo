package fakeapi

import (
	"fmt"
	"net/http"
)

// chatCompletions speaks OpenAI's Chat Completions API.
func chatCompletions(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if !read(w, r, &req) {
		return
	}
	// the results, each a message of its own, or the employee's message
	i := len(req.Messages)
	for i > 0 && req.Messages[i-1].Role == "tool" {
		i--
	}
	var t turn
	for _, m := range req.Messages[i:] {
		t.results = append(t.results, m.Content)
	}
	if len(t.results) == 0 {
		if i == 0 || req.Messages[i-1].Role != "user" {
			unreadable(w)
			return
		}
		t.question = req.Messages[i-1].Content
	}

	a := t.answer()
	delta, finish := object{"role": "assistant", "content": "（假模型，openai 格式）" + a.text}, "stop"
	if a.tool != "" {
		// the same ID in every answer, as some providers do
		delta = object{"role": "assistant", "content": nil, "tool_calls": []any{object{"index": 0, "id": "0", "type": "function",
			"function": object{"name": a.tool, "arguments": a.input}}}}
		finish = "tool_calls"
	}
	chunk := func(choices []any, usage any) {
		data(w, object{"id": "chatcmpl-fake", "object": "chat.completion.chunk", "created": 0, "model": req.Model, "choices": choices, "usage": usage})
	}
	w.Header().Set("Content-Type", "text/event-stream")
	chunk([]any{object{"index": 0, "delta": delta, "finish_reason": nil}}, nil)
	chunk([]any{object{"index": 0, "delta": object{}, "finish_reason": finish}}, nil)
	chunk([]any{}, object{"prompt_tokens": 100, "completion_tokens": 10, "total_tokens": 110})
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
}
