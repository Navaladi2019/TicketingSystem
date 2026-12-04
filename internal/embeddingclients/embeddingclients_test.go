package embeddingclients

import (
	"errors"
	"strings"
	"testing"
)

func TestValidOrigin(t *testing.T) {
	long := "https://" + strings.Repeat("a", MaxOriginBytes) + ".example"
	for _, tc := range []struct {
		origin string
		dev    bool
		want   bool
	}{
		{"https://host.example.test", false, true},
		{"https://host.example.test:8443", false, true},
		{"https://localhost", false, true},
		{"http://localhost", true, true},
		{"http://localhost:3000", true, true},
		{"http://localhost:3000", false, false},
		{"http://host.example.test", true, false},
		{"http://127.0.0.1:3000", true, false},
		{"https://127.0.0.1", false, true},
		{"", false, false},
		{"*", false, false},
		{"https://*.example.test", false, false},
		{"https://host.example.test/", false, false},
		{"https://host.example.test/path", false, false},
		{"https://host.example.test?x=1", false, false},
		{"https://host.example.test#f", false, false},
		{"https://host.example.test:", false, false},
		{"https://host.example.test:0", false, false},
		{"https://host.example.test:070", false, false},
		{"https://host.example.test:65536", false, false},
		{"https://host.example.test:80a", false, false},
		{"https://Host.example.test", false, false},
		{"HTTPS://host.example.test", false, false},
		{"https://user@host.example.test", false, false},
		{"https://host.example.test ", false, false},
		{"ftp://host.example.test", false, false},
		{"//host.example.test", false, false},
		{"host.example.test", false, false},
		{"https://", false, false},
		{"https:host.example.test", false, false},
		{long, false, false},
	} {
		if got := ValidOrigin(tc.origin, tc.dev); got != tc.want {
			t.Errorf("ValidOrigin(%q, dev=%v) = %v, want %v", tc.origin, tc.dev, got, tc.want)
		}
	}
}

func TestValidState(t *testing.T) {
	for s, want := range map[string]bool{"enabled": true, "disabled": true, "": false, "paused": false, "Enabled": false} {
		if got := ValidState(s); got != want {
			t.Errorf("ValidState(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestPutAndReadRefuseAnUnnamedActor(t *testing.T) {
	if _, err := (Store{}).Put(t.Context(), nil, PutInput{}); !errors.Is(err, ErrNoActor) {
		t.Errorf("Put without a principal: %v, want ErrNoActor", err)
	}
	if _, err := (Store{}).Read(t.Context(), nil, "c", [16]byte{}); !errors.Is(err, ErrNoActor) {
		t.Errorf("Read without a principal: %v, want ErrNoActor", err)
	}
}
