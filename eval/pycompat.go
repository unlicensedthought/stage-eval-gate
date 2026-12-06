// The harness was first written in Python, and advice.json is compared byte for byte, so its number
// formatting, summation, rounding, JSON layout, whitespace rules and seeded sampling are kept here.
package main

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

func pyStrip(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) })
}

// mean is nil for no values. The sum is Neumaier-compensated, like Python's sum() since 3.12.
func mean(xs []float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	total, c := 0.0, 0.0
	for _, x := range xs {
		t := total + x
		if math.Abs(total) >= math.Abs(x) {
			c += (total - t) + x
		} else {
			c += (x - t) + total
		}
		total = t
	}
	if c != 0 && !math.IsInf(c, 0) && !math.IsNaN(c) {
		total += c
	}
	m := total / float64(len(xs))
	return &m
}

// pyRound rounds the exact binary value to n decimals, ties to even.
func pyRound(x float64, n int) float64 {
	v, err := strconv.ParseFloat(strconv.FormatFloat(x, 'f', n, 64), 64)
	if err != nil {
		return x // only an infinity, which FormatFloat and ParseFloat both round-trip
	}
	return v
}

func round3(x *float64) *float64 {
	if x == nil {
		return nil
	}
	v := pyRound(*x, 3)
	return &v
}

// pyFloat is Python's repr of a float.
func pyFloat(x float64) string {
	switch {
	case math.IsInf(x, 1):
		return "Infinity"
	case math.IsInf(x, -1):
		return "-Infinity"
	case math.IsNaN(x):
		return "NaN"
	}
	if a := math.Abs(x); a != 0 && (a < 1e-4 || a >= 1e16) {
		return strconv.FormatFloat(x, 'e', -1, 64)
	}
	s := strconv.FormatFloat(x, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// --------------------------------------------------------------------------------------- JSON

type field struct {
	key   string
	value any
}

// object is a JSON object that keeps its keys in order.
type object []field

func list(s []string) []any {
	out := []any{}
	for _, v := range s {
		out = append(out, v)
	}
	return out
}

// encodeJSON lays v out as json.dump(indent=2, ensure_ascii=False) does, plus a final newline.
func encodeJSON(v any) []byte {
	var b strings.Builder
	writeJSON(&b, v, "")
	b.WriteByte('\n')
	return []byte(b.String())
}

func writeString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if r < 0x20 {
				fmt.Fprintf(b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

func writeJSON(b *strings.Builder, v any, indent string) {
	inner := indent + "  "
	seq := func(open, shut byte, n int, item func(i int)) {
		b.WriteByte(open)
		for i := range n {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString("\n" + inner)
			item(i)
		}
		if n > 0 {
			b.WriteString("\n" + indent)
		}
		b.WriteByte(shut)
	}
	switch x := v.(type) {
	case object:
		seq('{', '}', len(x), func(i int) {
			writeString(b, x[i].key)
			b.WriteString(": ")
			writeJSON(b, x[i].value, inner)
		})
	case []any:
		seq('[', ']', len(x), func(i int) { writeJSON(b, x[i], inner) })
	case string:
		writeString(b, x)
	case int:
		b.WriteString(strconv.Itoa(x))
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case float64:
		b.WriteString(pyFloat(x))
	case *float64:
		if x == nil {
			b.WriteString("null")
		} else {
			b.WriteString(pyFloat(*x))
		}
	default:
		panic(fmt.Sprintf("stage_eval: ERROR: no JSON encoding for %T", v))
	}
}

// --------------------------------------------------------------------------------- shlex.split

func shellSplit(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	var quote rune
	started, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			if quote == '"' && r != '"' && r != '\\' {
				cur.WriteByte('\\')
			}
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, started = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, started = r, true
		case r == ' ' || r == '\t' || r == '\r' || r == '\n':
			if started {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, errors.New("no closing quotation")
	}
	if escaped {
		return nil, errors.New("no escaped character")
	}
	if started {
		out = append(out, cur.String())
	}
	return out, nil
}

// ------------------------------------------------------------------- random.Random(seed).sample

type mt19937 struct {
	s [624]uint32
	i int
}

func newMT(seed int64) *mt19937 {
	u := uint64(seed)
	if seed < 0 {
		u = -u
	}
	key := []uint32{uint32(u)}
	if u>>32 != 0 {
		key = append(key, uint32(u>>32))
	}
	m := &mt19937{i: 624}
	m.s[0] = 19650218
	for i := 1; i < 624; i++ {
		m.s[i] = 1812433253*(m.s[i-1]^(m.s[i-1]>>30)) + uint32(i)
	}
	i, j := 1, 0
	step := func() {
		i++
		if i >= 624 {
			m.s[0], i = m.s[623], 1
		}
	}
	for range 624 {
		m.s[i] = (m.s[i] ^ ((m.s[i-1] ^ (m.s[i-1] >> 30)) * 1664525)) + key[j] + uint32(j)
		step()
		j = (j + 1) % len(key)
	}
	for range 623 {
		m.s[i] = (m.s[i] ^ ((m.s[i-1] ^ (m.s[i-1] >> 30)) * 1566083941)) - uint32(i)
		step()
	}
	m.s[0] = 0x80000000
	return m
}

func (m *mt19937) next() uint32 {
	if m.i >= 624 {
		for k := range 624 {
			y := (m.s[k] & 0x80000000) | (m.s[(k+1)%624] & 0x7fffffff)
			m.s[k] = m.s[(k+397)%624] ^ (y >> 1) ^ ((y & 1) * 0x9908b0df)
		}
		m.i = 0
	}
	y := m.s[m.i]
	m.i++
	y ^= y >> 11
	y ^= (y << 7) & 0x9d2c5680
	y ^= (y << 15) & 0xefc60000
	return y ^ (y >> 18)
}

// below draws from [0, n) for 0 < n < 2^32.
func (m *mt19937) below(n int) int {
	k := bits.Len(uint(n))
	for {
		if r := int(m.next() >> (32 - k)); r < n {
			return r
		}
	}
}

// pySample is random.Random(seed).sample(population, k).
func pySample[T any](seed int64, population []T, k int) []T {
	m, n := newMT(seed), len(population)
	setSize := 21
	if k > 5 {
		setSize += 1 << (2 * int(math.Ceil(math.Log(float64(k*3))/math.Log(4))))
	}
	out := make([]T, k)
	if n <= setSize {
		pool := slices.Clone(population)
		for i := range k {
			j := m.below(n - i)
			out[i], pool[j] = pool[j], pool[n-i-1]
		}
		return out
	}
	taken := map[int]bool{}
	for i := range k {
		j := m.below(n)
		for taken[j] {
			j = m.below(n)
		}
		taken[j] = true
		out[i] = population[j]
	}
	return out
}
