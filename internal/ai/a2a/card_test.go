package a2a_test

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/a2a"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/external"
)

func TestFetchCard(t *testing.T) {
	t.Parallel()
	const v1 = `{"name":"agent","capabilities":{"pushNotifications":true},"supportedInterfaces":[{"url":"https://agent.example.com","protocolBinding":"HTTP+JSON","protocolVersion":"1.0"}]}`
	var changed atomic.Bool
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != cardPath && r.URL.Path != "/custom/card.json" {
			http.NotFound(w, r)
			return
		}
		body := v1
		if changed.Load() {
			body = strings.Replace(v1, "agent.example.com", "other.example.com", 1)
		}
		_, _ = io.WriteString(w, body)
	})
	a, _ := local(t, a2a.Config{})
	var first [32]byte
	for _, base := range []string{url, url + "/", url + "/custom/card.json"} {
		card, sum, err := a.FetchCard(t.Context(), base)
		if err != nil {
			t.Fatalf("%s: %v", base, err)
		}
		if string(card.Raw) != v1 || !card.PushNotifications || card.URL != "https://agent.example.com" || sum != sha256.Sum256([]byte(v1)) {
			t.Errorf("%s: card = %s, push %v, url %s, sum %x", base, card.Raw, card.PushNotifications, card.URL, sum)
		}
		first = sum
	}
	changed.Store(true)
	if _, sum, err := a.FetchCard(t.Context(), url); err != nil || sum == first {
		t.Errorf("a changed card has the hash %x, error %v", sum, err)
	}
}

func TestCardRefused(t *testing.T) {
	t.Parallel()
	const ok = "https://agent.example.com"
	for name, tc := range map[string]struct {
		card string
		want external.Code
	}{
		"not json":         {"<html>", external.CodeInvalidCard},
		"no interface":     {`{"name":"agent"}`, external.CodeInvalidCard},
		"null interface":   {`{"supportedInterfaces":[null]}`, external.CodeInvalidCard},
		"other binding":    {cardJSON(ok, "JSONRPC", "1.0"), external.CodeInvalidCard},
		"major 0":          {cardJSON(ok, restBound, "0.3"), external.CodeVersion},
		"major 2":          {cardJSON(ok, restBound, "2.0"), external.CodeVersion},
		"major 10":         {cardJSON(ok, restBound, "10.0"), external.CodeVersion},
		"broken version":   {cardJSON(ok, restBound, "1.x"), external.CodeVersion},
		"no version":       {cardJSON(ok, restBound, ""), external.CodeVersion},
		"file url":         {cardJSON("file:///etc/passwd", restBound, "1.0"), external.CodeEndpointRefused},
		"url with a login": {cardJSON("https://u:p@agent.example.com", restBound, "1.0"), external.CodeEndpointRefused},
		"url with a query": {cardJSON(ok+"?key=1", restBound, "1.0"), external.CodeEndpointRefused},
		"relative url":     {cardJSON("/a2a", restBound, "1.0"), external.CodeEndpointRefused},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, _ := local(t, a2a.Config{})
			_, _, err := a.FetchCard(t.Context(), answer(t, http.StatusOK, tc.card))
			wantCode(t, err, tc.want)
			// The pinned card is checked again on every call.
			_, err = a.Get(t.Context(), &external.Card{Raw: json.RawMessage(tc.card)}, "t-1")
			wantCode(t, err, tc.want)
		})
	}
	a, _ := local(t, a2a.Config{})
	_, err := a.Get(t.Context(), nil, "t-1")
	wantCode(t, err, external.CodeInvalidCard)
}

// A card may offer several interfaces: the first we can speak is used, and a
// minor version we do not know is still major 1.
func TestInterfaceChoice(t *testing.T) {
	t.Parallel()
	var version string
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		version = r.Header.Get("A2A-Version")
		_, _ = io.WriteString(w, `{"id":"t-1","contextId":"c","status":{"state":"TASK_STATE_WORKING"}}`)
	})
	raw := `{"supportedInterfaces":[
		{"url":"http://127.0.0.1:1","protocolBinding":"JSONRPC","protocolVersion":"1.0"},
		{"url":"http://127.0.0.1:1","protocolBinding":"HTTP+JSON","protocolVersion":"0.3"},
		{"url":"` + url + `","protocolBinding":"HTTP+JSON","protocolVersion":"1.4"}]}`
	a, _ := local(t, a2a.Config{})
	must[external.Snapshot](t)(a.Get(t.Context(), &external.Card{Raw: json.RawMessage(raw)}, "t-1"))
	if version != "1.0" {
		t.Errorf("A2A-Version = %q, want the pinned 1.0", version)
	}
}
