package compose

import (
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// ADR-023 D9, check 2 (CI-K3): only the services below get a private key of the
// secret store, each its own pair, as one mounted file. nava-core can lock
// secrets but never unlock them.

// privateKeyServices returns the pairs whose private key a service may mount.
func privateKeyServices() map[string][]string {
	return map[string][]string{
		"nava-inbound": {"inbound"},             // from S34 on
		"nava-worker":  {"outbound"},            // from S86 on
		"nava-secrets": {"inbound", "outbound"}, // the pair being rotated
	}
}

const (
	keyDir         = "deploy/compose/secret-keys" // make dev-secret-keys
	privateFileVar = "NAVA_SECRETS_PRIVATE_FILE"
)

var (
	privateFile = regexp.MustCompile(`^(inbound|outbound)-private`)
	privatePEM  = regexp.MustCompile(`PRIVATE KEY-----`)
	privateName = regexp.MustCompile(`(?i)\w*PRIVATE_KEY\w*`)
	keyFolder   = regexp.MustCompile(`(?:^|/)` + path.Base(keyDir) + `(?:/(.*))?$`)
	composeVar  = regexp.MustCompile(`\$\{\w+(?::?([-?+])([^}]*))?\}|\$\w+`)
)

// composeDoc is one compose file, or several merged ones, as far as this check
// reads it.
type composeDoc struct {
	Services map[string]map[string]any `yaml:"services"`
	Secrets  map[string]map[string]any `yaml:"secrets"`
	Configs  map[string]map[string]any `yaml:"configs"`
	Volumes  map[string]map[string]any `yaml:"volumes"`
	Include  any                       `yaml:"include"`
}

func parseComposeDoc(t *testing.T, name string, data []byte) composeDoc {
	t.Helper()
	var d composeDoc
	if err := yaml.Unmarshal(data, &d); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return d
}

// checkKeyMounts applies the table to every service of the files together. A
// service's settings in all files count, also those a later file would replace:
// that can only refuse more. root is the repository, where relative paths start.
func checkKeyMounts(root string, docs ...composeDoc) []error {
	var errs []error
	secrets, configs := map[string]map[string]any{}, map[string]map[string]any{}
	devices := map[string][]string{}
	for _, d := range docs {
		maps.Copy(secrets, d.Secrets)
		maps.Copy(configs, d.Configs)
		for name, def := range d.Volumes {
			opts, _ := def["driver_opts"].(map[string]any)
			if device := text(opts["device"]); device != "" && device != "tmpfs" {
				devices[name] = append(devices[name], device)
			}
		}
		if d.Include != nil {
			errs = append(errs, fmt.Errorf("include: this check doesn't read included files"))
		}
	}
	for _, d := range docs {
		for _, name := range slices.Sorted(maps.Keys(d.Services)) {
			for _, err := range checkService(root, name, d.Services[name], secrets, configs, devices) {
				errs = append(errs, fmt.Errorf("%s %w", name, err))
			}
		}
	}
	return errs
}

func checkService(root, name string, svc map[string]any, secrets, configs map[string]map[string]any, devices map[string][]string) (errs []error) {
	refuse := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	allowed := privateKeyServices()[name]

	// These bring in settings that aren't in the service's own text.
	for _, key := range []string{"env_file", "extends", "volumes_from"} {
		if svc[key] != nil {
			refuse("uses %s, which this check doesn't read", key)
		}
	}
	for _, s := range scalars(svc) {
		if privatePEM.MatchString(s) {
			refuse("has a private key in its settings; it must be a mounted file")
		}
		// The value isn't in the file, so the name has to tell.
		if v := privateName.FindString(s); v != "" {
			refuse("names %s; a private key must be a mounted file", v)
		}
	}
	for k, v := range environment(svc["environment"]) {
		if k != privateFileVar {
			continue
		}
		pair := pairOfFile(v)
		if len(allowed) == 0 {
			refuse("sets %s", privateFileVar)
		} else if pair != "" && !slices.Contains(allowed, pair) {
			refuse("sets %s to the %s pair's file", privateFileVar, pair)
		}
	}

	file := func(source, target string) {
		for _, p := range []string{source, target} {
			if pair := pairOfFile(p); pair != "" && !slices.Contains(allowed, pair) {
				refuse("mounts the private key of the %s pair (%s)", pair, p)
				return
			}
		}
		if holdsPrivateKeys(root, source) {
			refuse("mounts %s, a folder that holds or may hold private keys", source)
		} else if m := keyFolder.FindStringSubmatch(path.Clean(filepath.ToSlash(source))); m != nil && !publicFile(m[1]) && (pairOfFile(m[1]) == "" || strings.Contains(m[1], "/")) {
			refuse("mounts %s from the key folder; only the public keys, the pepper and a service's own private key may be mounted from there", source)
		}
	}
	for _, m := range items(svc["volumes"]) {
		source, target, bind := volume(m)
		if !bind {
			for _, device := range devices[source] {
				if d := expand(device); d == "" {
					refuse("mounts a path that only the environment names (%s)", device)
				} else {
					file(d, target)
				}
			}
			continue
		}
		if source == "" {
			refuse("mounts a path that only the environment names (%v)", m)
			continue
		}
		file(source, target)
	}
	for kind, defs := range map[string]map[string]map[string]any{"secrets": secrets, "configs": configs} {
		for _, m := range items(svc[kind]) {
			ref, target := text(m), ""
			if long, ok := m.(map[string]any); ok {
				ref, target = text(long["source"]), text(long["target"])
			}
			def := defs[ref]
			// A name alone is also the file's name in the container.
			file(cmp.Or(expand(text(def["file"])), ref), cmp.Or(target, ref))
			if privatePEM.MatchString(text(def["content"])) || privateName.MatchString(text(def["content"])+" "+text(def["environment"])) ||
				pairOfFile(ref) != "" && def["environment"] != nil {
				refuse("gets a private key as text through %s %s; it must be a mounted file", kind, ref)
			}
		}
	}
	return errs
}

// volume returns a mount's source and target, and false if the source is a
// volume's name, or empty, and not a path on the host.
func volume(m any) (source, target string, bind bool) {
	if long, ok := m.(map[string]any); ok {
		if text(long["type"]) != "bind" {
			return text(long["source"]), text(long["target"]), false
		}
		return expand(text(long["source"])), expand(text(long["target"])), true
	}
	s := text(m)
	source, target, ok := strings.Cut(expand(s), ":")
	if !ok {
		return "", "", false // an anonymous volume
	}
	target, _, _ = strings.Cut(target, ":")
	named := regexp.MustCompile(`^[a-zA-Z0-9][\w.-]*$`).MatchString(source)
	return source, target, !named
}

// expand replaces ${X:-default} with its default and any other variable with
// nothing.
func expand(s string) string {
	return composeVar.ReplaceAllStringFunc(s, func(v string) string {
		if m := composeVar.FindStringSubmatch(v); m[1] == "-" {
			return m[2]
		}
		return ""
	})
}

func pairOfFile(p string) string {
	if m := privateFile.FindStringSubmatch(path.Base(filepath.ToSlash(p))); m != nil {
		return m[1]
	}
	return ""
}

// holdsPrivateKeys reports whether source is a folder that is, contains or may
// contain one with private keys.
func holdsPrivateKeys(root, source string) bool {
	if strings.HasPrefix(source, "~") || path.IsAbs(source) {
		// What is there on the host isn't known here, and a folder may have a dot in
		// its name, so only the secret store's own file names are accepted. In the key
		// folder, the caller tells.
		base := path.Base(source)
		return !publicFile(base) && pairOfFile(base) == "" && !keyFolder.MatchString(path.Clean(source))
	}
	p := path.Clean(source)
	if p == "." || p == ".." || strings.HasPrefix(p, "../") || p == keyDir || strings.HasPrefix(keyDir, p+"/") {
		return true
	}
	found := false
	_ = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(p)), func(f string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && f != filepath.Join(root, filepath.FromSlash(p)) && pairOfFile(f) != "" {
			found = true
			return fs.SkipAll
		}
		return nil // a path that doesn't exist holds nothing
	})
	return found
}

