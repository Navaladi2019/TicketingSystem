package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestFind(t *testing.T) {
	bad := []string{
		"-d grant_type=password -d client_id=nava-web",
		"-d client_id=nava-web \\n -d grant_type=password",
		"body:form-urlencoded {\n  grant_type: password\n  client_id: nava-web\n}",
		`{ grant_type: 'password', client_id: 'nava-web' }`,
		`url.Values{"grant_type": {"password"}, "client_id": {"nava-web"}}`,
		`form=[("grant_type", "password"), ("client_id", "nava-web")]`,
	}
	for _, s := range bad {
		if len(find(s)) != 1 {
			t.Errorf("not reported: %q", s)
		}
	}
	for _, s := range []string{
		"", "grant_type=password client_id=nava-test", "grant_type=authorization_code client_id=nava-web",
		"client_id=nava-web\n\n\n\n\ngrant_type=password",
	} {
		if got := find(s); len(got) != 0 {
			t.Errorf("reported %v: %q", got, s)
		}
	}
}

func TestCheckSkipsEvidenceAndUnreadableFiles(t *testing.T) {
	const hit = "grant_type=password client_id=nava-web"
	read := func(f string) ([]byte, error) {
		switch f {
		case "gone":
			return nil, errors.New("gone")
		case "bin":
			return []byte(hit + "\x00"), nil
		}
		return []byte(hit), nil
	}
	var out bytes.Buffer
	n := check([]string{"", "gone", "bin", "docs/acceptance/S1/evidence/a.txt", "docs/adr/a.md", "kit.sh"}, read, &out)
	if n != 1 || !strings.HasPrefix(out.String(), "kit.sh:1:") {
		t.Errorf("n = %d, out = %q", n, out.String())
	}
}
