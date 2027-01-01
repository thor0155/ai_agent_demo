package embed

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// serve is the model behind an API that answers with body, and what it was sent.
func serve(t *testing.T, model string, status int, body string) (*Ollama, *http.Header, *[]string) {
	var header http.Header
	var input []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Input []string }
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		header, input = r.Header, req.Input
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("OLLAMA_BASE_URL", srv.URL)
	t.Setenv("OPENAI_API_KEY", "secret-key")
	o, err := NewOllama(model)
	require.NoError(t, err)
	return o, &header, &input
}

func TestPassages(t *testing.T) {
	o, header, input := serve(t, "m", 200, `{"data":[{"index":1,"embedding":[3,4]},{"index":0,"embedding":[1,2]}]}`)
	got, err := o.Passages(t.Context(), []string{"a", "b"})
	require.NoError(t, err)
	assert.Equal(t, [][]float32{{1, 2}, {3, 4}}, got, "in the order of the texts")
	assert.Equal(t, []string{"a", "b"}, *input)
	assert.Empty(t, header.Get("Authorization"), "OpenAI's key is not for Ollama")
}

func TestQueryInstruction(t *testing.T) {
	const one = `{"data":[{"index":0,"embedding":[1]}]}`
	o, _, input := serve(t, "bge-m3", 200, one)
	_, err := o.Query(t.Context(), "密碼？")
	require.NoError(t, err)
	assert.Equal(t, []string{"密碼？"}, *input)

	o, _, input = serve(t, "qwen3-embedding:0.6b", 200, one)
	_, err = o.Query(t.Context(), "密碼？")
	require.NoError(t, err)
	assert.Equal(t, []string{qwenInstruction + "密碼？"}, *input)
}

func TestUnusableAnswers(t *testing.T) {
	for name, body := range map[string]string{
		"one missing": `{"data":[{"index":0,"embedding":[1]}]}`,
		"no such one": `{"data":[{"index":0,"embedding":[1]},{"index":2,"embedding":[1]}]}`,
		"empty":       `{"data":[{"index":0,"embedding":[1]},{"index":1,"embedding":[]}]}`,
		"all zero":    `{"data":[{"index":0,"embedding":[1]},{"index":1,"embedding":[0]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			o, _, _ := serve(t, "m", 200, body)
			_, err := o.Passages(t.Context(), []string{"a", "b"})
			assert.Error(t, err)
		})
	}
	o, _, _ := serve(t, "m", 404, `{"error":{"message":"model \"m\" not found, try pulling it first"}}`)
	_, err := o.Query(t.Context(), "a")
	assert.ErrorContains(t, err, "try pulling it first")
}

func TestModelNeedsAName(t *testing.T) {
	_, err := NewOllama("")
	assert.Error(t, err)
}
