package server

import (
	"errors"
	"log/slog"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// failingMeterProvider is a no-op provider whose histogram named fail errors.
type failingMeterProvider struct {
	noop.MeterProvider
	fail string
}

func (p failingMeterProvider) Meter(name string, opts ...metric.MeterOption) metric.Meter {
	return failingMeter{Meter: p.MeterProvider.Meter(name, opts...), fail: p.fail}
}

type failingMeter struct {
	metric.Meter
	fail string
}

func (m failingMeter) Float64Histogram(name string, opts ...metric.Float64HistogramOption) (metric.Float64Histogram, error) {
	if name == m.fail {
		return nil, errors.New("histogram refused")
	}
	return m.Meter.Float64Histogram(name, opts...)
}

// A meter provider that refuses the data-filter histogram fails startup
// rather than running without the R-a watch.
func TestNewAPIFailsWhenDataFilterHistogramFails(t *testing.T) {
	tel := &telemetry.Telemetry{TracerProvider: tracenoop.NewTracerProvider(), MeterProvider: failingMeterProvider{fail: dataFilterMetric}}
	_, _, err := newAPI(slog.New(slog.DiscardHandler), tel, nil, nil, http.NewServeMux(), options{})
	if err == nil {
		t.Fatal("newAPI succeeded with a failing data-filter histogram")
	}
}

// ListRecords refuses before any SQL when there is no principal, and answers
// not implemented while the handlers have no pool, ACL or cursor codec.
func TestListRecordsEarlyRefusals(t *testing.T) {
	h := &handlers{}
	if _, err := h.ListRecords(t.Context(), api.ListRecordsRequestObject{Entity: "asset"}); !errors.Is(err, errNoPrincipal) {
		t.Errorf("no principal: %v, want errNoPrincipal", err)
	}
	ctx := identity.NewContext(t.Context(), identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser})
	if _, err := h.ListRecords(ctx, api.ListRecordsRequestObject{Entity: "asset"}); err == nil {
		t.Error("handlers without a pool served a list")
	}
}
