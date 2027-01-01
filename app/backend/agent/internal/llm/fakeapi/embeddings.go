package fakeapi

import (
	"encoding/json"
	"hash/fnv"
	"net/http"
)

const dimensions = 256

// embeddings speaks the Embeddings API. A vector counts the pairs of
// neighboring characters, so texts are alike when they share words; of the
// meaning it knows nothing.
func embeddings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model string   `json:"model"`
		Input []string `json:"input"`
	}
	if !read(w, r, &req) {
		return
	}
	list := make([]any, 0, len(req.Input))
	for i, text := range req.Input {
		list = append(list, object{"object": "embedding", "index": i, "embedding": vector(text)})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(object{"object": "list", "model": req.Model, "data": list,
		"usage": object{"prompt_tokens": 0, "total_tokens": 0}})
}

func vector(text string) []float64 {
	v := make([]float64, dimensions)
	runes := []rune(text + "\n") // one character makes a pair too
	for i := range len(runes) - 1 {
		h := fnv.New32a()
		_, _ = h.Write([]byte(string(runes[i : i+2])))
		v[h.Sum32()%dimensions]++
	}
	return v
}
