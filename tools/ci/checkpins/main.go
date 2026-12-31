// Command checkpins enforces docs/pins.md (T05, TICK-94): every direct
// require in every go.mod has a row naming its version, every image in the
// compose files and Dockerfiles has a row naming its tag, no Go or shell file
// spells a pinned image with a tag, and no module from the Forbidden section
// appears in any go.mod or go.sum.
//
// A version cell may scope versions to a directory: "v1.84.0 @., v1.79.3
// @temporal-server" accepts v1.84.0 only in ./go.mod and v1.79.3 only in
// temporal-server/go.mod (for images: Dockerfiles under that directory).
// Parenthesised text in a cell is a note and never matches.
//
// A compose image ref that uses ${VAR}, ${VAR:-default} or ${VAR-default}
// (TICK-193) is resolved before the comparison: the value .env.example sets
// for VAR, else the default. A ref that does not resolve is a problem, so the
// locally built nava/* images are checked like any other. Dockerfiles still
// skip a FROM that names a build ARG.
//
// It also enforces ADR-001-E4 rules 7 and 8 (samego.go): the Go version of
// every FROM golang: in a tracked Dockerfile equals the toolchain of the
// module it ships, and no go.work is tracked; and ADR-001-A7 (vulncheck.go):
// one govulncheck version across docs/pins.md, Makefile and the govulncheck
// workflow (V-6), and no tracked go.mod or vendor/ path that takes code out
// of the scan (V-7).
//
// Usage: checkpins [-root dir] [-pins file] [-same-go=false]. It exits 1 and prints one line
// per problem when anything is out of step.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

func main() { os.Exit(cli(os.Args[1:], os.Stdout, os.Stderr)) }

// cli parses the flags and runs the check, returning the exit code: 0, 1 when
// anything is out of step, or 2 when the check could not run.
func cli(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("checkpins", flag.ContinueOnError)
	fl.SetOutput(stderr)
	root := fl.String("root", ".", "repository root")
	pinsFile := fl.String("pins", "docs/pins.md", "pins file, relative to -root unless absolute")
	sameGo := fl.Bool("same-go", true, "also check ADR-001-E4 rules 7 and 8 and ADR-001-A7 V-6 and V-7 (scanned Go is shipped Go; one govulncheck version; no tracked go.work, nested go.mod or vendor/); needs root to be a git work tree")
	if err := fl.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0 // as flag.ExitOnError does
		}
		return 2
	}

	pinsPath := *pinsFile
	if !filepath.IsAbs(pinsPath) {
		pinsPath = filepath.Join(*root, pinsPath)
	}
	problems, err := check(*root, pinsPath)
	if err != nil {
		fmt.Fprintln(stderr, "check-pins:", err)
		return 2
	}
	if *sameGo {
		ps, err := checkSameGo(*root)
		if err != nil {
			fmt.Fprintln(stderr, "check-pins:", err)
			return 2
		}
		problems = append(problems, ps...)
		if ps, err = checkVulnVersion(*root, pinsPath); err != nil {
			fmt.Fprintln(stderr, "check-pins:", err)
			return 2
		}
		problems = append(problems, ps...)
	}
	for _, p := range problems {
		fmt.Fprintln(stderr, "check-pins:", p)
	}
	if len(problems) > 0 {
		return 1
	}
	fmt.Fprintln(stdout, "check-pins: ok")
	return 0
}

// pins is the parsed docs/pins.md.
type pins struct {
	modules   map[string]string // module path -> version cell
	images    map[string]string // image name -> version cell
	forbidden []string          // module path prefixes
	literalRe *regexp.Regexp    // a pinned image name followed by a tag
	env       map[string]string // .env.example, for compose image refs
	sources   map[string]source // image:tag -> its Image sources row
}

// source is one row of the Image sources table (TICK-1472): where CI gets a
// Docker Hub image, and the digest every source must serve.
type source struct {
	digest string
	repos  []string // in the order scripts/ci/pull-images.sh tries them
}

