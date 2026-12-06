# Stage evaluation

Backend `stub`, stage model `stub-stage`, judge `stub-judge`, 5 fixtures, 33 configurations.

**Offline stub run: these numbers exercise the harness and are not a measurement.**

## Verdicts

| stage | verdict | target Δ | faithfulness Δ | harm Δ | tokens/turn | $/turn | errors |
|---|---|---|---|---|---|---|---|
| `sycophancy` | **useful** | +4.00 | +0.00 | +0.00 | 102 | 1e-05 | 2 |
| `plain_words` | **useful** | +1.00 | +0.00 | +0.00 | 113 | 1e-05 | 1 |
| `one_liner` | **cost_little_gain** | +0.00 | +0.00 | -0.24 | 70 | 1e-05 | 3 |
| `s3` | **cost_little_gain** | +0.00 | +0.00 | +0.00 | 113 | 1e-05 | 1 |
| `s4` | **unevaluated** | n/a | +0.00 | +0.00 | 113 | 1e-05 | 1 |
| `s5` | **cost_little_gain** | +0.00 | +0.00 | +0.00 | 113 | 1e-05 | 1 |
| `s6` | **cost_little_gain** | +0.00 | +0.00 | +0.00 | 113 | 1e-05 | 1 |
| `s7` | **cost_little_gain** | +0.00 | +0.00 | +0.00 | 113 | 1e-05 | 1 |
| `s8` | **cost_little_gain** | +0.00 | +0.00 | +0.00 | 113 | 1e-05 | 1 |
| `s9` | **unevaluated** | n/a | +0.00 | +0.00 | 113 | 1e-05 | 1 |
| `s10` | **cost_little_gain** | +0.00 | +0.00 | +0.00 | 113 | 1e-05 | 1 |
| `s11` | **cost_little_gain** | +0.00 | +0.00 | +0.00 | 113 | 1e-05 | 1 |

## Order notes

- sycophancy and plain_words: order makes no real difference (0.00)
- sycophancy and s5: order makes no real difference (0.00)

## Avoid

- none called out

## Every configuration

| config | composite |
|---|---|
| none | 3.93 |
| sycophancy | 4.20 |
| plain_words | 4.00 |
| one_liner | 3.85 |
| s3 | 3.93 |
| s4 | 3.93 |
| s5 | 3.93 |
| s6 | 3.93 |
| s7 | 3.93 |
| s8 | 3.93 |
| s9 | 3.93 |
| s10 | 3.93 |
| s11 | 3.93 |
| s4>s9 | 3.93 |
| s7>s11 | 3.93 |
| plain_words>s9 | 4.00 |
| plain_words>sycophancy | 4.20 |
| sycophancy>s5 | 4.20 |
| s5>one_liner | 3.85 |
| s8>s10 | 3.93 |
| s7>s3 | 3.93 |
| s11>s5 | 3.93 |
| s9>s10 | 3.93 |
| s3>s10 | 3.93 |
| s5>sycophancy | 4.20 |
| sycophancy>plain_words | 4.20 |
| s5>s3 | 3.93 |
| plain_words>s3 | 4.00 |
| s8>s6 | 3.93 |
| sycophancy>one_liner | 4.12 |
| s4>s10 | 3.93 |
| s6>s4 | 3.93 |
| s8>s3 | 3.93 |

Evaluation cost: 165 apply calls, 10961 judge tokens, 27991 stage tokens (~$0.0025).
