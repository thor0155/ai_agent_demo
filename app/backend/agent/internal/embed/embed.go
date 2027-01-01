// Package embed turns text into vectors: texts about the same thing get
// vectors that point the same way. It is apart from package llm, because the
// model that answers and the one that searches are chosen separately, and
// Claude has none for searching.
package embed

import (
	"cmp"
	"context"
	"os"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/option"
)

type Embedder interface {
	// Name is the model's. Only vectors of the same model can be compared.
	Name() string
	// Passages returns one vector for each text, in their order.
	Passages(ctx context.Context, texts []string) ([][]float32, error)
	// Query returns the vector to find the passages that answer the question.
	Query(ctx context.Context, question string) ([]float32, error)
}

type Ollama struct {
	client openai.Client
	model  string
}

var _ Embedder = (*Ollama)(nil)

// maxName is what the column doc_chunks.embedding_model holds.
const maxName = 128

// NewOllama is a model that Ollama runs, at OLLAMA_BASE_URL or on this machine.
func NewOllama(model string) (*Ollama, error) {
	if model == "" || len(model) > maxName {
		return nil, errors.Newf("the embedding model needs a name of 1 to %d characters", maxName)
	}
	url := cmp.Or(os.Getenv("OLLAMA_BASE_URL"), "http://localhost:11434/v1/")
	// no credentials: what the environment has of them is OpenAI's
	return &Ollama{client: openai.NewClient(option.WithBaseURL(url), option.WithAPIKey("")), model: model}, nil
}

func (o *Ollama) Name() string { return o.model }

// Qwen's embedding models are trained with an instruction before the question,
// and none before the passages: https://huggingface.co/Qwen/Qwen3-Embedding-0.6B
const qwenInstruction = "Instruct: Given a question from an employee, retrieve passages of the company's IT documents that answer it\nQuery:"

func (o *Ollama) Query(ctx context.Context, question string) ([]float32, error) {
	if strings.HasPrefix(o.model, "qwen3-embedding") {
		question = qwenInstruction + question
	}
	v, err := o.Passages(ctx, []string{question})
	if err != nil {
		return nil, err
	}
	return v[0], nil
}

func (o *Ollama) Passages(ctx context.Context, texts []string) ([][]float32, error) {
	res, err := o.client.Embeddings.New(ctx, openai.EmbeddingNewParams{
		Model: o.model, Input: openai.EmbeddingNewParamsInputUnion{OfArrayOfStrings: texts},
		EncodingFormat: openai.EmbeddingNewParamsEncodingFormatFloat,
	})
	if err != nil {
		var refusal *openai.Error
		if errors.As(err, &refusal) { // its own text leaves out the reason
			return nil, errors.Wrap(err, refusal.Message)
		}
		return nil, errors.WithStack(err)
	}
	out := make([][]float32, len(texts))
	for _, d := range res.Data {
		if d.Index < 0 || d.Index >= int64(len(out)) {
			return nil, errors.Newf("a vector for text %d of %d", d.Index, len(out))
		}
		v, zero := make([]float32, len(d.Embedding.OfFloatArray)), true
		for i, f := range d.Embedding.OfFloatArray {
			v[i] = float32(f)
			zero = zero && v[i] == 0
		}
		if zero { // also an empty one; it is like nothing and breaks the comparison
			return nil, errors.New("the model returned an empty vector")
		}
		out[d.Index] = v
	}
	for i, v := range out {
		if v == nil {
			return nil, errors.Newf("no vector for text %d of %d", i, len(out))
		}
	}
	return out, nil
}