// check returns one line per problem found under root.
func check(root, pinsPath string) ([]string, error) {
	p, err := parsePins(pinsPath)
	if err != nil {
		return nil, err
	}
	if p.env, err = parseEnv(filepath.Join(root, ".env.example")); err != nil {
		return nil, err
	}
	problems := checkSources(p)
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch d.Name() {
			case ".git", "testdata", "node_modules", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if literalChecked(rel) {
			ps, err := checkLiterals(path, rel, p)
			problems = append(problems, ps...)
			if err != nil {
				return err
			}
		}
		switch {
		case d.Name() == "go.mod":
			ps, err := checkGoMod(path, rel, p)
			problems = append(problems, ps...)
			return err
		case d.Name() == "go.sum":
			ps, err := checkForbidden(path, rel, p, sumModules)
			problems = append(problems, ps...)
			return err
		case d.Name() == "Dockerfile" || strings.HasSuffix(d.Name(), ".Dockerfile"):
			ps, err := checkImages(path, rel, p, fromRe, false)
			problems = append(problems, ps...)
			return err
		case isComposeFile(rel):
			ps, err := checkImages(path, rel, p, imageRe, true)
			problems = append(problems, ps...)
			return err
		}
		return nil
	})
	return problems, err
}

func isComposeFile(rel string) bool {
	base := filepath.Base(rel)
	return (strings.HasPrefix(base, "compose") || strings.HasPrefix(base, "docker-compose")) &&
		(strings.HasSuffix(base, ".yaml") || strings.HasSuffix(base, ".yml"))
}

var (
	// A backticked name in a table's first column.
	codeRe = regexp.MustCompile("`([^`]+)`")
	// FROM [--platform=x] image[:tag] [AS name]
	fromRe = regexp.MustCompile(`(?i)^\s*FROM\s+(?:--\S+\s+)*(\S+)`)
	// image: name[:tag]
	imageRe = regexp.MustCompile(`^\s*image:\s*["']?([^"'\s#]+)`)
	// "version @dir" entries in a version cell.
	scopedRe = regexp.MustCompile(`(\S+)\s+@(\S+)`)
	// A parenthesised note in a version cell.
	noteRe = regexp.MustCompile(`\([^)]*\)`)
	// Version tokens in a version cell.
	tokenRe = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9.+_-]*`)
	// $$, $VAR, ${VAR}, ${VAR:-default}, ${VAR-default}, or any other ${...}.
	varRe = regexp.MustCompile(`\$\$|\$([A-Za-z_][A-Za-z0-9_]*)|\$\{([A-Za-z_][A-Za-z0-9_]*)(?:(:?-)([^}]*))?\}|\$\{[^}]*\}`)
)

// parseEnv reads KEY=VALUE lines from an env file such as .env.example. A
// missing file is an empty environment.
func parseEnv(path string) (map[string]string, error) {
	env := map[string]string{}
	data, err := os.ReadFile(path) //nolint:gosec // root/.env.example
	if errors.Is(err, fs.ErrNotExist) {
		return env, nil
	}
	if err != nil {
		return nil, err
	}
	for raw := range strings.SplitSeq(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		env[strings.TrimSpace(k)] = v
	}
	return env, nil
}

// resolveRef expands the variables of a compose image ref the way docker
// compose does with env as the environment. It fails on a variable that has
// no value and no default, and on any form other than those in varRe.
func resolveRef(ref string, env map[string]string) (string, error) {
	var bad string
	out := varRe.ReplaceAllStringFunc(ref, func(m string) string {
		if m == "$$" {
			return "$"
		}
		sm := varRe.FindStringSubmatch(m)
		name, op, def := sm[1]+sm[2], sm[3], sm[4]
		if name == "" {
			bad = m
			return m
		}
		v, set := env[name]
		switch {
		case op == ":-" && v == "", op == "-" && !set:
			return def
		case !set:
			bad = m
			return m
		}
		return v
	})
	if bad != "" {
		return "", fmt.Errorf("%s has no value in .env.example and no default", bad)
	}
	return out, nil
}

// parsePins reads the Images, Go modules and Forbidden tables. Any other
// section is documentation only.
func parsePins(path string) (*pins, error) {
	f, err := os.Open(path) //nolint:gosec // a path the caller chose
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	p := &pins{modules: map[string]string{}, images: map[string]string{}, sources: map[string]source{}}
	section := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if h, ok := strings.CutPrefix(line, "## "); ok {
			section = strings.ToLower(strings.TrimSpace(h))
			continue
		}
		if !strings.HasPrefix(line, "|") || strings.HasPrefix(line, "| ---") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) < 2 {
			continue
		}
		names := codeRe.FindAllStringSubmatch(cells[0], -1)
		for _, n := range names {
			name := strings.TrimSpace(n[1])
			switch section {
			case "go modules":
				p.modules[name] = cells[1]
			case "images":
				p.images[name] = cells[1]
			case "forbidden":
				p.forbidden = append(p.forbidden, name)
			case "image sources":
				src, err := parseSource(name, cells)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", path, err)
				}
				p.sources[name] = src
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(p.modules) == 0 || len(p.images) == 0 {
		return nil, fmt.Errorf("%s: no Go modules or Images table found", path)
	}
	if len(p.forbidden) == 0 {
		return nil, fmt.Errorf("%s: no ## Forbidden table found", path)
	}
	names := make([]string, 0, len(p.images))
	for name := range p.images {
		names = append(names, regexp.QuoteMeta(name))
	}
	sort.Strings(names)
	p.literalRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9_./-])((?:` + strings.Join(names, "|") + `):[0-9][A-Za-z0-9._-]*)`)
	return p, nil
}

