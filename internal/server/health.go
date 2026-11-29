package server

import (
	"context"
	"encoding/json"
	"net/http"

	"connectrpc.com/connect/v2"
)

// Health is the body of the health check.
type Health struct {
	// Status is "ok" when the server can do work, "draining" once shutdown
	// has begun, and "degraded" when the database does not answer or its
	// schema is not current.
	Status string `json:"status"`
	// Database is "ok" or why the server is not ready, in words that name
	// nothing an operator keeps private.
	Database string `json:"database"`
}

// health answers GET /healthz with the server's readiness now, not at
// startup. The HTTP status is 200 only when the service can take work.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	h := Health{Status: "ok", Database: "ok"}
	code := http.StatusOK

	ctx, cancel := context.WithTimeout(r.Context(), healthTimeout)
	defer cancel()
	if err := s.cfg.Ready(ctx); err != nil {
		h.Database, h.Status, code = err.Error(), "degraded", http.StatusServiceUnavailable
	} else if s.db != nil {
		if err := s.db.Ping(ctx); err != nil {
			// The cause can name the database; it goes to the log only.
			s.log.Warn("health: database does not answer", "err", err)
			h.Database, h.Status, code = "the database does not answer", "degraded", http.StatusServiceUnavailable
		}
	}

	select {
	case <-Draining(r.Context()):
		h.Status, code = "draining", http.StatusServiceUnavailable
	default:
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(h); err != nil {
		s.log.Warn("write health response", "err", err)
	}
}

// readiness refuses every call while the server is not ready, so nothing
// runs against a database whose schema this build does not expect.
func newReadiness(ready func(context.Context) error) connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			if err := ready(ctx); err != nil {
				return unavailable(err)
			}
			return next(ctx, spec, stream)
		}
	}
}
