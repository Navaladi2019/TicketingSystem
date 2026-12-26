// Command spikeworker is the SP-0 worker process. The tests build it once per
// ADK pin, start it, kill it and use it to replay histories.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/jackc/pgx/v5/pgxpool"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/log"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/adkhost"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/loophost"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/rows"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/temporaltls"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// ReplayReport is what replay prints.
type ReplayReport struct {
	ADK          string
	Error        string
	Loads, Saves int64
}

func main() {
	if err := run(); err != nil {
		slog.Error("spikeworker", "err", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		host    = flag.String("host", "adk", "adk or loop")
		addr    = flag.String("addr", "", "Temporal address")
		pg      = flag.String("pg", "", "PostgreSQL URL")
		queue   = flag.String("queue", "", "nava.agent task queue")
		childQ  = flag.String("child-queue", "", "queue the parent starts children on; default -queue")
		parent  = flag.Bool("parent", true, "serve nava-tq as well")
		crash   = flag.String("crash", "", "exit the process at this point")
		noLatch = flag.Bool("no-latch", false, "show ADK swallowing a converter failure")
		certs   = flag.String("certs", "", "devcerts directory; connect as nava-worker over mTLS")
		slow    = flag.Duration("slow-store", 0, "delay every blob read and write")
		replay  = flag.String("replay", "", "replay this history file and print a report")
	)
	flag.BoolVar(&adkhost.Ungated, "ungated", false, "register the bare write tools, without the approval gate")
	flag.Parse()
	if *childQ == "" {
		*childQ = *queue
	}
	ctx := context.Background()
	lg := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	pool, err := pgxpool.New(ctx, *pg)
	if err != nil {
		return err
	}
	defer pool.Close()
	db := &rows.DB{Pool: pool, Slow: *slow}
	conv := claimcheck.New(db, func(reason string) { lg.Error("ALERT claim-check refused", "reason", reason) })
	// Blob reads and writes may take longer than the one-second deadlock detector.
	sdkConv := workflow.DataConverterWithoutDeadlockDetection(conv)
	guard, err := workerguard.New(lg, sdkmetric.NewMeterProvider())
	if err != nil {
		return err
	}
	crashAt := func(p string) {
		if p == *crash {
			lg.Info("crash", "at", p)
			os.Exit(3)
		}
	}
	adk := &adkhost.Activities{DB: db, Crash: crashAt}
	plugin, err := adkhost.Plugin(adk)
	if err != nil {
		return err
	}
	// The guard is unmodified; the claim-check interceptor sits inside it.
	chain := append(workerguard.WorkerOptions(worker.Options{}, guard).Interceptors,
		&claimcheck.Interceptor{C: conv, DisableLatch: *noLatch})
	props := []workflow.ContextPropagator{workerguard.Propagator{}, claimcheck.HeaderTenant{}}

	if *replay != "" {
		rp, err := worker.NewWorkflowReplayerWithOptions(worker.WorkflowReplayerOptions{
			DataConverter: sdkConv, FailureConverter: claimcheck.NewFailures(conv), ContextPropagators: props,
			Interceptors: chain, Plugins: []worker.Plugin{plugin},
		})
		if err != nil {
			return err
		}
		rp.RegisterWorkflowWithOptions(adkhost.Agent, workflow.RegisterOptions{Name: claimcheck.WorkflowType})
		if *host == "loop" {
			rp.RegisterWorkflowWithOptions(loophost.Loop, workflow.RegisterOptions{Name: loophost.WorkflowType})
		}
		b, err := os.ReadFile(*replay)
		if err != nil {
			return err
		}
		h := &historypb.History{}
		if err := protojson.Unmarshal(b, h); err != nil {
			return err
		}
		rep := ReplayReport{ADK: adkVersion()}
		// Without its own id a run replays as "ReplayId", which names no tenant.
		first := h.GetEvents()[0].GetWorkflowExecutionStartedEventAttributes()
		if err := rp.ReplayWorkflowHistoryWithOptions(log.NewStructuredLogger(lg), h, worker.ReplayWorkflowHistoryOptions{
			OriginalExecution: workflow.Execution{ID: first.GetWorkflowId(), RunID: first.GetOriginalExecutionRunId()},
		}); err != nil {
			rep.Error = err.Error()
		}
		rep.Loads, rep.Saves = db.Loads.Load(), db.Saves.Load()
		return json.NewEncoder(os.Stdout).Encode(rep)
	}

	tc := (*tls.Config)(nil)
	if *certs != "" {
		if tc, err = temporaltls.Load(config.TemporalTLS{
			CertFile: filepath.Join(*certs, "nava-worker.pem"), KeyFile: filepath.Join(*certs, "nava-worker.key"),
			CAFile: filepath.Join(*certs, "ca.pem"), ServerName: "localhost",
		}); err != nil {
			return err
		}
	}
	c, err := client.Dial(client.Options{
		ConnectionOptions: client.ConnectionOptions{TLS: tc},
		HostPort:          *addr, Namespace: "nava", Logger: log.NewStructuredLogger(lg), WorkerHeartbeatInterval: -1,
		DataConverter: sdkConv, FailureConverter: claimcheck.NewFailures(conv), ContextPropagators: props,
	})
	if err != nil {
		return err
	}
	defer c.Close()
	var ws []worker.Worker
	opts := func(p ...worker.Plugin) worker.Options {
		return worker.Options{Interceptors: append([]interceptor.WorkerInterceptor(nil), chain...), Plugins: p}
	}
	switch *host {
	case "adk":
		w := worker.New(c, *queue, opts(plugin))
		adkhost.Register(w, adk)
		ws = append(ws, w)
		if *parent {
			p := worker.New(c, "nava-tq", opts())
			adkhost.RegisterParent(p, db, lg, *childQ)
			ws = append(ws, p)
		}
	case "loop":
		w := worker.New(c, "nava-tq", opts())
		loophost.Register(w, &loophost.Activities{DB: db, Crash: crashAt})
		ws = append(ws, w)
	default:
		return errors.New("unknown host")
	}
	for _, w := range ws {
		if err := w.Start(); err != nil {
			return err
		}
	}
	_, _ = fmt.Fprintln(os.Stdout, "ready", adkVersion()) // the test waits for this line
	<-worker.InterruptCh()
	for _, w := range ws {
		w.Stop()
	}
	return nil
}

func adkVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, d := range info.Deps {
			if d.Path == "google.golang.org/adk/v2" {
				return d.Version
			}
		}
	}
	return "?"
}
