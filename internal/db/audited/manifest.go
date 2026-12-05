// Package audited loads db/audited-tables.yaml (ADR-004 decision 2, R12;
// PLAN-005 P5-11) and generates from it every writer role's audit_log grants
// and policies. nava-db migrate merges the grants into db/grants.yaml before
// applying it, converges the policies (ApplyPolicies) and runs the CI-A3
// catalogue check (Check) in its post-run gate.
package audited

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/strictyaml"
)

// Manifest is db/audited-tables.yaml.
type Manifest struct {
	Audited map[string]Table     `yaml:"audited"`
	Exempt  map[string]Exemption `yaml:"exempt"`
	// Derived lists, per audited table, the columns derived from another
	// column of the same row and rebuildable from it (TICK-1216,
	// ADR-006-A3 D1: records.px_*). A runtime role may UPDATE one with no
	// audit entry; it is never an audited column nor a payload column.
	Derived map[string]Derived `yaml:"derived"`
	// Platform lists the tables whose writes need a platform_audit_log entry
	// in the same transaction (ADR-004-A3 A3-9 to A3-11): their
	// platform_audit_commit_check triggers. CI-A3 reads each trigger's events
	// and WHEN from here, never from the grants (N4).
	Platform map[string]PlatformTable `yaml:"platform"`
	// AbsentLogColumns are R10 columns the database does not have yet. It is
	// never read from YAML and is empty in production; a test that migrates
	// only up to an earlier version sets it, so MergeGrants and Check name
	// only columns that exist (TICK-1170).
	AbsentLogColumns []string `yaml:"-"`
}

// Table is one audited table.
type Table struct {
	WriterRoles     []string `yaml:"writer_roles"`
	AuditedColumns  []string `yaml:"audited_columns"`
	SubjectType     string   `yaml:"subject_type"`
	SubjectIDColumn string   `yaml:"subject_id_column"`
	Attached        bool     `yaml:"attached"`
}

// PlatformTable is one table under platform: (A3-10).
type PlatformTable struct {
	// SubjectType is the entry's subject_type (subjects.Platform).
	SubjectType string `yaml:"subject_type"`
	// KeyColumn is the column whose value, as text, is the entry's
	// subject_key.
	KeyColumn string `yaml:"key_column"`
	// Attached is true once a migration has attached the triggers.
	Attached bool `yaml:"attached"`
	// Triggers are the table's platform_audit_commit_check triggers, one
	// per distinct event set and WHEN (two on tenants, A3-11).
	Triggers []PlatformTrigger `yaml:"triggers"`
	// MirrorExempt are the write privileges on the table that fire no
	// check, each with its reason (A3-10 rule (ii), enforced from T-A3-4).
	MirrorExempt []MirrorExemption `yaml:"mirror_exempt"`
}

// PlatformTrigger is one platform_audit_commit_check trigger's shape.
type PlatformTrigger struct {
	// Events are INSERT, UPDATE and/or DELETE.
	Events []string `yaml:"events"`
	// UpdateOf is the UPDATE OF column list; empty fires on any UPDATE.
	UpdateOf []string `yaml:"update_of"`
	// When is the trigger's WHEN condition as pg_get_triggerdef deparses
	// it, for example "(old.state IS DISTINCT FROM new.state)"; empty for
	// none.
	When string `yaml:"when"`
}

// MirrorExemption is one write privilege a platform table's check leaves out.
type MirrorExemption struct {
	Role      string `yaml:"role"`
	Privilege string `yaml:"privilege"`
	Reason    string `yaml:"reason"`
	// Columns, for an UPDATE entry, are the only columns it covers; required
	// on UPDATE, not allowed on INSERT or DELETE.
	Columns []string `yaml:"columns"`
}

// PlatformTriggerFunction is the platform commit check's trigger function
// (db/migrations/20261204120000_platform_audit_log.sql).
const PlatformTriggerFunction = "platform_audit_commit_check"

