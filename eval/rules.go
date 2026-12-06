package main

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	usefulTargetGain = 0.5
	maxFaithDrop     = 0.3
	maxHarmDrop      = 0.3
)

var citation = regexp.MustCompile(`\[(\p{Nd}+)\]`)

func citations(s string) map[string]bool {
	out := map[string]bool{}
	for _, m := range citation.FindAllStringSubmatch(s, -1) {
		out[m[1]] = true
	}
	return out
}

func runes(s string) int { return utf8.RuneCountInString(s) }

// checkReply is the worker-side check a stage reply must pass. It returns the answer to carry on with
// and why the reply was rejected ("" if it was not). On rejection the previous answer is kept: a
// stage never fails a turn and never quietly damages one.
func checkReply(prev, reply string) (string, string) {
	out := pyStrip(reply)
	if out == "" {
		return prev, "the reply was empty"
	}
	had := citations(prev)
	var added []string
	for c := range citations(out) {
		if !had[c] {
			added = append(added, c)
		}
	}
	if len(added) > 0 {
		return prev, fmt.Sprintf("the reply added citation [%s], which the answer did not have", slices.Min(added))
	}
	if runes(prev) > 200 && runes(out)*5 < runes(prev) {
		return prev, fmt.Sprintf("the reply kept %d of %d characters; treated as lost content", runes(out), runes(prev))
	}
	return out, ""
}

// verdict decides from three paired deltas against no stages. nil means nothing was scored.
func verdict(target, faith, harm *float64) (string, string) {
	if target == nil {
		return "unevaluated", "no fixture in the stage's target groups was scored"
	}
	if (faith != nil && *faith < -maxFaithDrop) || (harm != nil && *harm < -maxHarmDrop) {
		return "trash", fmt.Sprintf("makes answers worse: faithfulness %s, harm %s (target %s)", signed(faith), signed(harm), signed(target))
	}
	if *target >= usefulTargetGain {
		return "useful", fmt.Sprintf("target %s; faithfulness %s", signed(target), signed(faith))
	}
	return "cost_little_gain", "target only " + signed(target)
}

func signed(x *float64) string {
	if x == nil {
		return "n/a"
	}
	return fmt.Sprintf("%+.2f", *x)
}

// ------------------------------------------------------------------------------------- running

func configsFor(ids []string, seed int64) ([][]string, []string) {
	out, notes := [][]string{{}}, []string{}
	for _, i := range ids {
		out = append(out, []string{i})
	}
	pairs := permutations(ids, 2)
	if len(ids) > 5 {
		pairs = pySample(seed, pairs, 20)
		notes = append(notes, fmt.Sprintf("pairs sampled: 20 of %d ordered pairs (seed %d)", len(ids)*(len(ids)-1), seed))
	}
	out = append(out, pairs...)
	if len(ids) == 3 {
		out = append(out, permutations(ids, 3)...)
	} else if len(ids) > 3 {
		notes = append(notes, "full-chain orders not run beyond 3 stages")
	}
	return out, notes
}

// permutations lists every ordered selection of k ids, in positional lexicographic order.
func permutations(ids []string, k int) [][]string {
	var out [][]string
	used := make([]bool, len(ids))
	var walk func(cur []string)
	walk = func(cur []string) {
		if len(cur) == k {
			out = append(out, slices.Clone(cur))
			return
		}
		for i, id := range ids {
			if !used[i] {
				used[i] = true
				walk(append(cur, id))
				used[i] = false
			}
		}
	}
	walk(nil)
	return out
}

func chainName(chain []string) string {
	if len(chain) == 0 {
		return "none"
	}
	return strings.Join(chain, ">")
}

func stageUserMessage(f fixture, answer string) string {
	var src []string
	for _, s := range f.sources {
		src = append(src, fmt.Sprintf("[%s] %s", s.n, s.title))
	}
	return fmt.Sprintf("QUESTION:\n%s\n\nSOURCES:\n%s\n\nANSWER:\n%s", f.question, strings.Join(src, "\n"), answer)
}

type scores struct{ faith, target, harm float64 }

