// Command fake-model serves the scripted fake model (internal/ai/model/fake)
// as an OpenAI-compatible server for the local stack and the acceptance kits.
// It has no authentication and must not run in production.
//
// Usage: fake-model [-addr 127.0.0.1:8089] [-script steps.json]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("fake-model", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "127.0.0.1:8089", "listen address")
	path := fs.String("script", "", "JSON script to load at start; PUT /fake/script replaces it")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: fake-model [-addr host:port] [-script steps.json]")
		return 2
	}
	if err := serve(ctx, *addr, *path, stderr); err != nil {
		fmt.Fprintln(stderr, "fake-model:", err)
		return 1
	}
	return 0
}

func serve(ctx context.Context, addr, path string, stderr io.Writer) error {
	var steps []fake.Step
	if path != "" {
		f, err := os.Open(path) //nolint:gosec // G304: the operator names the script file
		if err != nil {
			return err
		}
		steps, err = fake.ReadScript(f)
		_ = f.Close()
		if err != nil {
			return fmt.Errorf("script: %w", err)
		}
	}
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: fake.NewServer(steps...), ReadHeaderTimeout: 5 * time.Second}
	fmt.Fprintln(stderr, "fake-model: listening on", l.Addr())
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		grace, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		stopped <- srv.Shutdown(grace)
	}()
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return <-stopped
}