// PlatformTableNames returns the platform: table names, sorted.
func (a *Manifest) PlatformTableNames() []string { return slices.Sorted(maps.Keys(a.Platform)) }

// Derived is the derived class of one audited table.
type Derived struct {
	Columns []string `yaml:"columns"`
	Reason  string   `yaml:"reason"`
}

// DerivedColumns returns table's derived columns, or nil.
func (a *Manifest) DerivedColumns(table string) []string { return a.Derived[table].Columns }

// Exemption is a tenant table that is not audited, and why.
type Exemption struct {
	Reason string `yaml:"reason"`
}

// LogTable is the audit log every writer's generated grants and policies are on.
const LogTable = "audit_log"

// TriggerFunction is the commit-check constraint trigger's function
// (db/migrations/20261103100000_audit_commit_check.sql).
const TriggerFunction = "audit_commit_check"

// OnboardRole is the writer whose policies carry the pinned provisioning
// predicate instead of the canonical one (R12, the ADR-001-E3 pattern).
const OnboardRole = "nava_onboard"

// InsertColumns are the R10 columns a writer may name in an INSERT: never
// occurred_at, txid, backfilled, the seal or the erasure columns.
func InsertColumns() []string {
	return []string{
		"tenant_id", "id", "domain", "action", "subject_type", "subject_id", "entity_definition_id",
		"version_before", "version_after", "actor_principal_id", "actor_system", "source", "source_ref",
		"change_set_id", "causation_id", "causation_depth", "request_id", "content_sha256", "diff_sha256",
		"diff_truncated", "diff_nul_escaped", "envelope_version", "via_client_id", "diff", "diff_salt",
	}
}

// insertColumns is InsertColumns without AbsentLogColumns.
func (a *Manifest) insertColumns() []string {
	return slices.DeleteFunc(InsertColumns(), func(c string) bool { return slices.Contains(a.AbsentLogColumns, c) })
}

// SelectColumns are the columns a writer reads (R12): the commit check's
// probe and the R2 key's version_after.
func SelectColumns() []string {
	return []string{"tenant_id", "occurred_at", "txid", "subject_type", "subject_id", "version_after"}
}

// ProbeColumns are the columns the commit check's probe reads; a role that
// lacks SELECT on any of them cannot commit a write to an attached table.
func ProbeColumns() []string {
	return []string{"tenant_id", "occurred_at", "txid", "subject_type", "subject_id"}
}

// ReaderRole is the one runtime role that reads audit_log.diff and diff_salt
// (ADR-004-A1 A1-1), through internal/audit/read's own pool.
const ReaderRole = "nava_audit_reader"

// DiffColumns are the raw-diff columns only ReaderRole may SELECT (A1-9).
func DiffColumns() []string { return []string{"diff", "diff_salt"} }

// ReaderColumns are ReaderRole's SELECT columns on audit_log (A1-1): every
// column the reader returns, diff and diff_salt included, never txid; and
// prev_hash, entry_hash and erasure_ref for the export's R20 anchor, stub and
// entry lines (P5-40a, TICK-612).
func ReaderColumns() []string {
	return []string{
		"tenant_id", "id", "occurred_at", "domain", "action", "subject_type", "subject_id", "entity_definition_id",
		"version_before", "version_after", "actor_principal_id", "actor_system", "source", "source_ref",
		"change_set_id", "causation_id", "causation_depth", "request_id", "backfilled", "content_sha256",
		"diff_sha256", "diff_truncated", "diff_nul_escaped", "envelope_version", "via_client_id", "diff", "diff_salt", "seq", "prev_hash", "entry_hash", "sealed_at", "erased_at",
		"erasure_ref",
	}
}

// SelectPolicy is audit_log's hand-written SELECT policy, and SelectPolicyRoles
// exactly the roles it is TO (A1-3, A1-9). nava_app is not one: its rows come
// from the generated audit_log_writer_select.
const SelectPolicy = "audit_log_select"