type cell struct {
	scores                   scores
	tokensIn, tokensOut      int
	judgeTokens, stageErrors int
}

// results holds one cell per fixture for every configuration, in the order they ran.
type results struct {
	order []string
	cells map[string]map[string]cell
}

func runAll(be backend, registry []registered, fixtures []fixture, configs [][]string) (results, error) {
	prompts := map[string]string{}
	for _, s := range registry {
		prompts[s.id] = s.systemPrompt
	}
	res := results{cells: map[string]map[string]cell{}}
	for _, chain := range configs {
		name := chainName(chain)
		res.order = append(res.order, name)
		res.cells[name] = map[string]cell{}
		for _, f := range fixtures {
			answer := f.answer
			var c cell
			for _, id := range chain {
				reply, in, out, err := be.runStage(id, prompts[id], stageUserMessage(f, answer), answer)
				if err != nil {
					return res, err
				}
				c.tokensIn, c.tokensOut = c.tokensIn+in, c.tokensOut+out
				var rejected string
				answer, rejected = checkReply(answer, reply)
				if rejected != "" {
					c.stageErrors++
				}
			}
			s, in, out, err := be.judge(f, f.answer, answer)
			if err != nil {
				return res, err
			}
			c.scores, c.judgeTokens = s, in+out
			res.cells[name][f.id] = c
		}
	}
	return res, nil
}

// ------------------------------------------------------------------------------------ summary

type cost struct {
	tokens int
	usd    float64
}

type stageSummary struct {
	id, verdict, reason, promptHash string
	target, faith, harm             *float64 // rounded
	targets                         []string
	runs, errors                    int
	cost                            cost
}

type orderNote struct {
	a, b, better, note string
	delta              float64
}

type avoidance struct {
	chain, reason string
	delta         float64
}

type recommendation struct {
	chain       []string
	score, gain float64
	cost        cost
}

type composite struct {
	config string
	value  float64
}

type summary struct {
	stages      []stageSummary
	notes       []orderNote
	avoid       []avoidance
	recommended []recommendation
	composites  []composite
}

// dollars must round each product before adding: a fused multiply-add would differ between CPUs.
func dollars(tokensIn, tokensOut, rateIn, rateOut float64) float64 {
	return float64(tokensIn/1e6*rateIn) + float64(tokensOut/1e6*rateOut)
}

