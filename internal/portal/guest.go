package portal

import (
	"errors"
	"net/http"
	"net/netip"
	"time"

	"github.com/google/uuid"
)

type lookupLimits struct{}

func newLookupLimits(func() time.Time) *lookupLimits { return &lookupLimits{} }

func (*lookupLimits) take(netip.Prefix, uuid.UUID) (func(), error) { return func() {}, nil }

var errStub = errors.New("portal: not written yet")

func (h *handler) StartPortalGuest(w http.ResponseWriter, r *http.Request) { h.fail(w, r, errStub) }

func (h *handler) LookUpPortalGuest(w http.ResponseWriter, r *http.Request) { h.fail(w, r, errStub) }
