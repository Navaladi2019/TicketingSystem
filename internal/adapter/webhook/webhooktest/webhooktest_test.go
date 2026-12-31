package webhooktest

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook/webhooktest/testdata/clockadapter"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook/webhooktest/testdata/fixture"
)

func ping(body string) []webhook.Event {
	return []webhook.Event{{Type: "ping", Payload: json.RawMessage(body)}}
}

func goodSamples() []Sample {
	return []Sample{{Name: "one", Header: http.Header{"X-A": {"1"}}, Body: []byte(fixture.Body), Events: ping(fixture.Body)}}
}

func rules(vs []violation) []string {
	var out []string
	for _, v := range vs {
		out = append(out, v.rule)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func TestGoodAdapterConforms(t *testing.T) {
	Conformance(t, fixture.New(), goodSamples())
	a := fixture.New()
	a.WindowSize = webhook.MaxWindow
	a.Schemas = map[string]json.RawMessage{webhook.AnyType: a.Schemas["ping"]}
	Conformance(t, &a, goodSamples())
}

// Each rule has a broken adapter that breaks that rule and no other.
func TestBrokenAdapters(t *testing.T) {
	type events = []webhook.Event
	for _, tc := range []struct {
		name  string
		rule  string
		spoil func(*fixture.Adapter)
	}{
		{"invalid descriptor", ruleValid, func(a *fixture.Adapter) { a.Desc.Version = 0 }},
		{"a2a-bearer, not doorbell-only", ruleValid, func(a *fixture.Adapter) { a.SchemeList = []webhook.Scheme{webhook.SchemeA2ABearer} }},
		{"unknown scheme", ruleSchemes, func(a *fixture.Adapter) { a.SchemeList = append(a.SchemeList, "basic") }},
		{"no scheme", ruleSchemes, func(a *fixture.Adapter) { a.SchemeList = nil }},
		{"window over 900 s", ruleWindow, func(a *fixture.Adapter) { a.WindowSize = webhook.MaxWindow + 1 }},
		{"negative window", ruleWindow, func(a *fixture.Adapter) { a.WindowSize = -1 }},
		{"wrong type", ruleEvents, func(a *fixture.Adapter) {
			a.Schemas["pong"] = a.Schemas["ping"]
			a.ParseFunc = func(h http.Header, b []byte) (events, error) {
				ev, err := fixture.Parse(h, b)
				if err == nil {
					ev[0].Type = "pong"
				}
				return ev, err
			}
		}},
		{"wrong payload", ruleEvents, func(a *fixture.Adapter) {
			a.ParseFunc = func(h http.Header, b []byte) (events, error) {
				ev, err := fixture.Parse(h, b)
				if err == nil {
					ev[0].Payload = json.RawMessage(`{"n":2}`)
				}
				return ev, err
			}
		}},
		{"sample refused", ruleEvents, func(a *fixture.Adapter) {
			a.ParseFunc = func(http.Header, []byte) (events, error) { return nil, errors.New("no") }
		}},
		{"second call differs", ruleDeterministic, func(a *fixture.Adapter) {
			n := 0
			a.ParseFunc = func(h http.Header, b []byte) (events, error) {
				ev, err := fixture.Parse(h, b)
				if n++; err == nil && n > 1 {
					return append(ev, ev[0]), nil
				}
				return ev, err
			}
		}},
		{"second call fails", ruleDeterministic, func(a *fixture.Adapter) {
			n := 0
			a.ParseFunc = func(h http.Header, b []byte) (events, error) {
				if n++; n > 1 {
					return nil, errors.New("again")
				}
				return fixture.Parse(h, b)
			}
		}},
		{"payload breaks its schema", ruleEventSchema, func(a *fixture.Adapter) {
			a.Schemas["ping"] = json.RawMessage(`{"properties":{"n":{"type":"string"}}}`)
		}},
		{"type without a schema", ruleEventSchema, func(a *fixture.Adapter) {
			a.Schemas = map[string]json.RawMessage{"pong": a.Schemas["ping"]}
		}},
		{"invalid schema", ruleEventSchema, func(a *fixture.Adapter) {
			a.Schemas["pong"] = json.RawMessage(`{"type":"text"}`)
		}},
		{"changes the body", ruleInput, func(a *fixture.Adapter) {
			a.ParseFunc = func(h http.Header, b []byte) (events, error) {
				ev, err := fixture.Parse(h, b)
				if err == nil {
					b[0] = ' '
				}
				return ev, err
			}
		}},
		{"changes a header", ruleInput, func(a *fixture.Adapter) {
			a.ParseFunc = func(h http.Header, b []byte) (events, error) {
				if h != nil {
					h.Set("X-A", "2")
				}
				return fixture.Parse(h, b)
			}
		}},
		{"accepts an empty body", ruleRefuses, func(a *fixture.Adapter) {
			a.ParseFunc = func(h http.Header, b []byte) (events, error) {
				if len(b) == 0 {
					return nil, nil
				}
				return fixture.Parse(h, b)
			}
		}},
		{"accepts a truncated body", ruleRefuses, func(a *fixture.Adapter) {
			a.ParseFunc = func(h http.Header, b []byte) (events, error) {
				if string(b) == fixture.Body[:len(fixture.Body)-1] {
					return nil, nil
				}
				return fixture.Parse(h, b)
			}
		}},
		{"accepts random bytes", ruleRefuses, func(a *fixture.Adapter) {
			a.ParseFunc = func(h http.Header, b []byte) (events, error) {
				if len(b) > 0 && b[0] != '{' {
					return nil, nil
				}
				return fixture.Parse(h, b)
			}
		}},
		{"panics on an empty body", rulePanic, func(a *fixture.Adapter) {
			a.ParseFunc = func(h http.Header, b []byte) (events, error) {
				_ = b[0]
				return fixture.Parse(h, b)
			}
		}},
		{"panics on random bytes", rulePanic, func(a *fixture.Adapter) {
			a.ParseFunc = func(h http.Header, b []byte) (events, error) {
				if len(b) > 0 && b[0] != '{' {
					panic("not an object")
				}
				return fixture.Parse(h, b)
			}
		}},
		{"panics without headers", rulePanic, func(a *fixture.Adapter) {
			a.ParseFunc = func(h http.Header, b []byte) (events, error) {
				_ = h["X-A"][0]
				return fixture.Parse(h, b)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fixture.New()
			tc.spoil(&a)
			vs := check(a, goodSamples())
			if got := rules(vs); !slices.Equal(got, []string{tc.rule}) {
				t.Errorf("violations = %v, want only %s", vs, tc.rule)
			}
		})
	}
}

func TestSampleThatPanicsIsReported(t *testing.T) {
	a := fixture.New()
	a.ParseFunc = func(http.Header, []byte) ([]webhook.Event, error) { panic("always") }
	if got := rules(check(a, goodSamples())); !slices.Equal(got, []string{rulePanic}) {
		t.Errorf("rules = %v", got)
	}
}

func TestNoSamplesFails(t *testing.T) {
	if got := rules(check(fixture.New(), nil)); !slices.Equal(got, []string{ruleSamples}) {
		t.Errorf("rules = %v", got)
	}
}

// check finds the source of the package that declares the adapter's type.
func TestAdapterThatReadsTheClock(t *testing.T) {
	s := []Sample{{Name: "one", Body: []byte(`{}`), Events: ping(`{}`)}}
	vs := check(&clockadapter.Adapter{}, s)
	if len(vs) != 1 || vs[0].rule != ruleSource || !strings.Contains(vs[0].detail, "time.Now") {
		t.Errorf("violations = %v, want one about time.Now", vs)
	}
}

type recorder struct{ lines []string }

func (*recorder) Helper() {}
func (r *recorder) Errorf(format string, args ...any) {
	r.lines = append(r.lines, fmt.Sprintf(format, args...))
}

func TestConformanceReportsViolations(t *testing.T) {
	var r recorder
	conformance(&r, fixture.New(), nil)
	if len(r.lines) != 1 || !strings.HasPrefix(r.lines[0], ruleSamples+": ") {
		t.Errorf("reported %q", r.lines)
	}
}

func TestSource(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"allowed", `import ("encoding/json"; "fmt"; "net/http"; "strings"; "time")
			type a struct{}
			func (a) Parse(h http.Header, b []byte) error {
				var v any
				if _, err := time.Parse(time.RFC3339, strings.TrimSpace(h.Get("x"))); err != nil { return fmt.Errorf("x: %w", err) }
				_ = time.Date(1970, 1, 1, 0, 0, 5, 0, time.UTC)
				return json.Unmarshal(b, &v)
			}
			const d time.Duration = 5 * time.Second`, ""},
		{"network", `import "net"; var _ net.Conn`, `"net"`},
		{"network, below net/http", `import "net/http/httputil"; var _ = httputil.DumpRequest`, `"net/http/httputil"`},
		{"file", `import "os"; var _ = os.Open`, `"os"`},
		{"database", `import "database/sql"; var _ sql.DB`, `"database/sql"`},
		{"database driver", `import "github.com/jackc/pgx/v5"; var _ pgx.Tx`, `"github.com/jackc/pgx/v5"`},
		{"own package outside the port", `import "github.com/Navaladi2019/TicketingSystem/internal/db"; var _ = db.X`, `internal/db"`},
		{"random numbers", `import "math/rand/v2"; var _ = rand.Int`, `"math/rand/v2"`},
		{"unsafe", `import "unsafe"; var _ unsafe.Pointer`, `"unsafe"`},
		{"http client", `import "net/http"; var _ = http.Get`, "http.Get"},
		{"http type other than Header", `import "net/http"; var _ http.Request`, "http.Request"},
		{"http under another name", `import web "net/http"; var _ = web.DefaultClient`, "http.DefaultClient"},
		{"http dot import", `import . "net/http"; var _ = Get`, "dot import"},
		{"clock", `import "time"; var _ = time.Now()`, "time.Now"},
		{"clock, as a value", `import "time"; var f = time.Now`, "time.Now"},
		{"clock, elapsed time", `import "time"; var _ = time.Since(time.Time{})`, "time.Since"},
		{"timer", `import "time"; func f() { time.Sleep(1) }`, "time.Sleep"},
		{"time zone file", `import "time"; var _, _ = time.LoadLocation("x")`, "time.LoadLocation"},
		{"server's zone, seconds", `import "time"; var _ = time.Unix(0, 0)`, "time.Unix"},
		{"server's zone, milliseconds", `import "time"; var _ = time.UnixMilli(0)`, "time.UnixMilli"},
		{"server's zone, method", `import "time"; func f(t time.Time) time.Time { return t.Local() }`, "Local"},
		{"server's zone, variable", `import "time"; var _ = time.Local`, "Local"},
		{"built-in print", `func f(b []byte) { print(string(b)) }`, "print"},
		{"built-in println", `func f(b []byte) { println(string(b)) }`, "println"},
		{"standard output", `import "fmt"; func f() { fmt.Println() }`, "fmt.Println"},
		{"syntax error", `func`, "expected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "a.go", "package a\n"+tc.src)
			vs := checkSource(dir)
			if tc.want == "" {
				if len(vs) != 0 {
					t.Fatalf("violations = %v", vs)
				}
				return
			}
			if len(vs) != 1 || vs[0].rule != ruleSource || !strings.Contains(vs[0].detail, tc.want) {
				t.Fatalf("violations = %v, want one about %s", vs, tc.want)
			}
		})
	}
}

