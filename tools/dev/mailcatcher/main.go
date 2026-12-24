// Command mailcatcher is the development stack's mail relay (ADR-017 D15): it
// takes every mail over SMTP, delivers none, and shows the last ones on a web
// page. GET / is the page, GET /messages the same as JSON, newest first. It
// keeps mails, codes included, in memory and asks for no login: never use it
// outside development.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"io"
	"log"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	netmail "net/mail"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	keep       = 200
	maxMessage = 1 << 20
	idle       = 30 * time.Second
)

func main() {
	smtpAddr := flag.String("smtp", ":1025", "SMTP listen address")
	httpAddr := flag.String("http", ":8025", "web page listen address")
	flag.Parse()
	l, err := net.Listen("tcp", *smtpAddr) //nolint:gosec,noctx // a development tool, on every interface of its container
	if err != nil {
		log.Fatal(err)
	}
	b := &box{}
	go b.serve(l)
	log.Printf("mailcatcher taking mail on %s, showing it on %s", *smtpAddr, *httpAddr)
	srv := &http.Server{Addr: *httpAddr, Handler: b.pages(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

type message struct {
	To      string    `json:"to"`
	From    string    `json:"from"`
	Subject string    `json:"subject"`
	Body    string    `json:"body"`
	At      time.Time `json:"at"`
}

// box holds the last mails, oldest first.
type box struct {
	mu   sync.Mutex
	list []message
}

func (b *box) add(m message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.list = append(b.list, m)
	b.list = b.list[max(0, len(b.list)-keep):]
}

func (b *box) newest() []message {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := append([]message{}, b.list...)
	slices.Reverse(out)
	return out
}

func (b *box) serve(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer func() { _ = c.Close() }()
			b.session(c)
		}()
	}
}

// session speaks the part of SMTP a mail client needs, on one connection.
func (b *box) session(c net.Conn) {
	in := bufio.NewReader(io.LimitReader(c, 10*maxMessage))
	say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
	var from string
	var to []string
	say("220 mailcatcher")
	for {
		_ = c.SetDeadline(time.Now().Add(idle))
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		verb := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(verb, "EHLO"), strings.HasPrefix(verb, "HELO"), verb == "NOOP":
			say("250 mailcatcher")
		case strings.HasPrefix(verb, "MAIL FROM:"):
			from, to = path(line), nil
			say("250 ok")
		case strings.HasPrefix(verb, "RCPT TO:"):
			to = append(to, path(line))
			say("250 ok")
		case verb == "RSET":
			from, to = "", nil
			say("250 ok")
		case verb == "DATA" && len(to) > 0:
			say("354 end with a dot")
			raw, err := readData(in)
			if err != nil {
				return
			}
			for _, a := range to {
				b.add(parse(raw, from, a))
			}
			from, to = "", nil
			say("250 taken")
		case verb == "QUIT":
			say("221 bye")
			return
		default:
			say("502 not here")
		}
	}
}

// path is the address between the angle brackets of a MAIL or RCPT line.
func path(line string) string {
	_, rest, _ := strings.Cut(line, "<")
	a, _, _ := strings.Cut(rest, ">")
	return a
}

func readData(in *bufio.Reader) (string, error) {
	var b strings.Builder
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return "", err
		}
		if line == ".\r\n" {
			return b.String(), nil
		}
		if b.Len()+len(line) > maxMessage {
			return "", fmt.Errorf("mail over %d bytes", maxMessage)
		}
		b.WriteString(strings.TrimPrefix(line, "."))
	}
}

func parse(raw, from, to string) message {
	m := message{From: from, To: to, Body: raw, At: time.Now().UTC()}
	parsed, err := netmail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		return m
	}
	m.Subject = parsed.Header.Get("Subject")
	if s, err := new(mime.WordDecoder).DecodeHeader(m.Subject); err == nil {
		m.Subject = s
	}
	body := parsed.Body
	if strings.EqualFold(parsed.Header.Get("Content-Transfer-Encoding"), "quoted-printable") {
		body = quotedprintable.NewReader(body)
	}
	if text, err := io.ReadAll(body); err == nil {
		m.Body = strings.ReplaceAll(string(text), "\r\n", "\n")
	}
	return m
}

const page = `<!doctype html><html lang="en"><meta charset="utf-8"><title>Mail catcher</title>
<style>body{font:16px system-ui;margin:2rem;max-width:50rem}article{border:1px solid;margin:1rem 0;padding:1rem}pre{white-space:pre-wrap}</style>
<h1>Mail catcher</h1>{{range .}}<article><b>{{.Subject}}</b><br>to {{.To}}, {{.At.Format "2006-01-02 15:04:05"}} UTC<pre>{{.Body}}</pre></article>{{else}}<p>No mail yet.</p>{{end}}</html>
`

func (b *box) pages() http.Handler {
	t := template.Must(template.New("page").Parse(page))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = t.Execute(w, b.newest())
	})
	mux.HandleFunc("GET /messages", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(b.newest())
	})
	return mux
}