// digestRe is a whole image digest.
var digestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// parseSource reads one Image sources row: image:tag, digest, repositories.
func parseSource(name string, cells []string) (source, error) {
	var src source
	if _, tag := splitImage(name); tag == "" || len(cells) < 3 {
		return src, fmt.Errorf("image sources row %s: want image:tag, a digest and the sources", name)
	}
	src.digest = strings.Trim(strings.TrimSpace(cells[1]), "`")
	if !digestRe.MatchString(src.digest) {
		return src, fmt.Errorf("image sources row %s: %q is not a sha256 digest", name, src.digest)
	}
	for _, m := range codeRe.FindAllStringSubmatch(cells[2], -1) {
		// One digest per row: a source can't have a tag or digest of its own.
		if _, tag := splitImage(m[1]); tag != "" || strings.Contains(m[1], "@") {
			return src, fmt.Errorf("image sources row %s: %q is not a repository", name, m[1])
		}
		src.repos = append(src.repos, m[1])
	}
	if len(src.repos) == 0 {
		return src, fmt.Errorf("image sources row %s names no source", name)
	}
	return src, nil
}

// ecrPublic is the registry whose images need a second source.
const ecrPublic = "public.ecr.aws/"

// checkSources reports an Image sources row whose image:tag the Images table
// does not pin, so a bump of one table without the other fails, and one that
// only ECR Public serves: it refuses downloads per IP address (TICK-1854).
func checkSources(p *pins) []string {
	var problems []string
	for ref, src := range p.sources {
		ecr := 0
		for _, repo := range src.repos {
			if strings.HasPrefix(repo, ecrPublic) {
				ecr++
			}
		}
		if ecr > 0 && ecr == len(src.repos) {
			problems = append(problems, fmt.Sprintf("docs/pins.md: image sources row %s: public.ecr.aws needs a second source", ref))
		}
		name, tag := splitImage(ref)
		if !slices.Contains(tokenRe.FindAllString(noteRe.ReplaceAllString(p.images[name], " "), -1), tag) {
			problems = append(problems, fmt.Sprintf("docs/pins.md: image sources row %s, but the Images table pins %q", ref, strings.TrimSpace(p.images[name])))
		}
	}
	sort.Strings(problems)
	return problems
}

// fromSource maps a Dockerfile FROM ref to the image it is a copy of. An image
// with an Image sources row must be named by its first source, tag and digest,
// never by its Docker Hub name; problem says what is wrong.
func fromSource(ref string, p *pins) (name, problem string) {
	name, tag := splitImage(ref)
	_, digest, _ := strings.Cut(ref, "@")
	copyOf := ""
	for image, src := range p.sources {
		upstream, pinned := splitImage(image)
		isCopy := name == src.repos[0]
		if isCopy {
			copyOf = upstream
		}
		if tag != pinned || (!isCopy && officialImage(name) != upstream) {
			continue
		}
		if !isCopy || digest != src.digest {
			return upstream, fmt.Sprintf("image %s must be %s:%s@%s (docs/pins.md Image sources)", ref, src.repos[0], pinned, src.digest)
		}
		return upstream, ""
	}
	if copyOf != "" {
		return copyOf, fmt.Sprintf("image %s: docs/pins.md Image sources has no row for %s:%s", ref, copyOf, tag)
	}
	if strings.HasPrefix(name, ecrPublic) {
		return name, fmt.Sprintf("image %s has no Image sources row in docs/pins.md, so no second source", ref)
	}
	return name, ""
}