// publicFile reports whether name is a file of the key folder that isn't secret, or,
// the pepper, is nava-core's.
func publicFile(name string) bool {
	return slices.Contains([]string{"inbound-public.pem", "outbound-public.pem", "fingerprint-pepper"}, name)
}

func text(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func items(v any) []any {
	l, _ := v.([]any)
	return l
}

func environment(v any) map[string]string {
	out := map[string]string{}
	if m, ok := v.(map[string]any); ok {
		for k, v := range m {
			out[k] = text(v)
		}
	}
	for _, e := range items(v) {
		k, v, _ := strings.Cut(text(e), "=")
		out[k] = v
	}
	return out
}

// scalars returns every text in v, however deep, and every key.
func scalars(v any) (out []string) {
	switch v := v.(type) {
	case map[string]any:
		for k, e := range v {
			out = append(append(out, k), scalars(e)...)
		}
	case []any:
		for _, e := range v {
			out = append(out, scalars(e)...)
		}
	default:
		out = append(out, text(v))
	}
	return out
}

// stackFiles returns every compose file of the repository's stack: compose.yaml,
// the overlay beside it and those in this folder.
func stackFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, pattern := range []string{"../../compose*.yaml", "../../compose*.yml", "compose.*.yaml", "compose.*.yml"} {
		f, err := filepath.Glob(filepath.FromSlash(pattern))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f...)
	}
	if len(files) < 6 {
		t.Fatalf("found only the compose files %v", files)
	}
	return files
}

