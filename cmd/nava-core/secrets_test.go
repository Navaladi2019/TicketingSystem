package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
)

const (
	inboundKey  = "NAVA_SECRETS_INBOUND_PUBLIC_FILE"
	outboundKey = "NAVA_SECRETS_OUTBOUND_PUBLIC_FILE"
	pepperKey   = "NAVA_INBOUND_FINGERPRINT_PEPPER_FILE"
)

// writeFile returns the path of a new file with this content.
func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// publicFile returns the path and id of a new public key of pair.
func publicFile(t *testing.T, pair secret.Pair) (path, kekID string) {
	t.Helper()
	pub, _, id, err := open.GenerateKey(pair)
	if err != nil {
		t.Fatal(err)
	}
	return writeFile(t, string(pub)), id
}

// sealingKeys starts nava-core with env, and returns the pair and key id of
// every line of the gauge that is 1.
func sealingKeys(t *testing.T, env map[string]string) []string {
	t.Helper()
	public, admin := freeAddrs(t)
	env["NAVA_HTTP_ADDR"], env["NAVA_ADMIN_ADDR"] = public, admin
	ctx, cancel := context.WithCancel(t.Context())
	var out syncBuffer
	done := make(chan error, 1)
	go func() { done <- runWith(env)(ctx, &out) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("run: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Error("run did not return after cancel")
		}
	}()

	url := "http://" + admin + "/metrics"
	if code, body := getBody(t, url); code != http.StatusOK { // waits for the listener
		t.Fatalf("/metrics = %d: %s", code, body)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/metrics = %d: %s", resp.StatusCode, body)
	}
	var keys []string
	for _, m := range regexp.MustCompile(`(?m)^nava_secrets_sealing_key\{(.*)\} 1$`).FindAllStringSubmatch(string(body), -1) {
		pair := regexp.MustCompile(`\bpair="([^"]*)"`).FindStringSubmatch(m[1])
		id := regexp.MustCompile(`\bkek_id="([^"]*)"`).FindStringSubmatch(m[1])
		if pair == nil || id == nil {
			t.Fatalf("a line without pair or kek_id: %s", m[0])
		}
		keys = append(keys, pair[1]+" "+id[1])
	}
	slices.Sort(keys)
	return keys
}

// CI-K8: nava-core starts without the files, and the gauge has one line for
// each key it loaded.
func TestRunStartsWithOrWithoutTheSecretFiles(t *testing.T) {
	in, inID := publicFile(t, secret.PairInbound)
	out, outID := publicFile(t, secret.PairOutbound)
	pepper := writeFile(t, strings.Repeat("p", 32)+"\n")
	for name, tc := range map[string]struct {
		env  map[string]string
		want []string
	}{
		"none":         {map[string]string{}, nil},
		"set to empty": {map[string]string{inboundKey: "", outboundKey: "", pepperKey: ""}, nil},
		"inbound only": {map[string]string{inboundKey: in}, []string{"inbound " + inID}},
		"all":          {map[string]string{inboundKey: in, outboundKey: out, pepperKey: pepper}, []string{"inbound " + inID, "outbound " + outID}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := sealingKeys(t, tc.env); !slices.Equal(got, tc.want) {
				t.Errorf("sealing keys %q, want %q", got, tc.want)
			}
		})
	}
}

// CI-K8: a file that is set but unusable stops nava-core, with an error that
// names the setting and shows nothing of the content.
func TestRunRefusesUnusableSecretFiles(t *testing.T) {
	in, _ := publicFile(t, secret.PairInbound)
	out, _ := publicFile(t, secret.PairOutbound)
	missing := filepath.Join(t.TempDir(), "missing")
	const content = "do-not-show"
	for name, tc := range map[string]struct{ key, path string }{
		"inbound unreadable":          {inboundKey, missing},
		"inbound malformed":           {inboundKey, writeFile(t, content)},
		"inbound wrong pair":          {inboundKey, out},
		"outbound unreadable":         {outboundKey, missing},
		"outbound malformed":          {outboundKey, writeFile(t, content)},
		"outbound wrong pair":         {outboundKey, in},
		"pepper unreadable":           {pepperKey, missing},
		"pepper empty":                {pepperKey, writeFile(t, "")},
		"pepper too short":            {pepperKey, writeFile(t, content+strings.Repeat("p", 31-len(content))+"\n")},
		"pepper padded with newlines": {pepperKey, writeFile(t, content+strings.Repeat("p", 30-len(content))+"\n\n")},
	} {
		public, admin := freeAddrs(t)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second) // a run that starts ends here, with no error
		var log syncBuffer
		err := runWith(map[string]string{"NAVA_HTTP_ADDR": public, "NAVA_ADMIN_ADDR": admin, tc.key: tc.path})(ctx, &log)
		cancel()
		if err == nil || !strings.Contains(err.Error(), tc.key) {
			t.Errorf("%s: run = %v, want an error naming %s", name, err, tc.key)
			continue
		}
		if strings.Contains(err.Error()+log.String(), content) {
			t.Errorf("%s: the error shows the file's content: %v", name, err)
		}
		assertClosed(t, "public", public)
		assertClosed(t, "admin", admin)
	}
}

func TestReadPepperTrimsOneNewline(t *testing.T) {
	t.Parallel()
	p := strings.Repeat("p", 32)
	for content, want := range map[string]string{p: p, p + "\n": p, p + "\n\n": p + "\n", " " + p: " " + p} {
		got, err := readPepper(writeFile(t, content))
		if err != nil || string(got) != want {
			t.Errorf("%q: %q, %v; want %q", content, got, err, want)
		}
	}
}