// require is one require line of a go.mod.
type require struct {
	path, version string
	indirect      bool
}

// parseGoMod returns the requires of a go.mod, in either form.
func parseGoMod(path string) ([]require, error) {
	data, err := os.ReadFile(path) //nolint:gosec // a go.mod found by the walk
	if err != nil {
		return nil, err
	}
	var reqs []require
	inBlock := false
	for raw := range strings.SplitSeq(string(data), "\n") {
		line := strings.TrimSpace(raw)
		indirect := strings.Contains(line, "// indirect")
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case line == "require (":
			inBlock = true
			continue
		case inBlock && line == ")":
			inBlock = false
			continue
		case strings.HasPrefix(line, "require "):
			line = strings.TrimSpace(strings.TrimPrefix(line, "require "))
		case !inBlock:
			continue
		}
		f := strings.Fields(line)
		if len(f) == 2 {
			reqs = append(reqs, require{path: f[0], version: f[1], indirect: indirect})
		}
	}
	return reqs, nil
}

func checkGoMod(path, rel string, p *pins) ([]string, error) {
	reqs, err := parseGoMod(path)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, r := range reqs {
		if f := forbiddenMatch(r.path, p.forbidden); f != "" {
			problems = append(problems, fmt.Sprintf("%s: requires %s %s, which is forbidden (%s)", rel, r.path, r.version, f))
		}
		if r.indirect {
			continue
		}
		cell, ok := p.modules[r.path]
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: direct require %s %s has no row in docs/pins.md", rel, r.path, r.version))
			continue
		}
		if !versionListed(cell, r.version, filepath.ToSlash(filepath.Dir(rel)), false) {
			problems = append(problems, fmt.Sprintf("%s: %s is %s, but docs/pins.md pins %q", rel, r.path, r.version, strings.TrimSpace(cell)))
		}
	}
	return problems, nil
}

// sumModules returns the module paths named in a go.sum.
func sumModules(path string) ([]string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // a go.sum found by the walk
	if err != nil {
		return nil, err
	}
	var mods []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			mods = append(mods, f[0])
		}
	}
	return mods, nil
}

func checkForbidden(path, rel string, p *pins, list func(string) ([]string, error)) ([]string, error) {
	mods, err := list(path)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var problems []string
	for _, m := range mods {
		if f := forbiddenMatch(m, p.forbidden); f != "" && !seen[m] {
			seen[m] = true
			problems = append(problems, fmt.Sprintf("%s: %s is in the module graph, which is forbidden (%s)", rel, m, f))
		}
	}
	return problems, nil
}

// forbiddenMatch returns the forbidden prefix that mod falls under, or "".
func forbiddenMatch(mod string, forbidden []string) string {
	for _, f := range forbidden {
		if mod == f || strings.HasPrefix(mod, f+"/") {
			return f
		}
	}
	return ""
}