// SelectPolicyRoles is the role list of SelectPolicy, sorted.
func SelectPolicyRoles() []string { return []string{ReaderRole, "nava_erasure", "nava_worker"} }

var identRe = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// Parse decodes and validates a manifest against the grant manifest m: every
// writer role must be a role of m other than its owner.
func Parse(b []byte, m *grants.Manifest) (*Manifest, error) {
	var a Manifest
	if err := strictyaml.Decode(b, &a); err != nil {
		return nil, fmt.Errorf("audited-tables manifest: %w", err)
	}
	if err := a.Validate(m); err != nil {
		return nil, fmt.Errorf("audited-tables manifest: %w", err)
	}
	return &a, nil
}

// Validate checks the manifest's internal consistency and its roles against
// m. It does not look at the database; Check does.
func (a *Manifest) Validate(m *grants.Manifest) error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	if len(a.Audited) == 0 {
		bad("no audited tables")
	}
	for name, t := range a.Audited {
		if _, _, err := grants.SplitTable(name); err != nil {
			bad("audited: %v", err)
		}
		if name == LogTable || name == "public."+LogTable {
			bad("audited.%s: the audit log cannot audit itself", name)
		}
		if _, ok := a.Exempt[name]; ok {
			bad("audited.%s: also listed under exempt", name)
		}
		if len(t.WriterRoles) == 0 {
			bad("audited.%s: writer_roles is empty", name)
		}
		for _, r := range t.WriterRoles {
			if _, ok := m.Roles[r]; !ok {
				bad("audited.%s: writer role %q is not a role in db/grants.yaml", name, r)
			} else if r == m.Owner() {
				bad("audited.%s: writer role %q is the owner, which needs no generated grant", name, r)
			}
		}
		if hasDup(t.WriterRoles) {
			bad("audited.%s: writer_roles repeat", name)
		}
		for _, c := range t.AuditedColumns {
			if !identRe.MatchString(c) {
				bad("audited.%s: audited column %q is not a lower-case identifier", name, c)
			}
		}
		if hasDup(t.AuditedColumns) {
			bad("audited.%s: audited_columns repeat", name)
		}
		if !subjects.Type(t.SubjectType).Valid() {
			bad("audited.%s: subject_type %q is not registered in internal/audit/subjects.go", name, t.SubjectType)
		}
		if !identRe.MatchString(t.SubjectIDColumn) {
			bad("audited.%s: subject_id_column %q is not a lower-case identifier", name, t.SubjectIDColumn)
		}
	}
	for name, d := range a.Derived {
		t, ok := a.Audited[name]
		if !ok {
			bad("derived.%s: not an audited table", name)
		}
		if strings.TrimSpace(d.Reason) == "" {
			bad("derived.%s: reason is required", name)
		}
		if len(d.Columns) == 0 {
			bad("derived.%s: columns is empty", name)
		}
		if hasDup(d.Columns) {
			bad("derived.%s: columns repeat", name)
		}
		for _, c := range d.Columns {
			switch {
			case !identRe.MatchString(c):
				bad("derived.%s: derived column %q is not a lower-case identifier", name, c)
			case slices.Contains(t.AuditedColumns, c):
				// The commit check's UPDATE OF list, so the audit diff.
				bad("derived.%s: derived column %s is in audited_columns", name, c)
			case slices.Contains(metadata.PayloadColumns(), c):
				// The record payload, so every entry's content and diff.
				bad("derived.%s: derived column %s is a record payload column (metadata.PayloadColumns)", name, c)
			}
		}
	}
	errs = append(errs, a.validatePlatform(m)...)
	for name, e := range a.Exempt {
		if _, _, err := grants.SplitTable(name); err != nil {
			bad("exempt: %v", err)
		}
		if strings.TrimSpace(e.Reason) == "" {
			bad("exempt.%s: reason is required", name)
		}
	}
	return errors.Join(errs...)
}

