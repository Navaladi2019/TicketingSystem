package oidc_test

import (
	"context"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/portal"
)

// E3-7: a visitor who leaves does not cancel the fetch others wait for.
func TestLeavingVisitorDoesNotCancel(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	release, arrived := make(chan struct{}), make(chan struct{}, 9)
	r.company.Before(settingsPath, func() { arrived <- struct{}{}; <-release })
	leaving, leave := context.WithCancel(t.Context())
	left := make(chan error, 1)
	go func() { _, err := r.SignInPage(leaving, r.c, portal.Attempt{}); left <- err }()
	<-arrived
	leave()
	<-left
	stayed := make(chan error, 1)
	go func() { _, err := r.SignInPage(t.Context(), r.c, portal.Attempt{}); stayed <- err }()
	time.Sleep(200 * time.Millisecond)
	close(release)
	if err := <-stayed; err != nil {
		t.Errorf("a visitor who waited: %v", err)
	}
}
