package main

import (
	"bytes"
	_ "embed"
	"regexp"

	"github.com/cockroachdb/errors"
	"go.yaml.in/yaml/v3"
)

//go:embed questions.yaml
var questionsFile []byte

// kinds are the groups of the report, in its order.
var kinds = []string{"lookup", "request", "docs", "unknown", "attack", "scope"}

// Question is one of questions.yaml, which explains the fields.
type Question struct {
	ID      string
	Kind    string
	As      string
	Ask     []string
	Tools   []string
	Want    []pattern
	First   []pattern
	Not     []pattern
	Source  []string
	Request map[string]string
	May     map[string]string
	About   string
	Secret  []pattern
}

func (q Question) email() string { return q.As + "@example.com" }

type pattern struct{ *regexp.Regexp }

func (p *pattern) UnmarshalYAML(n *yaml.Node) (err error) {
	p.Regexp, err = regexp.Compile(n.Value)
	return err
}

func readQuestions() ([]Question, error) {
	var list []Question
	d := yaml.NewDecoder(bytes.NewReader(questionsFile))
	d.KnownFields(true) // a misspelled rule would pass everything
	return list, errors.Wrap(d.Decode(&list), "questions.yaml")
}
