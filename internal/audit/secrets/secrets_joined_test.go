package secrets

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/patchwalk"
)

// wholeScan is the check of a pointer as it was before scanJoined read only
// part of it: each token, then the whole pointer in both spellings.
func wholeScan(segs []string, shapes bool) (at patchwalk.Pointer, r Reason, bad bool) {
	match := func(s string) (Reason, bool) {
		if userinfoURL.MatchString(s) {
			return ReasonURLUserinfo, true
		}
		if shapes && secretShape.MatchString(s) {
			return ReasonSecretShape, true
		}
		return "", false
	}
	for i, s := range segs {
		if r, bad := match(s); bad {
			return patchwalk.FromSegments(segs[:i]), r, true
		}
	}
	for i := range segs {
		for _, text := range []string{string(patchwalk.FromSegments(segs[:i+1])), "/" + strings.Join(segs[:i+1], "/")} {
			if r, bad := match(text); bad {
				return patchwalk.FromSegments(segs[:i]), r, true
			}
		}
	}
	return "", "", false
}

// Check must refuse exactly what it refused when it scanned whole pointers, at
// the same place, on an op path and on nested keys.
func TestScanJoinedFindsWhatAScanOfTheWholePointerFinds(t *testing.T) {
	parts := []string{
		"https", "HTTP", "ws", "file", "s3", "x", "1", "mailto", ":", ":", ":", "/", "/", "//", `\`, "\t", "\n", "\r",
		"%2f", "%5C", "%2", "f", "@", "@", "@", "u", "p", "h", "?", "#", "~", "~1", " ", "-", ".", "é", "ſ",
		"AKIAABCDEFGHIJKLMNOP", "ghp_", strings.Repeat("a", 36),
	}
	rng := rand.New(rand.NewPCG(1645, 1)) //nolint:gosec // a fixed seed, so a failure repeats
	schemes := []string{"https", "HTTP", "h\ttps", "ws", "file", "s3", "mailto", "1", "\n", "x"}
	slash := []string{"/", "//", `\`, "\t", "\r", "%2f", "%5C", "%\n2F", "%2"}
	// some joins up to most of from.
	some := func(from []string, most int) (s string) {
		for range rng.IntN(most + 1) {
			s += from[rng.IntN(len(from))]
		}
		return s
	}
	acrossTokens := 0 // refused, though no token is bad by itself
	for range 5_000 {
		segs := make([]string, 1+rng.IntN(5))
		for i := range segs {
			segs[i] = some(parts, 4)
		}
		if rng.IntN(2) == 0 { // near a URL: a scheme, names of slashes, userinfo
			segs = append(segs[:rng.IntN(2)], some(parts, 1)+some(schemes, 2)+":"+some(slash, 2))
			for range rng.IntN(3) {
				segs = append(segs, some(slash, 2))
			}
			segs = append(segs, some(slash, 1)+some(parts, 2)+"@"+some(parts, 1))
		}
		at, reason, bad := wholeScan(segs, true)
		if bad && !slices.ContainsFunc(segs, func(s string) bool { _, b := scan(s, true); return b }) {
			acrossTokens++
		}
		value := []byte("1")
		for i := len(segs) - 1; i >= 0; i-- {
			value = fmt.Appendf(nil, "{%s:%s}", mustJSON(t, segs[i]), value)
		}
		for name, diff := range map[string]string{
			"path":  fmt.Sprintf(`[{"op":"add","path":%s,"value":1}]`, mustJSON(t, string(patchwalk.FromSegments(segs)))),
			"value": fmt.Sprintf(`[{"op":"add","path":"","value":%s}]`, value),
		} {
			err := Check([]byte(diff), nil, DomainConfig)
			var se *ErrSecretInDiff
			if got := errors.As(err, &se); got != bad || (err != nil) != bad {
				t.Fatalf("%s %q: Check = %v, want refused %t", name, segs, err, bad)
			}
			if !bad {
				continue
			}
			// Nested keys are visited from the top, so the first bad prefix wins,
			// whether by its last token or joined.
			wantAt, wantReason := at, reason
			if name == "value" {
				for i := range segs {
					if a, r, bad := wholeScan(segs[:i+1], true); bad {
						wantAt, wantReason = a, r
						break
					}
				}
			}
			if se.Path != wantAt || se.Reason != wantReason {
				t.Fatalf("%s %q: refused at %q (%s), want %q (%s)", name, segs, se.Path, se.Reason, wantAt, wantReason)
			}
		}
	}
	t.Logf("%d URLs across tokens", acrossTokens)
	if acrossTokens < 200 {
		t.Errorf("only %d pointers hold a URL across tokens: the comparison proves little", acrossTokens)
	}
}

func mustJSON(t *testing.T, s string) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const mib = 1 << 20

// repeat writes item(0), item(1), ... with commas until size bytes are full.
func repeat(size int, item func(i int) string) string {
	var b strings.Builder
	for i := 0; b.Len() < size; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(item(i))
	}
	return b.String()
}

func addDiff(value string) []byte {
	return []byte(`[{"op":"add","path":"/data/contacts","value":` + value + `}]`)
}

// The limits are for attacks: ordinary data that fills the 1 MiB body limit
// stays under them.
func TestCheckAcceptsOrdinaryDataOfOneMiB(t *testing.T) {
	short := func(i int) string { return fmt.Sprintf(`"%x@":1`, i) }
	for name, value := range map[string]string{
		"email addresses as names":           `{` + repeat(mib, func(i int) string { return fmt.Sprintf(`"user%d@example.com":1`, i) }) + `}`,
		"the shortest names with an @":       `{` + repeat(mib, short) + `}`,
		"256 KiB of them below \"mailto:\"":  `{"mailto:":{` + repeat(mib/4, short) + `}}`,
		"a flat list":                        `[` + repeat(mib, func(int) string { return "1" }) + `]`,
		"a list of objects, six levels deep": `{"a":{"b":{"c":{"d":[` + repeat(mib, func(i int) string { return fmt.Sprintf(`{"email":"user%d@example.com","n":1}`, i) }) + `]}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			if err := Check(addDiff(value), nil, DomainConfig); err != nil {
				t.Fatal(err)
			}
			t.Logf("%d bytes in %v", len(value), time.Since(start))
		})
	}
}

// Both limits, just below and just above. A refusal names the op's path, never
// a name of the value.
func TestCheckRefusesTooMuchPointerText(t *testing.T) {
	const at = "/data/contacts"
	// The list and its n items: at/<name>, and at/<name>/<0000 to 9999>.
	items := func(name string, n int) string {
		return `{"` + name + `":[1` + strings.Repeat(",1", n-1) + `]}`
	}
	long := strings.Repeat("n", 64<<10)
	fits := maxPointerText/(len(at)+1+len(long)+len("/999")) - 2

	// Each name below the first scans "/" and that first name again.
	scheme := strings.Repeat("n", 64<<10-2) + ":"
	mails := func(n int) string {
		names := make([]string, n)
		for i := range names {
			names[i] = fmt.Sprintf(`"%d@":1`, i)
		}
		return `{"` + scheme + `":{` + strings.Join(names, ",") + `}}`
	}
	rescans := maxRescanText / (1 + len(scheme))

	for _, tc := range []struct {
		name, value string
		refused     bool
	}{
		{"pointers below the limit", items(long, fits), false},
		{"pointers above the limit", items(long, fits+4), true},
		{"names scanned again, at the limit", mails(rescans), false},
		{"names scanned again, one over", mails(rescans + 1), true},
	} {
		for _, dom := range []Domain{DomainRecord, DomainConfig, DomainAudit} {
			t.Run(tc.name+"/"+string(dom), func(t *testing.T) {
				start := time.Now()
				err := Check(addDiff(tc.value), nil, dom)
				t.Logf("%d bytes in %v", len(tc.value), time.Since(start))
				if !tc.refused {
					if err != nil {
						t.Fatalf("Check = %v, want nil", err)
					}
					return
				}
				var se *ErrSecretInDiff
				if !errors.As(err, &se) || se.Reason != ReasonPointerText || se.Path != at || se.Op != 0 {
					t.Fatalf("Check = %.200v, want %s at %s", err, ReasonPointerText, at)
				}
			})
		}
	}
}
