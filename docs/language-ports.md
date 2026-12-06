# Language ports

Triage of this repo's Node and Python tooling, 2026-12-04.
Sources: `lang-candidates` (2 files, both in `eval/`), `git ls-files`, shebangs, and a `git grep` for
`python`, `.py`, `node`, `npx` and `tsx`. There is no `package.json`.

| path | verdict | target | evidence | state |
|---|---|---|---|---|
| `eval/stage_eval.py` | port | Go, `eval/` (`go run ./eval`) | CLI harness and gate input, standard library only; called by `scripts/verify.sh` and the README | ported, deleted |
| `eval/test_stage_eval.py` | port | Go, `eval/main_test.go` | its tests; called by `scripts/verify.sh` and the README | ported, deleted |
| inline `python3` heredoc in `scripts/verify.sh` (drops one stage from `advice.json`) | port | jq | JSON glue | ported |
| inline `python3 -c` in the old tests (fake registry) | port | `cat` of a temporary file | JSON glue | ported |

Nothing was dead and nothing is kept in Node or Python. The repo has no `AGENTS.md`, `CLAUDE.md` or
`.claude/`, so there was no instruction text to change.

## Parity

Before the Python files were deleted, both harnesses ran the same 22 cases and their verdict file,
report, stdout, stderr and exit code were identical (`diff -r`): the committed stub run, dry run, each
refusal, registries of 1, 2, 3, 4, 6 and 12 stages (both branches of the seeded pair sampling), a
non-default seed, fixtures with non-ASCII text, and the `http` backend against a local fake model
(success, HTTP 500, unusable judge). The 536 request bodies the fake received were equal after
`jq -cS`. `eval/testdata/golden-reg{6,12}.*` are Python output and stay as regression goldens.

## Where the Go harness differs, on bad input only

- A missing fixture or registry field, a duplicate id, an unknown group or a non-finite rate is a
  one-line `stage_eval: ERROR:` and exit 2. Python raised a traceback, or accepted it.
- A failing registry command's stderr is included in the error.
- It must be run from inside the project, which `go run ./eval` already requires.
- The stub's case-insensitive patterns do not treat `İ` or `ı` as `i`.