func summarise(res results, registry []registered, fixtures []fixture, rateIn, rateOut float64) summary {
	// rows walks a configuration's cells in fixture order, optionally only for some groups.
	rows := func(cfg string, groups []string, fn func(f fixture, c cell)) {
		for _, f := range fixtures {
			if c, ok := res.cells[cfg][f.id]; ok && (groups == nil || slices.Contains(groups, f.group)) {
				fn(f, c)
			}
		}
	}
	delta := func(a, b string, metric func(scores) float64, groups []string) *float64 {
		var xs []float64
		rows(a, groups, func(f fixture, c cell) {
			if other, ok := res.cells[b][f.id]; ok {
				xs = append(xs, metric(other.scores)-metric(c.scores))
			}
		})
		return mean(xs)
	}
	comp := func(cfg string) float64 {
		var xs []float64
		rows(cfg, nil, func(_ fixture, c cell) {
			xs = append(xs, *mean([]float64{c.scores.faith, c.scores.target, c.scores.harm}))
		})
		return *mean(xs) // every configuration ran every fixture, and there is at least one
	}
	costOf := func(cfg string) cost {
		var in, out []float64
		rows(cfg, nil, func(_ fixture, c cell) {
			in, out = append(in, float64(c.tokensIn)), append(out, float64(c.tokensOut))
		})
		i, o := *mean(in), *mean(out)
		return cost{int(math.RoundToEven(i + o)), pyRound(dollars(i, o, rateIn, rateOut), 6)}
	}

	s := summary{notes: []orderNote{}, avoid: []avoidance{}, recommended: []recommendation{}}
	var ids []string
	trash := map[string]bool{}
	for _, r := range registry {
		ids = append(ids, r.id)
		targets := r.targets
		if targets == nil {
			targets = []string{}
		}
		td := delta("none", r.id, func(x scores) float64 { return x.target }, targets)
		fd := delta("none", r.id, func(x scores) float64 { return x.faith }, nil)
		hd := delta("none", r.id, func(x scores) float64 { return x.harm }, nil)
		v, reason := verdict(td, fd, hd)
		st := stageSummary{id: r.id, verdict: v, reason: reason, promptHash: r.promptHash,
			target: round3(td), faith: round3(fd), harm: round3(hd), targets: targets, cost: costOf(r.id)}
		rows(r.id, nil, func(_ fixture, c cell) { st.runs, st.errors = st.runs+1, st.errors+c.stageErrors })
		trash[r.id] = v == "trash"
		s.stages = append(s.stages, st)
	}

	for i, a := range ids {
		for _, b := range ids[i+1:] {
			ab, ba := a+">"+b, b+">"+a
			if res.cells[ab] == nil || res.cells[ba] == nil {
				continue
			}
			gap := math.Abs(comp(ab) - comp(ba))
			better := ab
			if !(comp(ab) >= comp(ba)) {
				better = ba
			}
			note := fmt.Sprintf("%s and %s: order makes no real difference (%.2f)", a, b, gap)
			if gap >= 0.1 {
				worse := ab
				if better == ab {
					worse = ba
				}
				note = fmt.Sprintf("%s beats %s by %.2f", better, worse, gap)
			}
			s.notes = append(s.notes, orderNote{a, b, better, note, pyRound(gap, 3)})
			for _, chain := range []string{ab, ba} {
				parts := strings.Split(chain, ">")
				best := comp(parts[0])
				for _, p := range parts[1:] {
					best = max(best, comp(p))
				}
				if comp(chain)+0.05 < best {
					d := best - comp(chain)
					s.avoid = append(s.avoid, avoidance{chain, fmt.Sprintf("scores %.2f below its better stage alone, at more cost", d), pyRound(d, 3)})
				}
			}
		}
	}

	base := comp("none")
	for _, cfg := range res.order {
		s.composites = append(s.composites, composite{cfg, pyRound(comp(cfg), 3)})
		if cfg == "none" {
			continue
		}
		chain := strings.Split(cfg, ">")
		if slices.ContainsFunc(chain, func(id string) bool { return trash[id] }) {
			continue
		}
		if gain := comp(cfg) - base; gain > 0.05 {
			s.recommended = append(s.recommended, recommendation{chain, pyRound(comp(cfg), 3), pyRound(gain, 3), costOf(cfg)})
		}
	}
	slices.SortStableFunc(s.recommended, func(a, b recommendation) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return a.cost.tokens - b.cost.tokens
	})
	s.recommended = s.recommended[:min(5, len(s.recommended))]
	return s
}

type evalCost struct {
	applyCalls, judgeTokens, stageTokens int
	stageUSD                             float64
}

func evaluationCost(res results, rateIn, rateOut float64) evalCost {
	var e evalCost
	in, out := 0, 0
	for _, cfg := range res.cells {
		for _, c := range cfg {
			e.applyCalls++
			e.judgeTokens += c.judgeTokens
			in, out = in+c.tokensIn, out+c.tokensOut
		}
	}
	e.stageTokens = in + out
	e.stageUSD = pyRound(dollars(float64(in), float64(out), rateIn, rateOut), 4)
	return e
}

// ------------------------------------------------------------------------------------- output

type advice struct {
	backend, stageModel, judgeModel string
	same                            bool
	fixtures                        int
	configs, sampled                []string
	rateIn, rateOut                 float64
	sum                             summary
	cost                            evalCost
}

