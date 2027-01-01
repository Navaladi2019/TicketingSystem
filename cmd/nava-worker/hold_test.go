package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent/adkhost"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/seal"
	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/backfill"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/schemabackfill"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// allRegistrations has everything the process can register, with no database.
func allRegistrations() registrations {
	return registrations{
		agents: &adkhost.Host{},
		refs:   &workerguard.Activities{}, seal: &seal.Activities{}, dateSweep: &datesweep.Activities{},
		runCheck: &runcheck.Activities{},
		fields:   &backfill.Activities{}, interp: &interp.Activities{}, schema: &schemabackfill.Activities{},
		schemaWorkflow: &schemabackfill.Workflow{},
	}
}

// registeredActivities is every activity name nava-worker registers, on all of
// its queues.
func registeredActivities() []string {
	w, bw, aw := &recordingRegistry{}, &recordingRegistry{}, &recordingRegistry{}
	registerAll(w, bw, aw, allRegistrations(), true)
	return slices.Concat(w.activities, bw.activities, aw.activities)
}

// holdProblems compares the registered names with the declarations.
func holdProblems(registered []string, holds map[string]interp.Hold) []string {
	var out []string
	for _, name := range registered {
		if h := holds[name]; h != interp.Held && h != interp.Exempt {
			out = append(out, name+" is registered but declared neither held nor exempt for a suspended tenant (interp.ActivityHolds)")
		}
	}
	for name := range holds {
		if !slices.Contains(registered, name) {
			out = append(out, name+" is declared but nava-worker does not register it")
		}
	}
	slices.Sort(out)
	return out
}

// CI-7 (ADR-016 D6): every activity nava-worker registers is declared held or
// exempt, and removing any one declaration fails the check.
func TestEveryActivityIsHeldOrExempt(t *testing.T) {
	registered, holds := registeredActivities(), interp.ActivityHolds()
	if len(registered) < 20 {
		t.Fatalf("only %d activities registered: %v", len(registered), registered)
	}
	if p := holdProblems(registered, holds); len(p) > 0 {
		t.Errorf("%s", strings.Join(p, "\n"))
	}
	for _, name := range registered {
		less := maps.Clone(holds)
		delete(less, name)
		if len(holdProblems(registered, less)) == 0 {
			t.Errorf("the check passes without the declaration of %s", name)
		}
	}
	var held []string
	for name, h := range holds {
		if h == interp.Held {
			held = append(held, name)
		}
	}
	slices.Sort(held)
	held = slices.DeleteFunc(held, func(name string) bool { return !strings.HasPrefix(name, interp.WorkflowType) })
	if want := []string{interp.ApplyStepActivity, interp.NextStepActivity, interp.StartAgentActivity}; !slices.Equal(held, want) {
		t.Errorf("held %v, want %v", held, want)
	}
}

// registerAll is the only caller of a register function outside the register
// functions themselves, so TestEveryActivityIsHeldOrExempt sees every name.
func TestOnlyRegisterAllRegisters(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	for _, e := range files {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), e.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || strings.HasPrefix(fn.Name.Name, "register") {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				name := ""
				switch x := c.Fun.(type) {
				case *ast.Ident:
					name = x.Name
				case *ast.SelectorExpr:
					name = x.Sel.Name
				}
				switch {
				case name == "registerAll":
					calls++
				case name == "RegisterMetrics":
				case strings.HasPrefix(name, "register"), strings.HasPrefix(name, "Register"):
					t.Errorf("%s: %s calls %s; register in registerAll", e.Name(), fn.Name.Name, name)
				}
				return true
			})
		}
	}
	if calls != 1 {
		t.Errorf("registerAll is called %d times, want 1", calls)
	}
}