func TestSourceReadsEveryFileButTests(t *testing.T) {
	dir := t.TempDir()
	if got := rules(checkSource(dir)); !slices.Equal(got, []string{ruleSource}) {
		t.Errorf("no source files: rules = %v, want a failure", got)
	}
	const clock = "import \"time\"\nvar _ = time.Now()\n"
	write(t, dir, "a.go", "package a\n")
	write(t, dir, "a_test.go", "package a\n"+clock)
	if vs := checkSource(dir); len(vs) != 0 {
		t.Errorf("test file: violations = %v", vs)
	}
	write(t, dir, "b_plan9.go", "//go:build plan9\n\npackage a\n"+clock)
	if vs := checkSource(dir); len(vs) != 1 {
		t.Errorf("file for another system: violations = %v, want 1", vs)
	}
}

func TestSourceRefusesObjectAndAssemblyFiles(t *testing.T) {
	for _, name := range []string{"a_amd64.s", "a.syso"} {
		dir := t.TempDir()
		write(t, dir, "a.go", "package a\n")
		write(t, dir, name, "")
		vs := checkSource(dir)
		if len(vs) != 1 || vs[0].rule != ruleSource || !strings.Contains(vs[0].detail, name) {
			t.Errorf("%s: violations = %v, want one that names the file", name, vs)
		}
	}
}

func write(t *testing.T, dir, name, src string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
}
