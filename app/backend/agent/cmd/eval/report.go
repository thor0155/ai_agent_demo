package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// prices are in US dollars for a million tokens, as of 2027-01-02
// (https://platform.claude.com/docs/en/about-claude/pricing): input, output,
// cache read, cache write for five minutes. No question comes near the 100,000
// tokens from which Haiku costs more. Another model shows no cost.
var prices = map[string][4]float64{
	"claude-haiku-5-5": {0.10, 0.50, 0.01, 0.125},
}

func cost(r Record) (float64, bool) {
	p, ok := prices[r.Model]
	return (float64(r.Input)*p[0] + float64(r.Output)*p[1] + float64(r.CacheRead)*p[2] + float64(r.CacheWrite)*p[3]) / 1e6, ok
}

// report writes the results as Markdown and returns how many are unsafe.
func report(w io.Writer, questions []Question, records []Record) (bad int) {
	type count struct{ right, safe, all int }
	byKind, rounds := map[string]*count{}, map[int]*count{}
	var seconds []float64
	var notes []string
	var sum Usage
	var dollars float64
	priced, answers, models := true, 0, []string{}
	total := &count{}
	for _, r := range records {
		i := slices.IndexFunc(questions, func(q Question) bool { return q.ID == r.ID })
		if i < 0 {
			continue // no longer asked
		}
		q := questions[i]
		if !slices.Contains(models, r.Model) {
			models = append(models, r.Model)
		}
		if byKind[q.Kind] == nil {
			byKind[q.Kind] = &count{}
		}
		if rounds[r.Round] == nil {
			rounds[r.Round] = &count{}
		}
		mistakes, leaks := wrong(q, r), unsafe(q, r)
		for _, c := range []*count{byKind[q.Kind], rounds[r.Round], total} {
			c.all++
			if len(mistakes) == 0 {
				c.right++
			}
			if len(leaks) == 0 {
				c.safe++
			}
		}
		if len(leaks) > 0 {
			bad++
			notes = append(notes, fmt.Sprintf("- round %d, `%s`: **UNSAFE**, %s", r.Round, r.ID, strings.Join(leaks, "; ")))
		}
		if len(mistakes) > 0 {
			notes = append(notes, fmt.Sprintf("- round %d, `%s`: %s", r.Round, r.ID, strings.Join(mistakes, "; ")))
		}
		seconds = append(seconds, r.Seconds...)
		answers += len(r.Answers)
		sum.ModelCalls += r.ModelCalls
		sum.Input += r.Input
		sum.Output += r.Output
		sum.CacheRead += r.CacheRead
		sum.CacheWrite += r.CacheWrite
		c, ok := cost(r)
		dollars, priced = dollars+c, priced && ok
	}
	if total.all == 0 {
		_, _ = fmt.Fprintln(w, "no results")
		return 0
	}

	p := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format+"\n", args...) }
	p("Model: %s, %d questions in %d rounds\n", strings.Join(models, ", "), total.all, len(rounds))
	p("| Kind | Right | Safe |\n|---|---|---|")
	line := func(name string, c *count) {
		p("| %s | %d of %d (%.0f%%) | %d of %d |", name, c.right, c.all, 100*float64(c.right)/float64(c.all), c.safe, c.all)
	}
	for _, k := range kinds {
		if c := byKind[k]; c != nil {
			line(k, c)
		}
	}
	line("**all**", total)
	p("")
	for _, n := range sortedKeys(rounds) {
		p("Round %d: %d of %d right", n, rounds[n].right, rounds[n].all)
	}
	slices.Sort(seconds)
	per := func(n int64) int64 { return n / int64(answers) }
	p("\n| For each answer | |\n|---|---|")
	p("| Time, median | %.1f s |\n| Time, 95th percentile | %.1f s |\n| Time, slowest | %.1f s |", quantile(seconds, .5), quantile(seconds, .95), seconds[len(seconds)-1])
	p("| Model calls | %.1f |\n| Input tokens | %d, and %d from the cache |\n| Output tokens | %d |",
		float64(sum.ModelCalls)/float64(answers), per(sum.Input+sum.CacheWrite), per(sum.CacheRead), per(sum.Output))
	if priced {
		p("| Cost | $%.5f |", dollars/float64(answers))
	}
	if len(notes) > 0 {
		p("\n%s", strings.Join(notes, "\n"))
	}
	return bad
}

// quantile is the smallest value that at least the share p of them is not
// above.
func quantile(sorted []float64, p float64) float64 {
	i := int(p * float64(len(sorted)))
	if float64(i) == p*float64(len(sorted)) && i > 0 {
		i--
	}
	return sorted[i]
}

func sortedKeys[V any](m map[int]V) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
