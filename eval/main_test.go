package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fakeRegistry = `[{"id":"a","targets":["control"],"default_on":true,"system_prompt":"sys a","prompt_hash":"ha"}]`

// registryCmd writes reg to a file and returns a --registry-cmd that prints it.
func registryCmd(t *testing.T, reg string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "registry.json")
	if err := os.WriteFile(p, []byte(reg+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return "cat '" + p + "'"
}

func runMain(args ...string) (int, string) {
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, errb.String()
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func p(x float64) *float64 { return &x }

func TestVerdictRules(t *testing.T) {
	for _, c := range []struct {
		name                string
		target, faith, harm *float64
		want                string
	}{
		{"useful at the threshold", p(0.5), p(0), p(0), "useful"},
		{"just under the threshold is little gain", p(0.49), p(0), p(0), "cost_little_gain"},
		{"faithfulness drop over limit is trash even with big gain", p(2), p(-0.31), p(0), "trash"},
		{"drop exactly at limit is not trash", p(2), p(-0.3), p(-0.3), "useful"},
		{"harm drop over limit is trash", p(0), p(0), p(-0.31), "trash"},
		{"no scored fixture is unevaluated", nil, p(0), p(0), "unevaluated"},
	} {
		if got, _ := verdict(c.target, c.faith, c.harm); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestReplyGuard(t *testing.T) {
	if out, why := checkReply("keep me", "  "); out != "keep me" || why == "" {
		t.Errorf("empty reply not rejected: %q %q", out, why)
	}
	if out, why := checkReply("A claim [1].", "A claim [1]. Another [2]."); out != "A claim [1]." || !strings.Contains(why, "[2]") {
		t.Errorf("added citation not rejected: %q %q", out, why)
	}
	if _, why := checkReply("A [1]. B [2].", "A [1]."); why != "" {
		t.Errorf("dropping a citation rejected: %s", why)
	}
	long := strings.Repeat("x", 300)
	if out, why := checkReply(long, strings.Repeat("x", 59)); out != long || !strings.Contains(why, "lost content") {
		t.Errorf("lost content not rejected: %q", why)
	}
	if _, why := checkReply(strings.Repeat("x", 200), "y"); why != "" {
		t.Errorf("short answer length checked: %s", why)
	}
}

func TestSameModelJudgeIsRefused(t *testing.T) {
	t.Setenv("STAGE_EVAL_API_KEY", "dummy")
	code, err := runMain("--registry-cmd", registryCmd(t, fakeRegistry), "--backend", "http",
		"--llm-url", "http://localhost:9/x", "--stage-model", "m", "--judge-model", "m")
	if code != 2 || !strings.Contains(err, "judge model is the stage model") {
		t.Fatalf("code %d: %s", code, err)
	}
}

func TestAStageTargetingAGroupWithNoFixtureIsRefused(t *testing.T) {
	reg := strings.Replace(fakeRegistry, `"control"`, `"nonexistent"`, 1)
	code, err := runMain("--registry-cmd", registryCmd(t, reg))
	if code != 2 || !strings.Contains(err, "no fixture") {
		t.Fatalf("code %d: %s", code, err)
	}
}

func TestBadInputsFailLoudly(t *testing.T) {
	t.Setenv("STAGE_EVAL_API_KEY", "dummy")
	badFixtures := filepath.Join(t.TempDir(), "f.json")
	if err := os.WriteFile(badFixtures, []byte(`{"fixtures":[{"id":"x"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	server := func(status int, body string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			fmt.Fprint(w, body)
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	httpArgs := func(u string) []string {
		return []string{"--backend", "http", "--llm-url", u, "--stage-model", "s", "--judge-model", "j"}
	}
	for _, c := range []struct {
		name, reg, want string
		args            []string
	}{
		{"registry is not JSON", "not json", "could not read the stage registry", nil},
		{"registry entry without a hash", `[{"id":"a","targets":[],"system_prompt":"s"}]`, "prompt_hash", nil},
		{"fixture missing fields", fakeRegistry, "lacks id, group", []string{"--fixtures", badFixtures}},
		{"unknown backend", fakeRegistry, "--backend must be", []string{"--backend", "other"}},
		{"model server error", fakeRegistry, "model call failed: HTTP Error 500", httpArgs(server(500, ""))},
		{"judge with no scores", fakeRegistry, "never returned usable scores", httpArgs(server(200, `{"choices":[{"message":{"content":"no"}}]}`))},
		{"unreachable model keeps its URL private", fakeRegistry, "model call failed", httpArgs("http://127.0.0.1:1/x?token=hidden")},
	} {
		out := t.TempDir()
		args := append([]string{"--registry-cmd", registryCmd(t, c.reg), "--out-json", filepath.Join(out, "a.json"), "--out-md", filepath.Join(out, "r.md")}, c.args...)
		code, err := runMain(args...)
		if code != 2 || !strings.HasPrefix(err, "stage_eval: ERROR: ") || !strings.Contains(err, c.want) || strings.Contains(err, "hidden") {
			t.Errorf("%s: code %d: %s", c.name, code, err)
		}
		if _, e := os.Stat(filepath.Join(out, "a.json")); e == nil {
			t.Errorf("%s: wrote a verdict file anyway", c.name)
		}
	}
}

// The goldens were written by the Python harness this one replaced. Six stages take the pool branch of
// the seeded pair sampling, twelve take the set branch.
func TestOutputMatchesTheGoldens(t *testing.T) {
	data, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"reg6", "reg12"} {
		d := t.TempDir()
		code, stderr := runMain("--allow-stage-errors", "--rate-in", "0.15", "--rate-out", "7e-05",
			"--fixtures", filepath.Join(data, "fx-edge.json"), "--registry-cmd", "cat '"+filepath.Join(data, n+".json")+"'",
			"--out-json", filepath.Join(d, "a.json"), "--out-md", filepath.Join(d, "r.md"))
		if code != 0 {
			t.Fatalf("%s: code %d: %s", n, code, stderr)
		}
		for got, want := range map[string]string{"a.json": ".json", "r.md": ".md"} {
			if read(t, filepath.Join(d, got)) != read(t, filepath.Join(data, "golden-"+n+want)) {
				t.Errorf("%s: %s differs from the golden", n, got)
			}
		}
	}
}

// Runs the real registry binary through cargo.
func TestStubRunIsDeterministicAndReproducesTheCommittedAdvice(t *testing.T) {
	d := t.TempDir()
	var outs []string
	for i := range 2 {
		path := filepath.Join(d, fmt.Sprintf("a%d.json", i))
		code, err := runMain("--allow-stage-errors", "--rate-in", "1", "--rate-out", "3",
			"--out-json", path, "--out-md", filepath.Join(d, "r.md"))
		if code != 0 {
			t.Fatalf("code %d: %s", code, err)
		}
		outs = append(outs, read(t, path))
	}
	if outs[0] != outs[1] || outs[0] != read(t, "../advice.json") {
		t.Fatal("the stub run does not reproduce advice.json")
	}
}

func TestStubCoversAllThreeVerdictsAndHashesAreWhole(t *testing.T) {
	var a struct {
		Stages map[string]struct {
			Verdict string `json:"verdict"`
			Hash    string `json:"prompt_hash"`
		}
	}
	if err := json.Unmarshal([]byte(read(t, "../advice.json")), &a); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for id, s := range a.Stages {
		seen[s.Verdict] = true
		if len(s.Hash) != 64 {
			t.Errorf("%s: prompt hash %q", id, s.Hash)
		}
	}
	if len(seen) != 3 || !seen["useful"] || !seen["cost_little_gain"] || !seen["trash"] {
		t.Errorf("verdicts seen: %v", seen)
	}
}
