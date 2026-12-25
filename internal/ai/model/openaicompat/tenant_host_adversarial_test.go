package openaicompat_test

import (
	"fmt"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/openaicompat"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// A tenant types its model's URL as well as its name, so the host may be a
// pasted key too. Neither an exported span nor a metric label may hold it.
// The port is refused before any lookup, so the test sends no traffic.
func TestTenantHostNotInTelemetry(t *testing.T) {
	t.Parallel()
	const host = "sk-ant-api03-pasted-key"
	spans := tracetest.NewInMemoryExporter()
	tel, err := telemetry.New(t.Context(), config.Telemetry{}, telemetry.WithSpanExporter(spans), telemetry.WithSampler(sdktrace.AlwaysSample()))
	if err != nil {
		t.Fatal(err)
	}
	a, err := openaicompat.New(tel)
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.Chat(t.Context(), request(model.OriginTenant, "https://"+host+":5432/v1"))
	wantCode(t, err, model.CodeBadRequest)

	for _, s := range spans.GetSpans() {
		if strings.Contains(fmt.Sprintf("%+v", s), host) {
			t.Errorf("span %q holds the tenant's host: %v", s.Name, s.Attributes)
		}
	}
	families, err := tel.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range families {
		if strings.Contains(f.String(), host) {
			t.Errorf("metric %s has the tenant's host in a label", f.GetName())
		}
	}
}
