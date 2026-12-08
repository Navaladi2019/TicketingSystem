package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/db"
)

// edgeSeries is one phase's observations of the data-filter histogram.
type edgeSeries struct {
	count  uint64
	sum    float64
	rowACL string
}

// edgeHarness serves one request through withListEdge -> auth (sleeps auth,
// then markAuthed) -> handler, and returns the histogram by phase. The handler
// marks the list watched (when watch), adds one acquire of acquire, then
// sleeps write before it writes the body.
func edgeHarness(t *testing.T, watch bool, auth, write, acquire time.Duration) map[string]edgeSeries {
	t.Helper()
	got := edgeHarnessOf(t, watch, false, auth, write, acquire)
	if n := len(got[noDataFilterMetric]); n != 0 {
		t.Errorf("a data-filter list recorded %d phases of %s", n, noDataFilterMetric)
	}
	return got[dataFilterMetric]
}

// edgeHarnessOf is edgeHarness with the list's kind chosen (noFilter: a list
// with no filter at all, TICK-1310), returning both histograms by name, then
// phase.
func edgeHarnessOf(t *testing.T, watch, noFilter bool, auth, write, acquire time.Duration) map[string]map[string]edgeSeries {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = mp.Shutdown(t.Context()) })
	hist, err := newDataFilterHistogram(mp)
	if err != nil {
		t.Fatal(err)
	}
	noHist, err := newNoDataFilterHistogram(mp)
	if err != nil {
		t.Fatal(err)
	}
	h := &handlers{listDataFilter: hist, listNoDataFilter: noHist}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e := listEdgeOf(r.Context())
		if e == nil {
			t.Fatal("no list edge in the handler's context")
		}
		if acquire > 0 {
			e.acquire.Add(acquire)
		}
		if watch {
			e.handled(true, noFilter)
		}
		time.Sleep(write)
		_, _ = w.Write([]byte(`{"items":[]}`))
	})
	authStage := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(auth)
			next.ServeHTTP(w, r)
		})
	}
	srv := h.withListEdge(authStage(markAuthed(handler)))
	srv.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/records/incident", nil))

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]edgeSeries{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != dataFilterMetric && m.Name != noDataFilterMetric {
				continue
			}
			for _, dp := range m.Data.(metricdata.Histogram[float64]).DataPoints {
				phase, _ := dp.Attributes.Value("phase")
				acl, _ := dp.Attributes.Value("row_acl")
				if out[m.Name] == nil {
					out[m.Name] = map[string]edgeSeries{}
				}
				out[m.Name][phase.AsString()] = edgeSeries{count: dp.Count, sum: dp.Sum, rowACL: acl.AsString()}
			}
		}
	}
	return out
}

// TICK-1310: a list with no filter is timed at its edge into its own
// histogram, never into the data-filter one the R-a alert reads.
func TestListEdgeNoDataFilter(t *testing.T) {
	got := edgeHarnessOf(t, true, true, time.Millisecond, time.Millisecond, time.Millisecond)
	if n := len(got[dataFilterMetric]); n != 0 {
		t.Errorf("a list with no filter recorded %d phases of %s", n, dataFilterMetric)
	}
	for _, phase := range []string{phaseServe, phaseAuth, phaseWrite, phaseAcquire} {
		if s := got[noDataFilterMetric][phase]; s.count != 1 || s.rowACL != "true" {
			t.Errorf("phase %q: %d observations, row_acl %q; want 1, true", phase, s.count, s.rowACL)
		}
	}
}

// TICK-1306: a watched list is also timed at its edge. serve is the whole
// handler chain, auth the part before authentication finished, write the part
// after the list handler returned (encoding and writing the body), acquire the
// summed pool-acquire wait. Each is one observation with the list's row_acl.
func TestListEdgePhases(t *testing.T) {
	const auth, write, acquire = 6 * time.Millisecond, 9 * time.Millisecond, 4 * time.Millisecond
	got := edgeHarness(t, true, auth, write, acquire)
	for _, phase := range []string{phaseServe, phaseAuth, phaseWrite, phaseAcquire} {
		s, ok := got[phase]
		if !ok {
			t.Errorf("no %q observation", phase)
			continue
		}
		if s.count != 1 || s.rowACL != "true" {
			t.Errorf("phase %q: %d observations, row_acl %q; want 1, true", phase, s.count, s.rowACL)
		}
	}
	at := func(phase string) time.Duration { return time.Duration(got[phase].sum * float64(time.Second)) }
	if d := at(phaseAuth); d < auth || d >= auth+write {
		t.Errorf("auth %v, want at least %v and less than %v", d, auth, auth+write)
	}
	if d := at(phaseWrite); d < write || d >= write+auth {
		t.Errorf("write %v, want at least %v and less than %v", d, write, write+auth)
	}
	if d := at(phaseAcquire); d != acquire {
		t.Errorf("acquire %v, want %v", d, acquire)
	}
	if d := at(phaseServe); d < auth+write {
		t.Errorf("serve %v, want at least auth + write = %v", d, auth+write)
	}
	// The edge never records request, page or count: the handler does.
	for _, phase := range []string{phaseRequest, phasePage, phaseCount} {
		if _, ok := got[phase]; ok {
			t.Errorf("the edge recorded %q", phase)
		}
	}
}

// A list that never reached its query (or any other route) is not watched:
// the edge records nothing, as the handler's request phase does not.
func TestListEdgeUnwatched(t *testing.T) {
	if got := edgeHarness(t, false, time.Millisecond, time.Millisecond, time.Millisecond); len(got) != 0 {
		t.Errorf("unwatched request recorded %v", got)
	}
}

// No acquire in the request: no acquire observation (a zero would pull the
// phase's quantiles down for pools that are not timed).
func TestListEdgeNoAcquire(t *testing.T) {
	got := edgeHarness(t, true, 0, 0, 0)
	if _, ok := got[phaseAcquire]; ok {
		t.Error("acquire observed for a request with no pool acquire")
	}
	if _, ok := got[phaseServe]; !ok {
		t.Error("no serve observation")
	}
}

// The edge's AcquireWait is the one the pool tracer feeds: it is in the
// request's context.
func TestListEdgeContextCarriesAcquireWait(t *testing.T) {
	h := &handlers{}
	var seen bool
	h.withListEdge(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		e := listEdgeOf(r.Context())
		seen = e != nil && db.AcquireWaitOf(r.Context()) == &e.acquire
	})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
	if !seen {
		t.Error("the request context does not carry the edge's AcquireWait")
	}
}