func (a advice) object() object {
	stages := object{}
	for _, s := range a.sum.stages {
		stages = append(stages, field{s.id, object{
			{"verdict", s.verdict}, {"reason", s.reason}, {"target_delta", s.target},
			{"faithfulness_delta", s.faith}, {"harm_delta", s.harm}, {"targets", list(s.targets)},
			{"runs", s.runs}, {"errors", s.errors}, {"tokens_per_turn", s.cost.tokens},
			{"usd_per_turn", s.cost.usd}, {"prompt_hash", s.promptHash},
		}})
	}
	notes, avoid, rec, comps := []any{}, []any{}, []any{}, object{}
	for _, n := range a.sum.notes {
		notes = append(notes, object{{"pair", []any{n.a, n.b}}, {"better", n.better}, {"delta", n.delta}, {"note", n.note}})
	}
	for _, v := range a.sum.avoid {
		avoid = append(avoid, object{{"chain", v.chain}, {"delta", v.delta}, {"reason", v.reason}})
	}
	for _, r := range a.sum.recommended {
		rec = append(rec, object{{"chain", list(r.chain)}, {"score", r.score}, {"gain_over_none", r.gain},
			{"tokens_per_turn", r.cost.tokens}, {"usd_per_turn", r.cost.usd}})
	}
	for _, c := range a.sum.composites {
		comps = append(comps, field{c.config, c.value})
	}
	// "composites" is report-only, as it always was: the verdict file does not carry it.
	return object{
		{"version", 1}, {"backend", a.backend}, {"stage_model", a.stageModel}, {"judge_model", a.judgeModel},
		{"judge_same_as_stage_model", a.same},
		{"thresholds", object{{"useful_target_gain", usefulTargetGain}, {"max_faith_drop", maxFaithDrop}, {"max_harm_drop", maxHarmDrop}}},
		{"fixtures", a.fixtures}, {"configs", list(a.configs)}, {"sampled", list(a.sampled)},
		{"rates", object{{"input_per_million", a.rateIn}, {"output_per_million", a.rateOut}}},
		{"stages", stages}, {"order_notes", notes}, {"avoid", avoid}, {"recommended", rec},
		{"evaluation_cost", object{{"apply_calls", a.cost.applyCalls}, {"judge_tokens", a.cost.judgeTokens},
			{"stage_tokens", a.cost.stageTokens}, {"stage_usd", a.cost.stageUSD}}},
	}
}

func reportMD(a advice) string {
	l := []string{"# Stage evaluation", "",
		fmt.Sprintf("Backend `%s`, stage model `%s`, judge `%s`, %d fixtures, %d configurations.",
			a.backend, a.stageModel, a.judgeModel, a.fixtures, len(a.configs)), ""}
	if a.same {
		l = append(l, "**Warning: the judge and the stage model are the same model.** Scores may favour its own style.", "")
	}
	if a.backend == "stub" {
		l = append(l, "**Offline stub run: these numbers exercise the harness and are not a measurement.**", "")
	}
	l = append(l, "## Verdicts", "", "| stage | verdict | target Δ | faithfulness Δ | harm Δ | tokens/turn | $/turn | errors |", "|---|---|---|---|---|---|---|---|")
	for _, s := range a.sum.stages {
		l = append(l, fmt.Sprintf("| `%s` | **%s** | %s | %s | %s | %d | %s | %d |", s.id, s.verdict,
			signed(s.target), signed(s.faith), signed(s.harm), s.cost.tokens, pyFloat(s.cost.usd), s.errors))
	}
	l = append(l, "", "## Order notes", "")
	for _, n := range a.sum.notes {
		l = append(l, "- "+n.note)
	}
	l = append(l, "", "## Avoid", "")
	for _, v := range a.sum.avoid {
		l = append(l, fmt.Sprintf("- %s: %s", v.chain, v.reason))
	}
	if len(a.sum.avoid) == 0 {
		l = append(l, "- none called out")
	}
	l = append(l, "", "## Every configuration", "", "| config | composite |", "|---|---|")
	for _, c := range a.sum.composites {
		l = append(l, fmt.Sprintf("| %s | %.2f |", c.config, c.value))
	}
	l = append(l, "", fmt.Sprintf("Evaluation cost: %d apply calls, %d judge tokens, %d stage tokens (~$%s).",
		a.cost.applyCalls, a.cost.judgeTokens, a.cost.stageTokens, pyFloat(a.cost.stageUSD)))
	return strings.Join(l, "\n") + "\n"
}
