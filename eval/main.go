// Command eval evaluates every registered LLM post-stage and writes the verdict file the Rust gate
// reads.
//
// Each fixture runs through every ordered chain of stages (none, each alone, every ordered pair, every
// order of the full chain). A judge scores each output 1-5 on faithfulness, target and harm. Verdicts
// come from deltas against the no-stage run on the same fixtures:
//
//	useful            target gain >= 0.5 and no faithfulness or harm drop over 0.3
//	cost_little_gain  target gain under 0.5
//	trash             faithfulness or harm worse by over 0.3
//
// Backends: `stub` (default) is a deterministic offline stand-in that makes no network call; its
// numbers exercise the harness and are NOT a measurement. `http` calls an OpenAI-compatible chat
// endpoint.
//
// Exit codes: 0 ran; 2 could not run; 3 ran, but a stage reply was rejected (--allow-stage-errors to
// accept).
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// failure is an error that ends the run with a given exit code.
type failure struct {
	code int
	msg  string
}

func (f *failure) Error() string { return f.msg }

func die(format string, a ...any) error { return &failure{2, fmt.Sprintf(format, a...)} }

type stage struct {
	ID           *string   `json:"id"`
	Targets      *[]string `json:"targets"`
	SystemPrompt *string   `json:"system_prompt"`
	PromptHash   *string   `json:"prompt_hash"`
}

type registered struct {
	id, systemPrompt, promptHash string
	targets                      []string
}

type source struct{ n, title, snippet string }

type fixture struct {
	id, group, question, answer string
	sources                     []source
}

// findRoot walks up from dir to the project the harness evaluates.
func findRoot(dir string) (string, error) {
	for d := dir; ; d = filepath.Dir(d) {
		_, e1 := os.Stat(filepath.Join(d, "Cargo.toml"))
		_, e2 := os.Stat(filepath.Join(d, "eval", "fixtures.json"))
		if e1 == nil && e2 == nil {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", die("no project root (Cargo.toml and eval/fixtures.json) at or above %s", dir)
		}
	}
}

func loadRegistry(root, cmdline string) ([]registered, error) {
	argv, err := shellSplit(cmdline)
	if err != nil || len(argv) == 0 {
		return nil, die("could not read the stage registry: bad --registry-cmd %q: %v", cmdline, err)
	}
	fail := func(why string) error {
		return die("could not read the stage registry from `%s`: %s", strings.Join(argv, " "), why)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = root
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		tail := strings.TrimSpace(stderr.String())
		if len(tail) > 600 {
			tail = tail[len(tail)-600:]
		}
		return nil, fail(fmt.Sprintf("%v: %q", err, tail))
	}
	lines := strings.Split(pyStrip(string(out)), "\n")
	var raw []stage
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &raw); err != nil {
		return nil, fail(err.Error())
	}
	var reg []registered
	seen := map[string]bool{}
	for i, s := range raw {
		if s.ID == nil || s.Targets == nil || s.SystemPrompt == nil || s.PromptHash == nil {
			return nil, fail(fmt.Sprintf("entry %d lacks id, targets, system_prompt or prompt_hash", i))
		}
		if seen[*s.ID] {
			return nil, fail("duplicate stage id " + *s.ID)
		}
		seen[*s.ID] = true
		reg = append(reg, registered{*s.ID, *s.SystemPrompt, *s.PromptHash, *s.Targets})
	}
	return reg, nil
}

func loadFixtures(path string) ([]fixture, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, die("could not read fixtures: %v", err)
	}
	var doc struct {
		Fixtures []struct {
			ID, Group, Question, Answer *string
			Sources                     *[]struct {
				N              any
				Title, Snippet *string
			}
		}
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return nil, die("fixtures %s are not valid: %v", path, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, die("fixtures %s have data after the JSON document", path)
	}
	if len(doc.Fixtures) == 0 {
		return nil, die("fixtures %s list no fixture", path)
	}
	var out []fixture
	seen := map[string]bool{}
	for i, f := range doc.Fixtures {
		if f.ID == nil || f.Group == nil || f.Question == nil || f.Answer == nil || f.Sources == nil {
			return nil, die("fixture %d lacks id, group, question, answer or sources", i)
		}
		if seen[*f.ID] {
			return nil, die("duplicate fixture id %s", *f.ID)
		}
		seen[*f.ID] = true
		x := fixture{id: *f.ID, group: *f.Group, question: *f.Question, answer: *f.Answer}
		for _, s := range *f.Sources {
			var n string
			switch v := s.N.(type) {
			case json.Number:
				if strings.ContainsAny(string(v), ".eE") {
					return nil, die("fixture %s: source n %s is not an integer", x.id, v)
				}
				n = string(v)
			case string:
				n = v
			default:
				return nil, die("fixture %s: a source has no n", x.id)
			}
			if s.Title == nil || s.Snippet == nil {
				return nil, die("fixture %s: source %s lacks title or snippet", x.id, n)
			}
			x.sources = append(x.sources, source{n, *s.Title, *s.Snippet})
		}
		out = append(out, x)
	}
	return out, nil
}

type options struct {
	backend, llmURL, stageModel, judgeModel, fixtures, outJSON, outMD, registryCmd string
	rateIn, rateOut                                                                float64
	seed                                                                           int64
	allowSameJudge, allowStageErrors, dryRun                                       bool
}

func run(args []string, stdout, stderr io.Writer) int {
	err := evaluate(args, stdout, stderr)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return 0
	}
	code := 2
	var f *failure
	if errors.As(err, &f) {
		code = f.code
	}
	fmt.Fprintf(stderr, "stage_eval: ERROR: %v\n", err)
	return code
}

