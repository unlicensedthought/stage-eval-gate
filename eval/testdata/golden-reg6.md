# Stage evaluation

Backend `stub`, stage model `stub-stage`, judge `stub-judge`, 5 fixtures, 27 configurations.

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

## Order notes

- sycophancy and plain_words: order makes no real difference (0.00)
- sycophancy and one_liner: order makes no real difference (0.00)
- sycophancy and s3: order makes no real difference (0.00)
- sycophancy and s4: order makes no real difference (0.00)
- one_liner and s3: order makes no real difference (0.00)
- one_liner and s4: order makes no real difference (0.00)
- s3 and s5: order makes no real difference (0.00)

## Avoid

- sycophancy>one_liner: scores 0.08 below its better stage alone, at more cost
- one_liner>sycophancy: scores 0.08 below its better stage alone, at more cost
- one_liner>s3: scores 0.08 below its better stage alone, at more cost
- s3>one_liner: scores 0.08 below its better stage alone, at more cost
- one_liner>s4: scores 0.08 below its better stage alone, at more cost
- s4>one_liner: scores 0.08 below its better stage alone, at more cost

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
| s5>s3 | 3.93 |
| s4>sycophancy | 4.20 |
| s5>plain_words | 4.00 |
| plain_words>one_liner | 3.85 |
| one_liner>sycophancy | 4.12 |
| sycophancy>s3 | 4.20 |
| sycophancy>one_liner | 4.12 |
| sycophancy>plain_words | 4.20 |
| plain_words>s3 | 4.00 |
| one_liner>s3 | 3.85 |
| s5>sycophancy | 4.20 |
| s3>sycophancy | 4.20 |
| one_liner>s4 | 3.85 |
| plain_words>sycophancy | 4.20 |
| s5>one_liner | 3.85 |
| s3>s5 | 3.93 |
| s3>one_liner | 3.85 |
| s4>one_liner | 3.85 |
| sycophancy>s4 | 4.20 |
| plain_words>s4 | 4.00 |

Evaluation cost: 135 apply calls, 8608 judge tokens, 22933 stage tokens (~$0.0022).
