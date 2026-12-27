package idempotency_test

import (
	"bytes"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
)

func TestSetPepperRefusesAShortPepper(t *testing.T) {
	t.Parallel()
	for n, ok := range map[int]bool{0: false, 31: false, 32: true, 64: true} {
		if err := new(idempotency.Middleware).SetPepper(bytes.Repeat([]byte("p"), n)); (err == nil) != ok {
			t.Errorf("%d bytes: %v, want accepted = %v", n, err, ok)
		}
	}
}
