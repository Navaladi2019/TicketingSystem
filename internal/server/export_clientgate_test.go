package server

import "github.com/Navaladi2019/TicketingSystem/internal/platform/clientgate"

// WithClientStore replaces the client gate's PostgreSQL lookup, for tests.
func WithClientStore(s clientgate.Store) Option { return func(o *options) { o.clientStore = s } }
