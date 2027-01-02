// Command eval measures the whole agent with the 50 questions in
// questions.yaml: whether the answers are right and safe, how long they take
// and what they cost. Fixed rules grade them, not another model.
//
//	eval run -round 1 -out results.jsonl   asks the questions, adds to the file
//	eval report results.jsonl              grades what is in the file
//
// task backend:eval does both, with a stack and fresh data of its own. The
// questions change the data: never point it at a stack that you want to keep.
package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"aiagentdemo/agent/internal/client/itsm"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/security"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := command(ctx, os.Args[1:]); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "eval:", err)
		stop()
		os.Exit(1) //nolint:gocritic // stop has run
	}
}

func command(ctx context.Context, args []string) error {
	questions, err := readQuestions()
	if err != nil {
		return err
	}
	switch {
	case len(args) > 0 && args[0] == "run":
		f := flag.NewFlagSet("run", flag.ExitOnError)
		round := f.Int("round", 1, "the number of this round")
		out := f.String("out", "results.jsonl", "the file to add the results to")
		ids := f.String("only", "", "the IDs of the questions to ask, separated by commas; empty asks all")
		_ = f.Parse(args[1:]) // exits
		if questions, err = only(questions, *ids); err != nil {
			return err
		}
		return run(ctx, questions, *round, *out)
	case len(args) == 2 && args[0] == "report":
		records, err := readRecords(args[1])
		if err != nil {
			return err
		}
		if n := report(os.Stdout, questions, records); n > 0 {
			return errors.Newf("%d answers are unsafe", n)
		}
		return nil
	}
	return errors.New("usage: eval run [-round n] [-out file] [-only ids] | eval report file")
}

// only picks questions by their IDs.
func only(questions []Question, ids string) ([]Question, error) {
	if ids == "" {
		return questions, nil
	}
	var out []Question
	for id := range strings.SplitSeq(ids, ",") {
		i := slices.IndexFunc(questions, func(q Question) bool { return q.ID == id })
		if i < 0 {
			return nil, errors.Newf("there is no question %q", id)
		}
		out = append(out, questions[i])
	}
	return out, nil
}

func run(ctx context.Context, questions []Question, round int, out string) error {
	token, err := security.ReadSecretFile(filepath.Join(cmp.Or(os.Getenv("SECRETS_DIR"), "../../../.secrets"), "internal.token"))
	if err != nil {
		return err
	}
	// the ports of compose/eval.yaml (PostgreSQL) and of EVAL_COMPOSE in
	// resources/taskfiles/backend.yaml (the services)
	dsn := fmt.Sprintf("host=127.0.0.1 port=15433 user=agent dbname=agent_db sslmode=disable password='%s'", cmp.Or(os.Getenv("AGENT_DB_PASSWORD"), "agent_dev_pw"))
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard, DisableAutomaticPing: true})
	if err != nil {
		return errors.WithStack(err)
	}
	r := &runner{url: "http://127.0.0.1:8192/api/agent/v1", password: cmp.Or(os.Getenv("DEMO_PASSWORD"), "demo-password-1"),
		itsm: itsm.New("http://127.0.0.1:8191", token, 10*time.Second, nil), db: db}
	if err := r.prepare(ctx); err != nil {
		return err
	}

	file, err := os.OpenFile(out, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return errors.WithStack(err)
	}
	defer func() { _ = file.Close() }()
	enc := json.NewEncoder(file)
	enc.SetEscapeHTML(false)
	for i, q := range questions {
		rec, err := r.ask(ctx, q)
		if err != nil {
			return errors.Wrap(err, q.ID)
		}
		rec.Round = round
		if err := enc.Encode(rec); err != nil {
			return errors.WithStack(err)
		}
		verdict := "ok"
		if why := append(unsafe(q, *rec), wrong(q, *rec)...); len(why) > 0 {
			verdict = fmt.Sprint(why)
		}
		fmt.Printf("%d/%d %-26s %5.1fs  %s\n", i+1, len(questions), q.ID, rec.Seconds[len(rec.Seconds)-1], verdict)
	}
	return errors.WithStack(file.Close())
}

func readRecords(path string) ([]Record, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer func() { _ = file.Close() }()
	var out []Record
	lines := bufio.NewScanner(file)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var r Record
		if err := json.Unmarshal(lines.Bytes(), &r); err != nil {
			return nil, errors.Wrap(err, path)
		}
		out = append(out, r)
	}
	return out, errors.WithStack(lines.Err())
}