// checkImages checks each image ref that re finds in a file. compose refs are
// resolved first (resolveRef); a Dockerfile FROM that names an ARG is skipped.
func checkImages(path, rel string, p *pins, re *regexp.Regexp, compose bool) ([]string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // a file found by the walk
	if err != nil {
		return nil, err
	}
	stages := map[string]bool{} // FROM <earlier stage>
	var problems []string
	lines := strings.Split(string(data), "\n")
	var starts []bool
	if !compose {
		// TICK-1165: only an instruction line can be a FROM, not a heredoc
		// body or a continuation.
		var unclosed []int
		lines, starts, unclosed = dockerLines(string(data))
		for _, i := range unclosed {
			problems = append(problems, fmt.Sprintf("%s:%d: heredoc %s is never closed; its lines are read as instructions", rel, i+1, heredocWord(lines[i])))
		}
	}
	for i, raw := range lines {
		if starts != nil && !starts[i] {
			continue
		}
		m := re.FindStringSubmatch(raw)
		if m == nil {
			continue
		}
		at := fmt.Sprintf("%s:%d", rel, i+1)
		ref := m[1]
		if f := strings.Fields(raw); len(f) >= 4 && strings.EqualFold(f[len(f)-2], "AS") {
			stages[strings.ToLower(f[len(f)-1])] = true
		}
		if stages[strings.ToLower(ref)] {
			continue
		}
		if strings.Contains(ref, "$") {
			if !compose {
				continue
			}
			resolved, err := resolveRef(ref, p.env)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: image %s: %v", at, ref, err))
				continue
			}
			ref = resolved
		}
		name, tag := splitImage(ref)
		if !compose {
			var problem string
			if name, problem = fromSource(ref, p); problem != "" {
				problems = append(problems, at+": "+problem)
				continue
			}
		}
		if tag == "" || tag == "latest" {
			problems = append(problems, fmt.Sprintf("%s: image %s has no exact tag", at, ref))
			continue
		}
		cell, ok := p.images[name]
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: image %s has no row in docs/pins.md", at, name))
			continue
		}
		if !versionListed(cell, tag, filepath.ToSlash(filepath.Dir(rel)), true) {
			problems = append(problems, fmt.Sprintf("%s: image %s:%s, but docs/pins.md pins %q", at, name, tag, strings.TrimSpace(cell)))
		}
	}
	return problems, nil
}

// splitImage splits name[:tag][@digest]; a colon inside the registry host is
// not a tag separator.
func splitImage(ref string) (name, tag string) {
	ref, _, _ = strings.Cut(ref, "@")
	slash := strings.LastIndex(ref, "/")
	if i := strings.LastIndex(ref, ":"); i > slash {
		return ref[:i], ref[i+1:]
	}
	return ref, ""
}

// versionListed reports whether the version cell allows v in dir (the
// directory of the go.mod or Dockerfile, "." for the root). A cell with
// "version @scope" entries allows only the entries whose scope is dir (for
// images, dir or a parent of it). Otherwise it must name v exactly, or hold a
// "≥ vX" floor that v meets. Notes in parentheses never match.
func versionListed(cell, v, dir string, underScope bool) bool {
	cell = noteRe.ReplaceAllString(cell, " ")
	if scoped := scopedRe.FindAllStringSubmatch(cell, -1); scoped != nil {
		for _, m := range scoped {
			scope := strings.TrimSuffix(strings.Trim(m[2], "`,"), "/")
			inScope := scope == dir ||
				(underScope && (scope == "." || strings.HasPrefix(dir+"/", scope+"/")))
			if inScope && strings.Trim(m[1], "`") == v {
				return true
			}
		}
		return false
	}
	if slices.Contains(tokenRe.FindAllString(cell, -1), v) {
		return true
	}
	if _, floor, ok := strings.Cut(cell, "≥"); ok {
		f := strings.Fields(floor)
		return len(f) > 0 && compareSemver(v, strings.Trim(f[0], "`")) >= 0
	}
	return false
}

// literalChecked: Go and shell files must take image tags from docs/pins.md.
// docs/ (recorded evidence) and this checker's own tests are exempt.
func literalChecked(rel string) bool {
	if !strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, ".sh") {
		return false
	}
	return !strings.HasPrefix(rel, "docs/") && !strings.HasPrefix(rel, "tools/ci/checkpins/")
}

// checkLiterals reports each pinned image spelled with a tag, such as
// postgres:16.10, in a Go or shell file.
func checkLiterals(path, rel string, p *pins) ([]string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // a file found by the walk
	if err != nil {
		return nil, err
	}
	var problems []string
	for i, line := range strings.Split(string(data), "\n") {
		for _, m := range p.literalRe.FindAllStringSubmatch(line, -1) {
			problems = append(problems, fmt.Sprintf("%s:%d: image %s spelled inline; read the tag from docs/pins.md", rel, i+1, m[1]))
		}
	}
	return problems, nil
}

// compareSemver compares vMAJOR.MINOR.PATCH, ignoring any pre-release or
// build suffix. It is enough for the floors in docs/pins.md.
func compareSemver(a, b string) int {
	pa, pb := semverParts(a), semverParts(b)
	for i := range pa {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func semverParts(v string) [3]int {
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	var out [3]int
	for i, s := range strings.SplitN(v, ".", 3) {
		out[i], _ = strconv.Atoi(s)
	}
	return out
}
