package doctool

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"

	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/model"

	"github.com/cockroachdb/errors"
)

var (
	// marks are one or more in the same brackets, as models also write them.
	// Plain numbers count too: they would pass for the ones that Number gives.
	marks  = regexp.MustCompile(`[ \t]*[\[［【]\s*(?:D\d+|\d{1,2})(?:\s*[,，、]\s*(?:D\d+|\d{1,2}))*\s*[\]］】]`)
	number = regexp.MustCompile(`D(\d+)`)
)

// Sources are the passages that the answer rests on, in the order it names
// them. Only what the tool has returned in the conversation counts: earlier
// are the messages before the run, run those of it. When the run searched and
// the answer names nothing that was found, they are all that it found, without
// a number. Nil means that documents have no part in the answer.
func Sources(earlier, run []llm.Message, answer string) ([]model.Source, error) {
	before, err := found(earlier)
	if err != nil {
		return nil, err
	}
	now, err := found(run)
	if err != nil {
		return nil, err
	}
	known := map[uint64]model.Source{}
	for _, s := range append(before, now...) {
		known[s.ID] = s
	}
	var cited []model.Source
	for _, m := range marks.FindAllString(answer, -1) {
		for _, id := range ids(m) {
			if s, ok := known[id]; ok {
				delete(known, id) // once
				s.Number = len(cited) + 1
				cited = append(cited, s)
			}
		}
	}
	if len(cited) > 0 {
		return cited, nil
	}
	return now, nil
}

// found are the passages in the tool's results, each once. It is nil when the
// tool returned no result.
func found(messages []llm.Message) ([]model.Source, error) {
	results, err := llm.ResultsOf(messages, name)
	if err != nil || len(results) == 0 {
		return nil, err
	}
	out, seen := []model.Source{}, map[uint64]bool{}
	for _, content := range results {
		var r result
		if err := json.Unmarshal([]byte(content), &r); err != nil {
			return nil, errors.WithStack(err)
		}
		for _, p := range r.Passages {
			for _, id := range ids(p.Source) { // one
				if !seen[id] {
					seen[id] = true
					out = append(out, model.Source{ID: id, Document: p.Document, Section: p.Section, Text: p.Text})
				}
			}
		}
	}
	return out, nil
}

func ids(mark string) []uint64 {
	var out []uint64
	for _, m := range number.FindAllStringSubmatch(mark, -1) {
		if id, err := strconv.ParseUint(m[1], 10, 64); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// Number puts the sources' numbers in place of the marks: [D7] becomes [1].
// A mark that is not of a source is made up, and goes, as does a number that
// the model wrote itself.
func Number(answer string, sources []model.Source) string {
	numbers := map[uint64]int{}
	for _, s := range sources {
		if s.Number > 0 {
			numbers[s.ID] = s.Number
		}
	}
	return marks.ReplaceAllStringFunc(answer, func(m string) string {
		out := ""
		for _, id := range ids(m) {
			if n, ok := numbers[id]; ok {
				out += fmt.Sprintf("[%d]", n)
			}
		}
		if out != "" && (m[0] == ' ' || m[0] == '\t') {
			out = " " + out
		}
		return out
	})
}