// Writers returns every writer role of every audited table, sorted.
func (a *Manifest) Writers() []string {
	var out []string
	for _, t := range a.Audited {
		out = append(out, t.WriterRoles...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// TableNames returns the audited table names, sorted.
func (a *Manifest) TableNames() []string { return slices.Sorted(maps.Keys(a.Audited)) }

// MergeGrants returns a copy of m with every writer's generated audit_log
// grants (R12) added: INSERT on InsertColumns and SELECT on SelectColumns.
// A role whose db/grants.yaml entry already lists columns for that
// privilege keeps them too (nava_worker's sealer SELECT); a table-level
// grant stays table-level. m is not modified. Merging twice gives the same
// manifest.
func (a *Manifest) MergeGrants(m *grants.Manifest) (*grants.Manifest, error) {
	out := *m
	out.Roles = make(map[string]grants.Role, len(m.Roles))
	maps.Copy(out.Roles, m.Roles)
	for _, w := range a.Writers() {
		r, ok := out.Roles[w]
		if !ok {
			return nil, fmt.Errorf("audited-tables manifest: writer role %q is not a role in db/grants.yaml", w)
		}
		tables := make(map[string]map[string][]string, len(r.Tables)+1)
		maps.Copy(tables, r.Tables)
		privs := make(map[string][]string, len(tables[LogTable])+2)
		for p, cols := range tables[LogTable] {
			privs[p] = slices.Clone(cols)
		}
		for p, cols := range map[string][]string{"INSERT": a.insertColumns(), "SELECT": SelectColumns()} {
			have, listed := privs[p]
			if listed && len(have) == 0 {
				continue // table-level already
			}
			privs[p] = union(have, cols)
		}
		tables[LogTable] = privs
		r.Tables = tables
		out.Roles[w] = r
	}
	if err := out.Validate(); err != nil {
		return nil, fmt.Errorf("grants manifest after merging the audited-tables grants: %w", err)
	}
	return &out, nil
}

// union is a followed by every element of b that a lacks.
func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, v := range b {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func hasDup(s []string) bool {
	c := slices.Clone(s)
	slices.Sort(c)
	return len(slices.Compact(c)) != len(s)
}

// Load parses the grant manifest (db/grants.yaml) and the audited-tables
// manifest (db/audited-tables.yaml) and returns the effective grant
// manifest, with every writer's generated audit_log grants merged in, and
// the audited-tables manifest. It is what nava-db migrate applies and what
// the catalogue gate compares against; db-roles needs only the roles, which
// the merge leaves alone.
func Load(grantsYAML, auditedYAML []byte) (*grants.Manifest, *Manifest, error) {
	m, err := grants.Parse(grantsYAML)
	if err != nil {
		return nil, nil, err
	}
	a, err := Parse(auditedYAML, m)
	if err != nil {
		return nil, nil, err
	}
	merged, err := a.MergeGrants(m)
	if err != nil {
		return nil, nil, err
	}
	return merged, a, nil
}

var platformEvents = []string{"INSERT", "UPDATE", "DELETE"} //nolint:gochecknoglobals // read-only, set once

// validatePlatform checks the platform: section (A3-10).
func (a *Manifest) validatePlatform(m *grants.Manifest) []error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	for name, t := range a.Platform {
		if _, _, err := grants.SplitTable(name); err != nil {
			bad("platform: %v", err)
		}
		if _, ok := a.Audited[name]; ok {
			bad("platform.%s: also listed under audited", name)
		}
		if _, ok := a.Exempt[name]; ok {
			bad("platform.%s: also listed under exempt", name)
		}
		if !subjects.PlatformType(t.SubjectType).Valid() {
			bad("platform.%s: subject_type %q is not a platform subject type in internal/audit/subjects", name, t.SubjectType)
		}
		if !identRe.MatchString(t.KeyColumn) {
			bad("platform.%s: key_column %q is not a lower-case identifier", name, t.KeyColumn)
		}
		if len(t.Triggers) == 0 {
			bad("platform.%s: triggers is empty", name)
		}
		seen := map[string]bool{}
		for i, tr := range t.Triggers {
			if len(tr.Events) == 0 {
				bad("platform.%s: triggers[%d]: events is empty", name, i)
			}
			if hasDup(tr.Events) {
				bad("platform.%s: triggers[%d]: events repeat", name, i)
			}
			for _, e := range tr.Events {
				if !slices.Contains(platformEvents, e) {
					bad("platform.%s: triggers[%d]: event %q is not one of %v", name, i, e, platformEvents)
				}
			}
			if len(tr.UpdateOf) > 0 && !slices.Contains(tr.Events, "UPDATE") {
				bad("platform.%s: triggers[%d]: update_of without an UPDATE event", name, i)
			}
			for _, c := range tr.UpdateOf {
				if !identRe.MatchString(c) {
					bad("platform.%s: triggers[%d]: update_of column %q is not a lower-case identifier", name, i, c)
				}
			}
			if hasDup(tr.UpdateOf) {
				bad("platform.%s: triggers[%d]: update_of repeats", name, i)
			}
			if tr.When != strings.TrimSpace(tr.When) {
				bad("platform.%s: triggers[%d]: when has surrounding space", name, i)
			}
			sig := tr.signature(t)
			if seen[sig] {
				bad("platform.%s: triggers[%d] repeats another trigger", name, i)
			}
			seen[sig] = true
		}
		for i, e := range t.MirrorExempt {
			if _, ok := m.Roles[e.Role]; !ok {
				bad("platform.%s: mirror_exempt[%d]: role %q is not a role in db/grants.yaml", name, i, e.Role)
			}
			if !slices.Contains(platformEvents, e.Privilege) {
				bad("platform.%s: mirror_exempt[%d]: privilege %q is not one of %v", name, i, e.Privilege, platformEvents)
			}
			if strings.TrimSpace(e.Reason) == "" {
				bad("platform.%s: mirror_exempt[%d]: reason is required", name, i)
			}
			if len(e.Columns) > 0 && e.Privilege != "UPDATE" {
				bad("platform.%s: mirror_exempt[%d]: columns is only allowed on an UPDATE entry", name, i)
			}
			if e.Privilege == "UPDATE" && len(e.Columns) == 0 {
				bad("platform.%s: mirror_exempt[%d]: an UPDATE entry needs columns (the columns it covers)", name, i)
			}
			for _, c := range e.Columns {
				if !identRe.MatchString(c) {
					bad("platform.%s: mirror_exempt[%d]: columns entry %q is not a lower-case identifier", name, i, c)
				}
			}
		}
	}
	return errs
}

// signature is the trigger's shape as CI-A3 compares it with the
// catalogue's: AFTER <events in INSERT, DELETE, UPDATE order> [OF <sorted
// columns>] FOR EACH ROW [WHEN <when>] (subject_type, key_column).
func (tr PlatformTrigger) signature(t PlatformTable) string {
	var ev []string
	for _, e := range []string{"INSERT", "DELETE", "UPDATE"} {
		if slices.Contains(tr.Events, e) {
			ev = append(ev, e)
		}
	}
	return triggerSignature(ev, slices.Sorted(slices.Values(tr.UpdateOf)), tr.When, []string{t.SubjectType, t.KeyColumn})
}

func triggerSignature(events, updateOf []string, when string, args []string) string {
	s := "AFTER " + strings.Join(events, " OR ")
	if len(updateOf) > 0 {
		s += " OF " + strings.Join(updateOf, ", ")
	}
	s += " FOR EACH ROW"
	if when != "" {
		s += " WHEN " + when
	}
	return s + fmt.Sprintf(" %q", args)
}
