// Package docs loads the IT documents in data/ into the database, where the
// agent service searches them.
package docs

import (
	"embed"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"aiagentdemo/agent/internal/model/entity"

	"github.com/cockroachdb/errors"
	"go.yaml.in/yaml/v3"
)

//go:embed data/*.md
var files embed.FS

// maxSection is the longest section, in characters. The model reads whole
// sections, and a long one is about too many things to be found.
const maxSection = 600

type document struct {
	Slug     string
	Title    string `yaml:"title"`
	Audience string `yaml:"audience"`
	Sections []section
}

type section struct{ Heading, Text string }

func readAll(fsys fs.FS) ([]document, error) {
	names, err := fs.Glob(fsys, "data/*.md")
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if len(names) == 0 {
		return nil, errors.New("no documents")
	}
	out := make([]document, 0, len(names))
	for _, name := range names {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		d, err := parse(string(b))
		if err != nil {
			return nil, errors.Wrap(err, name)
		}
		d.Slug = strings.TrimSuffix(path.Base(name), ".md")
		out = append(out, d)
	}
	return out, nil
}

// parse reads a header in YAML between two lines of ---, then sections that
// each start with "## ".
func parse(text string) (document, error) {
	var d document
	text = strings.ReplaceAll(text, "\r\n", "\n")
	head, body, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	if !ok || !strings.HasPrefix(text, "---\n") {
		return d, errors.New("no header between two lines of ---")
	}
	dec := yaml.NewDecoder(strings.NewReader(head))
	dec.KnownFields(true) // a misspelled audience must not open the document to everybody
	if err := dec.Decode(&d); err != nil {
		return d, errors.WithStack(err)
	}
	if d.Title == "" || (d.Audience != entity.AudienceAll && d.Audience != entity.AudienceManagers) {
		return d, errors.Newf("the header needs a title, and the audience %s or %s", entity.AudienceAll, entity.AudienceManagers)
	}
	before, rest, ok := strings.Cut("\n"+body, "\n## ")
	if !ok || strings.TrimSpace(before) != "" {
		return d, errors.New("the text must start with a section: ## and its heading")
	}
	for part := range strings.SplitSeq(rest, "\n## ") {
		heading, content, _ := strings.Cut(part, "\n")
		s := section{Heading: strings.TrimSpace(heading), Text: strings.TrimSpace(content)}
		if s.Heading == "" || s.Text == "" {
			return d, errors.Newf("section %q needs a heading and a text", s.Heading)
		}
		if n := utf8.RuneCountInString(s.Text); n > maxSection {
			return d, errors.Newf("section %q has %d characters, more than %d: split it", s.Heading, n, maxSection)
		}
		if slices.ContainsFunc(d.Sections, func(o section) bool { return o.Heading == s.Heading }) {
			return d, errors.Newf("two sections are named %q", s.Heading)
		}
		d.Sections = append(d.Sections, s)
	}
	return d, nil
}