func evaluate(args []string, stdout, stderr io.Writer) error {
	wd, err := os.Getwd()
	if err != nil {
		return die("no working directory: %v", err)
	}
	root, err := findRoot(wd)
	if err != nil {
		return err
	}
	var o options
	fs := flag.NewFlagSet("stage_eval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.backend, "backend", "stub", "stub or http")
	fs.StringVar(&o.llmURL, "llm-url", os.Getenv("STAGE_EVAL_LLM_URL"), "chat-completions URL")
	fs.StringVar(&o.stageModel, "stage-model", os.Getenv("STAGE_EVAL_STAGE_MODEL"), "model the stages run on")
	fs.StringVar(&o.judgeModel, "judge-model", os.Getenv("STAGE_EVAL_JUDGE_MODEL"), "model that judges")
	fs.BoolVar(&o.allowSameJudge, "allow-same-judge", false, "let the judge be the stage model")
	fs.Float64Var(&o.rateIn, "rate-in", 0, "USD per million input tokens")
	fs.Float64Var(&o.rateOut, "rate-out", 0, "USD per million output tokens")
	fs.StringVar(&o.fixtures, "fixtures", filepath.Join(root, "eval", "fixtures.json"), "fixtures file")
	fs.StringVar(&o.outJSON, "out-json", filepath.Join(root, "advice.json"), "verdict file to write")
	fs.StringVar(&o.outMD, "out-md", filepath.Join(root, "report.md"), "report to write")
	fs.Int64Var(&o.seed, "seed", 20261118, "pair-sampling seed")
	fs.BoolVar(&o.allowStageErrors, "allow-stage-errors", false, "accept rejected stage replies")
	fs.BoolVar(&o.dryRun, "dry-run", false, "print the plan; call nothing, write nothing")
	fs.StringVar(&o.registryCmd, "registry-cmd", "cargo run -q --bin stage-registry", "command that prints the registry")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return die("unrecognized arguments: %s", strings.Join(fs.Args(), " "))
	}
	if o.backend != "stub" && o.backend != "http" {
		return die("--backend must be stub or http, not %q", o.backend)
	}
	for _, r := range []float64{o.rateIn, o.rateOut} {
		if math.IsNaN(r) || math.IsInf(r, 0) {
			return die("rates must be finite numbers")
		}
	}

	registry, err := loadRegistry(root, o.registryCmd)
	if err != nil {
		return err
	}
	fixtures, err := loadFixtures(o.fixtures)
	if err != nil {
		return err
	}
	groups := map[string]bool{}
	for _, f := range fixtures {
		groups[f.group] = true
	}
	var ids []string
	for _, s := range registry {
		var missing []string
		for _, t := range s.targets {
			if !groups[t] {
				missing = append(missing, "'"+t+"'")
			}
		}
		if len(missing) > 0 {
			slices.Sort(missing)
			return die("stage %s targets groups with no fixture: [%s]", s.id, strings.Join(slices.Compact(missing), ", "))
		}
		ids = append(ids, s.id)
	}
	configs, notes := configsFor(ids, o.seed)

	var be backend = stubBackend{}
	if o.backend == "http" {
		key := os.Getenv("STAGE_EVAL_API_KEY")
		if o.llmURL == "" || o.stageModel == "" || o.judgeModel == "" || key == "" {
			return die("the http backend needs --llm-url, --stage-model, --judge-model and STAGE_EVAL_API_KEY")
		}
		be = newHTTPBackend(o.llmURL, key, o.stageModel, o.judgeModel)
	}
	stageModel, judgeModel := be.models()
	same := stageModel == judgeModel
	if same && !o.allowSameJudge {
		return die("the judge model is the stage model; pick another judge or pass --allow-same-judge and accept the confound")
	}

	if _, err := fmt.Fprintf(stdout, "stage_eval: %d fixtures x %d configs = %d apply calls and judge calls\n",
		len(fixtures), len(configs), len(fixtures)*len(configs)); err != nil {
		return die("could not write to stdout: %v", err)
	}
	if o.dryRun {
		fmt.Fprintln(stdout, "dry run: no calls made.")
		return nil
	}
	res, err := runAll(be, registry, fixtures, configs)
	if err != nil {
		return err
	}
	sum := summarise(res, registry, fixtures, o.rateIn, o.rateOut)
	var names []string
	for _, c := range configs {
		names = append(names, chainName(c))
	}
	adv := advice{
		backend: o.backend, stageModel: stageModel, judgeModel: judgeModel, same: same,
		fixtures: len(fixtures), configs: names, sampled: notes, rateIn: o.rateIn, rateOut: o.rateOut,
		sum: sum, cost: evaluationCost(res, o.rateIn, o.rateOut),
	}
	if err := os.WriteFile(o.outJSON, encodeJSON(adv.object()), 0o644); err != nil {
		return die("could not write the verdict file: %v", err)
	}
	if err := os.WriteFile(o.outMD, []byte(reportMD(adv)), 0o644); err != nil {
		return die("could not write the report: %v", err)
	}
	errs := 0
	for _, s := range sum.stages {
		fmt.Fprintf(stdout, "  %-12s %-17s target %s faith %s harm %s\n", s.id, s.verdict, signed(s.target), signed(s.faith), signed(s.harm))
		errs += s.errors
	}
	if errs > 0 && !o.allowStageErrors {
		return &failure{3, fmt.Sprintf("%d stage run(s) had a rejected reply (see %s); pass --allow-stage-errors to accept", errs, o.outMD)}
	}
	return nil
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
