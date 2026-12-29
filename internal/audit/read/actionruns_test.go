package read

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/patchwalk"
)

// ADR-019 D12, rule 3 (TICK-1647): the list and the export show nothing of an
// action's inputs, whatever the reader may see and whatever the masker says.
func TestMaskRedactsEveryActionRun(t *testing.T) {
	def := uuid.New()
	run := func(domain, diff string) Entry {
		e := Entry{Domain: domain, SubjectType: "action_run", EntityDefinitionID: &def, DiffSalt: []byte{1}}
		if diff != "" {
			e.Diff = json.RawMessage(diff)
		}
		return e
	}
	for name, m := range map[string]Masker{"nothing masked": StaticMasker{}, "a masker that fails": failingMasker{}} {
		entries := []Entry{run("record", `[{"op":"add","path":"/action_run/inputs/a","value":{"value":1,"fields":[]}}]`), run("record", `[]`), run("config", "not json")}
		if err := (&Reader{Masker: m}).mask(t.Context(), nil, entries); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for i, e := range entries {
			if string(e.Diff) != redactedDiff || !e.DiffRedacted || e.DiffSalt != nil {
				t.Errorf("%s, entry %d: %s redacted %v salt %v; want the whole diff redacted, no salt", name, i, e.Diff, e.DiffRedacted, e.DiffSalt)
			}
		}
	}
	erased := []Entry{run("record", "")}
	if err := (&Reader{Masker: StaticMasker{}}).mask(t.Context(), nil, erased); err != nil {
		t.Fatal(err)
	}
	if e := erased[0]; e.Diff != nil || e.DiffRedacted || e.DiffSalt != nil {
		t.Errorf("an erased entry = %+v, want it as any erased entry", e)
	}
}

type failingMasker struct{}

func (failingMasker) MaskedPaths(context.Context, pgx.Tx, Subject) ([]patchwalk.Pointer, error) {
	return nil, errors.New("masker")
}

func TestRawActionRunsNeedsAPool(t *testing.T) {
	if _, err := (&Reader{}).RawActionRuns(t.Context(), uuid.New(), uuid.New(), nil, 1); !errors.Is(err, ErrNoPool) {
		t.Errorf("err = %v, want ErrNoPool", err)
	}
}

// RawActionRuns gives diffs without a mask, so only the route that masks them
// itself may name it. Every non-test Go file is read, build tags ignored.
func TestOnlyDecisionsReadsRawActionRuns(t *testing.T) {
	const (
		root = "../../.."
		name = "RawActionRuns"
	)
	var users []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == "node_modules" || n == "testdata" || n == ".git" || n == "scratch" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path) //nolint:gosec // a file of this repository
		if err != nil || !bytes.Contains(src, []byte(name)) {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		found := false
		ast.Inspect(f, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			found = found || ok && id.Name == name
			return !found
		})
		if found {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			users = append(users, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(users)
	if want := []string{"internal/audit/read/actionruns.go", "internal/server/records_decisions.go"}; !slices.Equal(users, want) {
		t.Errorf("files that name %s = %v, want %v", name, users, want)
	}
}
