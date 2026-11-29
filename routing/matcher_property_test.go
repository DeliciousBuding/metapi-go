package routing

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"testing/quick"
)

// Translate the route grammar to RE2 as an independent oracle for star
// backtracking, rune widths and anchoring. Exact route names use byte equality.
func checkModelPattern(t *testing.T, model, pattern string) {
	t.Helper()
	m, p := strings.TrimSpace(model), strings.TrimSpace(pattern)
	regex := len(p) >= 3 && strings.EqualFold(p[:3], "re:")
	glob := strings.ContainsAny(p, "*?")
	exact := p != "" && !regex && !glob
	if IsExactRouteModelPattern(pattern) != exact {
		t.Fatalf("incorrect pattern class for %q", pattern)
	}
	want := false
	if p != "" && m != "" {
		switch {
		case regex:
			body := strings.TrimSpace(p[3:])
			re, err := regexp.Compile(body)
			want = body != "" && err == nil && re.MatchString(m)
		case glob:
			var b strings.Builder
			b.WriteString(`(?s)\A`)
			for _, r := range p {
				switch r {
				case '*':
					b.WriteString(".*")
				case '?':
					b.WriteString(".")
				default:
					b.WriteString(regexp.QuoteMeta(string(r)))
				}
			}
			b.WriteString(`\z`)
			want = regexp.MustCompile(b.String()).MatchString(m)
		default:
			want = p == m
		}
	}
	if got := MatchesModelPattern(model, pattern); got != want {
		t.Fatalf("model=%q pattern=%q match=%v want=%v", model, pattern, got, want)
	}
}

func TestPropertyModelPattern(t *testing.T) {
	alphabet := []rune("a界*? \n")
	word := func(data []byte) string {
		var b strings.Builder
		for _, v := range data {
			b.WriteRune(alphabet[int(v)%len(alphabet)])
		}
		return b.String()
	}
	err := quick.Check(func(left, right []byte) bool { checkModelPattern(t, word(left), word(right)); return true }, &quick.Config{Rand: rand.New(rand.NewSource(2))})
	if err != nil {
		t.Fatal(err)
	}
}

func FuzzModelPattern(f *testing.F) {
	for _, p := range [][2]string{{"*x", "*"}, {"re:[", "re:["}, {" 界x ", " RE:^界 "}, {"界界", "?**?"}, {"\xff", "\xfe"}, {"", "*"}} {
		f.Add(p[0], p[1])
	}
	f.Fuzz(func(t *testing.T, m, p string) {
		if len(p) > 128 || len(m) > 256 {
			t.Skip()
		}
		checkModelPattern(t, m, p)
	})
}
