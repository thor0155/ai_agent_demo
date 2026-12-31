// Package tool is what the model can ask the backend to do. A tool gets the
// caller from the sign-in and the input from the model, and never takes one
// for the other.
package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"io"

	"aiagentdemo/agent/internal/llm"

	"github.com/cockroachdb/errors"
)

// Caller is the signed-in employee a tool runs for.
type Caller struct {
	AccountID  uint64
	ItsmUserID uint64
	RunID      uint64 // the run the call belongs to
}

type Tool interface {
	Spec() llm.ToolSpec
	// Run returns the result as JSON for the model. A Refusal tells the model
	// why; it is told of any other error only that the tool failed.
	Run(ctx context.Context, caller Caller, input json.RawMessage) (json.RawMessage, error)
}

// Refusal is a call that was not carried out because of what was asked. The
// model reads the message.
type Refusal struct {
	Code    string
	Message string
}

func (r *Refusal) Error() string { return r.Code + ": " + r.Message }

// CodeInvalidInput: the input does not fit the tool's schema.
const CodeInvalidInput = "InvalidInput"

func InvalidInput(message string) error { return &Refusal{Code: CodeInvalidInput, Message: message} }

type typed[I any] struct {
	spec llm.ToolSpec
	run  func(ctx context.Context, caller Caller, in I) (any, error)
}

// New makes a tool whose input is decoded into I. A field that I does not
// have is refused, not ignored: a model that sends a user ID learns that
// there is no such thing.
func New[I any](spec llm.ToolSpec, run func(ctx context.Context, caller Caller, in I) (any, error)) Tool {
	return &typed[I]{spec: spec, run: run}
}

func (t *typed[I]) Spec() llm.ToolSpec { return t.spec }

func (t *typed[I]) Run(ctx context.Context, caller Caller, input json.RawMessage) (json.RawMessage, error) {
	var in I
	d := json.NewDecoder(bytes.NewReader(input))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		return nil, InvalidInput(err.Error())
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, InvalidInput("more than one JSON value")
	}
	out, err := t.run(ctx, caller, in)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(out)
	return b, errors.WithStack(err)
}

// Set is the tools of an agent, in a fixed order.
type Set struct {
	specs  []llm.ToolSpec
	byName map[string]Tool
}

func NewSet(tools ...Tool) (*Set, error) {
	s := &Set{byName: make(map[string]Tool, len(tools))}
	for _, t := range tools {
		spec := t.Spec()
		if _, ok := s.byName[spec.Name]; ok {
			return nil, errors.Newf("two tools are named %q", spec.Name)
		}
		s.byName[spec.Name] = t
		s.specs = append(s.specs, spec)
	}
	return s, nil
}

func (s *Set) Specs() []llm.ToolSpec { return s.specs }

func (s *Set) Find(name string) (Tool, bool) {
	t, ok := s.byName[name]
	return t, ok
}
