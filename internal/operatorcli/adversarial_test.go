package operatorcli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Adversarial secret-handling tests (TICK-1477, security review). Each feeds
// the command a secret or hostile server text by a route an operator could
// meet, and asserts that the secret never reaches stdout or stderr.

const flagSecret = "HUNTER2-typed-secret"

func noFlagSecret(t *testing.T, r result) {
	t.Helper()
	if strings.Contains(r.stdout+r.stderr, flagSecret) {
		t.Errorf("a secret from the command line is in the output:\n%s%s", r.stdout, r.stderr)
	}
}

// A mistake on the command line does not print what was typed.
func TestAdversarialMistypedCommandKeepsSecrets(t *testing.T) {
	f := newFake(t)
	for name, args := range map[string][]string{
		"unknown command":       {"create", "--setting", "clientSecret=" + flagSecret},
		"unexpected argument":   createArgs(f, flagSecret),
		"bad flag syntax":       createArgs(f, "---password="+flagSecret),
		"bad boolean":           createArgs(f, "--verbose="+flagSecret),
		"unknown flag":          createArgs(f, "--password="+flagSecret),
		"joined short flag":     createArgs(f, "-p"+flagSecret),
		"secret in a URL":       createArgs(f, "--api-url", "https://op:"+flagSecret+"@x.test"),
		"setting without a key": createArgs(f, "--setting", flagSecret),
	} {
		t.Run(name, func(t *testing.T) {
			r := run(t, baseEnv(), nil, "", args...)
			noFlagSecret(t, r)
			if r.code != ExitUsage {
				t.Errorf("exit %d, want %d", r.code, ExitUsage)
			}
		})
	}
	assertNoCall(t, f)
}

// With no terminal, the missing-input message must not tell the operator to
// pass the client secret as a flag.
func TestAdversarialMissingSecretNeverSuggestsAFlag(t *testing.T) {
	f := newFake(t)
	env := baseEnv()
	delete(env, idpSecretEnv)
	r := run(t, env, nil, "", baseArgs(f)...)
	if r.code != ExitUsage {
		t.Fatalf("exit %d, want %d: %s", r.code, ExitUsage, r.stderr)
	}
	if strings.Contains(r.stderr, "--setting clientSecret") {
		t.Errorf("the message suggests a secret on the command line: %s", r.stderr)
	}
	if !strings.Contains(r.stderr, idpSecretEnv) {
		t.Errorf("the message does not name %s: %s", idpSecretEnv, r.stderr)
	}
}

// Every way a server can echo a secret in a problem body.
func TestAdversarialEchoedSecretIsHiddenWhole(t *testing.T) {
	split := testIdPSec[:8] + "\x00" + testIdPSec[8:]
	for name, title := range map[string]string{
		"across the cut":          strings.Repeat("x", 190) + testIdPSec,
		"split by a control byte": split,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
				problemJSON(w, http.StatusUnprocessableEntity, "invalid_idp_config", title)
			}
			r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--output", "json")...)
			if strings.Contains(r.stdout+r.stderr, testIdPSec[:8]) {
				t.Errorf("part of the client secret is in the output:\n%s%s", r.stdout, r.stderr)
			}
		})
	}
}

// Two secrets where one starts with the other: hiding the short one first
// must not leave the rest of the long one.
func TestAdversarialOverlappingSecrets(t *testing.T) {
	f := newFake(t)
	env := baseEnv()
	env[idpSecretEnv] = testPassword + "-TAIL9"
	f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		problemJSON(w, http.StatusUnprocessableEntity, "invalid_idp_config", "echo "+env[idpSecretEnv])
	}
	r := run(t, env, nil, "", baseArgs(f)...)
	if strings.Contains(r.stdout+r.stderr, "TAIL9") {
		t.Errorf("the rest of the longer secret is in the output:\n%s", r.stderr)
	}
}

// A success answer is server text too: no secret and no terminal escape.
func TestAdversarialSuccessAnswerIsCleaned(t *testing.T) {
	for _, output := range []string{"text", "json"} {
		t.Run(output, func(t *testing.T) {
			f := newFake(t)
			f.onboard = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(map[string]string{"tenant_id": "\x1b]0;x\x07" + testToken, "state": testIdPSec})
			}
			r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--output", output)...)
			noSecrets(t, r)
			if strings.ContainsRune(r.stdout, 0x1b) {
				t.Errorf("a terminal escape from the server is in the output: %q", r.stdout)
			}
		})
	}
}

// Settings that hold a credential under another name are refused as flags.
func TestAdversarialOtherCredentialSettings(t *testing.T) {
	f := newFake(t)
	for _, k := range []string{"CLIENTSECRET", "client_secret", "x-password", "accessToken"} {
		r := run(t, baseEnv(), nil, "", append(baseArgs(f), "--setting", k+"="+flagSecret)...)
		noFlagSecret(t, r)
		if r.code != ExitUsage {
			t.Errorf("%s: exit %d, want %d", k, r.code, ExitUsage)
		}
	}
	assertNoCall(t, f)
}

// A credential with a line break in it (a file with CRLF, say) is refused by
// the HTTP client; the error must not repeat it.
func TestAdversarialTokenWithLineBreak(t *testing.T) {
	f := newFake(t)
	env := baseEnv()
	env[tokenEnv] = testToken + "\r\nX-Evil: 1"
	r := run(t, env, nil, "", append(baseArgs(f), "--verbose")...)
	noSecrets(t, r)
	if strings.Contains(r.stderr, testToken) || r.code == ExitOK {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}
