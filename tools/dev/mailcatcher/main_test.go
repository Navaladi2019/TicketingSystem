package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/mail"
	"github.com/Navaladi2019/TicketingSystem/internal/mail/smtp"
)

// The product's own SMTP adapter delivers to the catcher, and the mail reads
// back as it was written.
func TestCatchesTheProductsMail(t *testing.T) {
	t.Parallel()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	b := &box{}
	go b.serve(l)
	s, err := smtp.New(smtp.Config{Addr: l.Addr().String(), TLS: smtp.TLSNone, From: "no-reply@portal.localhost"})
	if err != nil {
		t.Fatal(err)
	}
	body := "Your code:\n\n7KQ4M2XR\n\n.a line with a dot\n<script>B\u00fccher</script>\n"
	for i := range 2 {
		if err := s.Send(t.Context(), mail.Message{To: fmt.Sprintf("ana%d@acme.example", i), Subject: "Your code for B\u00fccher", Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(path string) string {
		w := httptest.NewRecorder()
		b.pages().ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s = %d", path, w.Code)
		}
		return w.Body.String()
	}
	var got []message
	if err := json.Unmarshal([]byte(get("/messages")), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].To != "ana1@acme.example" || got[1].To != "ana0@acme.example" || got[0].From != "no-reply@portal.localhost" ||
		got[0].Subject != "Your code for B\u00fccher" || got[0].Body != body {
		t.Errorf("messages = %+v", got)
	}
	if html := get("/"); !strings.Contains(html, "7KQ4M2XR") || strings.Contains(html, "<script>") {
		t.Errorf("page = %s, want the code and the text escaped", html)
	}
}

func TestKeepsTheLastMails(t *testing.T) {
	t.Parallel()
	b := &box{}
	for i := range keep + 5 {
		b.add(message{Subject: fmt.Sprint(i)})
	}
	if got := b.newest(); len(got) != keep || got[0].Subject != fmt.Sprint(keep+4) {
		t.Errorf("%d mails, newest %s", len(got), got[0].Subject)
	}
}

// What is not a whole mail is not kept.
func TestKeepsNoHalfMail(t *testing.T) {
	t.Parallel()
	b := &box{}
	talk := func(lines ...string) (replies []string) {
		client, server := net.Pipe()
		done := make(chan struct{})
		go func() { defer close(done); defer func() { _ = server.Close() }(); b.session(server) }()
		in := bufio.NewReader(client)
		read := func() {
			if l, err := in.ReadString('\n'); err == nil {
				replies = append(replies, l[:3])
			}
		}
		read()
		for _, l := range lines {
			_, _ = io.WriteString(client, l+"\r\n")
			read()
		}
		_ = client.Close()
		<-done
		return replies
	}
	got := talk("NOOP", "DATA", "MAIL FROM:<a@b.example>", "RCPT TO:<c@d.example>", "RSET", "DATA", "VRFY x", "QUIT")
	if want := "220 250 502 250 250 250 502 502 221"; strings.Join(got, " ") != want {
		t.Errorf("replies = %v, want %s", got, want)
	}
	for name, rest := range map[string]string{
		"cut off":  "Subject: x",
		"too long": strings.Repeat("x", maxMessage),
	} {
		if _, err := readData(bufio.NewReader(strings.NewReader(rest + "\r\n.x\r\n"))); err == nil {
			t.Errorf("%s: read as a whole mail", name)
		}
	}
	if n := len(b.newest()); n != 0 {
		t.Errorf("%d mails kept, want 0", n)
	}
}

func TestKeepsAMailWithoutHeadersAsItIs(t *testing.T) {
	t.Parallel()
	if m := parse("no headers here", "a@b.example", "c@d.example"); m.Body != "no headers here" || m.To != "c@d.example" {
		t.Errorf("parse = %+v", m)
	}
}