func TestPrivateKeyMounts(t *testing.T) {
	var docs []composeDoc
	services := map[string]bool{}
	for _, f := range stackFiles(t) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		d := parseComposeDoc(t, f, b)
		docs = append(docs, d)
		for name := range d.Services {
			services[name] = true
		}
	}
	for _, want := range []string{"nava-core", "nava-worker", "nava-secrets", "nava-worker-interptest"} {
		if !services[want] {
			t.Errorf("no service %s in the files read", want)
		}
	}
	for _, err := range checkKeyMounts("../..", docs...) {
		t.Errorf("%v (ADR-023 D3, D9)", err)
	}
}

// nava-core gets exactly the three files it needs, one by one and read-only.
func TestNavaCoreGetsPublicKeysOnly(t *testing.T) {
	b, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	core := parseComposeDoc(t, "compose.yaml", b).Services["nava-core"]
	var got []string
	for _, m := range items(core["volumes"]) {
		if s := text(m); strings.Contains(s, "secret-keys") || strings.Contains(s, "nava-secrets") {
			got = append(got, s)
		}
	}
	env := environment(core["environment"])
	var want []string
	for _, f := range []struct{ setting, file string }{
		{"NAVA_SECRETS_INBOUND_PUBLIC_FILE", "inbound-public.pem"},
		{"NAVA_SECRETS_OUTBOUND_PUBLIC_FILE", "outbound-public.pem"},
		{"NAVA_INBOUND_FINGERPRINT_PEPPER_FILE", "fingerprint-pepper"},
	} {
		in := "/run/nava-secrets/" + f.file
		want = append(want, "./"+keyDir+"/"+f.file+":"+in+":ro")
		if env[f.setting] != in {
			t.Errorf("%s = %q, want %q", f.setting, env[f.setting], in)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("nava-core mounts %q, want %q", got, want)
	}
}

func TestPrivateKeyMountsFixtures(t *testing.T) {
	const pem = "-----BEGIN NAVA SECRETS PRIVATE KEY-----"
	service := func(name, body string) string { return "services:\n  " + name + ":\n    " + body + "\n" }
	refused := map[string]struct {
		want  string
		files []string
	}{
		"the file on nava-core": {"nava-core mounts the private key of the inbound pair",
			[]string{service("nava-core", "volumes: [./deploy/compose/secret-keys/inbound-private.pem:/run/k.pem:ro]")}},
		"the inbound file on nava-worker": {"nava-worker mounts the private key of the inbound pair",
			[]string{service("nava-worker", "volumes: [./deploy/compose/secret-keys/inbound-private.pem:/run/k.pem:ro]")}},
		"the outbound file on nava-inbound": {"nava-inbound mounts the private key of the outbound pair",
			[]string{service("nava-inbound", "volumes: [./deploy/compose/secret-keys/outbound-private.pem:/run/k.pem:ro]")}},
		"the folder": {"nava-core mounts ./deploy/compose/secret-keys, a folder",
			[]string{service("nava-core", "volumes: [./deploy/compose/secret-keys:/run/nava-secrets:ro]")}},
		"the folder on a service that may have a file": {"nava-worker mounts ./deploy/compose/secret-keys/, a folder",
			[]string{service("nava-worker", "volumes: [./deploy/compose/secret-keys/:/run/nava-secrets:ro]")}},
		"a folder above it": {"nava-relay mounts ./deploy, a folder", []string{service("nava-relay", "volumes: [./deploy:/x]")}},
		"the repository":    {"nava-relay mounts ., a folder", []string{service("nava-relay", "volumes: [.:/src]")}},
		"a folder outside":  {"nava-relay mounts /srv/keys, a folder", []string{service("nava-relay", "volumes: [/srv/keys:/x]")}},
		"a key as a variable": {"nava-core has a private key in its settings",
			[]string{service("nava-core", `environment: {ANY_NAME: "`+pem+`\nabc"}`)}},
		"a key as a variable of a service that may have a file": {"nava-worker has a private key in its settings",
			[]string{service("nava-worker", `environment: ["ANY_NAME=`+pem+`"]`)}},
		"a key as a variable's default": {"nava-core has a private key in its settings",
			[]string{service("nava-core", `environment: {K: "${K:-`+pem+`}"}`)}},
		"the setting":           {"nava-core sets NAVA_SECRETS_PRIVATE_FILE", []string{service("nava-core", "environment: {NAVA_SECRETS_PRIVATE_FILE: /run/x}")}},
		"the setting in a list": {"nava-core sets NAVA_SECRETS_PRIVATE_FILE", []string{service("nava-core", "environment: [NAVA_SECRETS_PRIVATE_FILE]")}},
		"the setting with the other pair": {"nava-worker sets NAVA_SECRETS_PRIVATE_FILE to the inbound pair's file",
			[]string{service("nava-worker", "environment: {NAVA_SECRETS_PRIVATE_FILE: /run/nava-secrets/inbound-private.pem}")}},
		"the long form": {"nava-core mounts the private key of the outbound pair",
			[]string{service("nava-core", "volumes: [{type: bind, source: ./k/outbound-private.new.pem, target: /run/k.pem}]")}},
		"another name on the host": {"nava-core mounts the private key of the inbound pair",
			[]string{service("nava-core", "volumes: [./k/a.pem:/run/inbound-private.pem:ro]")}},
		"through a variable's default": {"nava-core mounts the private key of the inbound pair",
			[]string{service("nava-core", "volumes: ['${KEY:-./k/inbound-private.pem}:/run/k.pem:ro']")}},
		"a path from a variable alone": {"nava-core mounts a path that only the environment names",
			[]string{service("nava-core", "volumes: ['${KEY:?}:/run/k.pem:ro']")}},
		"in an overlay": {"nava-core mounts the private key of the inbound pair",
			[]string{service("nava-core", "image: x"), service("nava-core", "volumes: [./k/inbound-private.pem:/run/k.pem:ro]")}},
		"as a compose secret from another file": {"nava-core mounts the private key of the inbound pair",
			[]string{service("nava-core", "secrets: [k]"), "secrets: {k: {file: ./k/inbound-private.pem}}"}},
		"as a compose secret from the environment": {"nava-worker gets a private key as text through secrets outbound-private",
			[]string{service("nava-worker", "secrets: [outbound-private]") + "secrets: {outbound-private: {environment: K}}"}},
		"as a config's text": {"nava-worker gets a private key as text through configs k",
			[]string{service("nava-worker", "configs: [{source: k, target: /run/k}]") + `configs: {k: {content: "` + pem + `"}}`}},
		"a service this check doesn't know": {"nava-new mounts the private key of the outbound pair",
			[]string{service("nava-new", "volumes: [./k/outbound-private.pem:/run/k.pem:ro]")}},
		"an absolute folder with a dot in its name": {"nava-core mounts /etc/nava/keys.d, a folder",
			[]string{service("nava-core", "volumes: [/etc/nava/keys.d:/run/k:ro]")}},
		"the folder of a new key, before it exists": {"nava-core mounts ./deploy/compose/secret-keys/new from the key folder",
			[]string{service("nava-core", "volumes: [./deploy/compose/secret-keys/new:/run/k:ro]")}},
		"a file with both keys": {"nava-core mounts ./deploy/compose/secret-keys/new/both.pem from the key folder",
			[]string{service("nava-core", "volumes: [./deploy/compose/secret-keys/new/both.pem:/run/k.pem:ro]")}},
		"a file with both keys on a service that may have one": {"nava-worker mounts ./deploy/compose/secret-keys/new/both.pem from the key folder",
			[]string{service("nava-worker", "volumes: [./deploy/compose/secret-keys/new/both.pem:/run/k.pem:ro]")}},
		"the folder through a named volume": {"nava-core mounts ./deploy/compose/secret-keys, a folder",
			[]string{service("nava-core", "volumes: [keys:/run/k:ro]") + "volumes: {keys: {driver_opts: {type: none, o: bind, device: ./deploy/compose/secret-keys}}}"}},
		"the folder through a named volume in the long form": {"nava-core mounts /srv/nava/deploy/compose/secret-keys from the key folder",
			[]string{service("nava-core", "volumes: [{type: volume, source: keys, target: /run/k}]"), "volumes: {keys: {driver_opts: {type: none, o: bind, device: /srv/nava/deploy/compose/secret-keys}}}"}},
		"a named volume that only the environment places": {"nava-core mounts a path that only the environment names",
			[]string{service("nava-core", "volumes: [keys:/run/k:ro]") + "volumes: {keys: {driver_opts: {type: none, o: bind, device: '${KEYS:?}'}}}"}},
		"a named volume that an overlay hides": {"nava-core mounts ./deploy/compose/secret-keys, a folder",
			[]string{service("nava-core", "volumes: [keys:/run/k:ro]") + "volumes: {keys: {driver_opts: {device: ./deploy/compose/secret-keys}}}", "volumes: {keys: {}}"}},
		"a key from a variable": {"nava-core names INBOUND_PRIVATE_KEY",
			[]string{service("nava-core", "environment: {X: '${INBOUND_PRIVATE_KEY}'}")}},
		"a key as a variable of that name": {"nava-worker names OUTBOUND_PRIVATE_KEY",
			[]string{service("nava-worker", "environment: [OUTBOUND_PRIVATE_KEY]")}},
		"a compose secret from a variable of that name": {"nava-worker gets a private key as text through secrets k",
			[]string{service("nava-worker", "secrets: [k]") + "secrets: {k: {environment: OUTBOUND_PRIVATE_KEY}}"}},
		"env_file":     {"nava-core uses env_file", []string{service("nava-core", "env_file: .env")}},
		"extends":      {"nava-core uses extends", []string{service("nava-core", "extends: {service: nava-worker}")}},
		"volumes_from": {"nava-core uses volumes_from", []string{service("nava-core", "volumes_from: [nava-worker]")}},
		"include":      {"include:", []string{"include: [other.yaml]"}},
	}
	for name, tc := range refused {
		t.Run("refused: "+name, func(t *testing.T) {
			errs := checkKeyMounts("../..", parseAll(t, tc.files)...)
			if !slices.ContainsFunc(errs, func(err error) bool { return strings.HasPrefix(err.Error(), tc.want) }) {
				t.Errorf("got %v, want an error that starts with %q", errs, tc.want)
			}
		})
	}

	for name, file := range map[string]string{
		"nava-inbound with its file": service("nava-inbound", "volumes: [./deploy/compose/secret-keys/inbound-private.pem:/run/nava-secrets/inbound-private.pem:ro]\n    environment: {NAVA_SECRETS_PRIVATE_FILE: /run/nava-secrets/inbound-private.pem}"),
		"nava-worker with its file":  service("nava-worker", "volumes: [./deploy/compose/secret-keys/outbound-private.pem:/run/k.pem:ro]"),
		"nava-secrets with either":   service("nava-secrets", "volumes: [./k/inbound-private.pem:/run/a.pem:ro, ./k/outbound-private.pem:/run/b.pem:ro]"),
		"nava-core with public keys": service("nava-core", "volumes: [./deploy/compose/secret-keys/inbound-public.pem:/run/a.pem:ro]"),
		"a named volume":             service("postgres", "volumes: [pgdata:/var/lib/postgresql/data]"),
		"a tmpfs volume":             service("postgres", "volumes: [s:/run]") + "volumes: {s: {driver_opts: {type: tmpfs, device: tmpfs}}}",
		"a private key by its path":  service("nava-inbound", "volumes: [/etc/nava/inbound-private.pem:/run/k.pem:ro]"),
		"another folder":             service("temporal-server", "volumes: [./deploy/compose/temporal/config:/etc/temporal/config:ro]"),
		"another secret":             service("nava-core", "secrets: [other]") + "secrets: {other: {file: ./other.txt}}",
	} {
		t.Run("allowed: "+name, func(t *testing.T) {
			if errs := checkKeyMounts("../..", parseAll(t, []string{file})...); len(errs) > 0 {
				t.Errorf("refused: %v", errs)
			}
		})
	}
}

func parseAll(t *testing.T, files []string) (docs []composeDoc) {
	t.Helper()
	for _, f := range files {
		docs = append(docs, parseComposeDoc(t, "fixture", []byte(f)))
	}
	return docs
}

// A key can't be committed, or sent to an image build, by accident.
func TestSecretKeysStayOutOfGitAndImages(t *testing.T) {
	for _, f := range []string{"inbound-private.pem", "outbound-private.new.pem", "fingerprint-pepper"} {
		cmd := exec.CommandContext(t.Context(), "git", "check-ignore", "-q", "--no-index", keyDir+"/"+f)
		cmd.Dir = "../.."
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("git doesn't ignore %s/%s: %v %s", keyDir, f, err, out)
		}
	}
	b, err := os.ReadFile("../../.dockerignore")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(strings.Fields(string(b)), keyDir) {
		t.Errorf(".dockerignore lacks %s", keyDir)
	}
}
