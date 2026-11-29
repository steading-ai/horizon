// Package domain holds horizon's rules and use cases. It speaks the
// contract's own vocabulary, the horizon.v1 messages, and reaches
// PostgreSQL only through the store, which knows how to write but never
// decides what (docs/architecture.md §3).
package domain

import (
	"context"
	"sync"

	"github.com/steading-ai/horizon/internal/store"
)

// Service is the domain over one instance's store.
type Service struct {
	store *store.Store
	build string
	// instanceID is the instance's ULID, read once.
	instanceID string
	instanceMu sync.Mutex
}

// New returns the domain over s, reporting build as the server's version.
func New(s *store.Store, build string) *Service {
	return &Service{store: s, build: build}
}

// Ping reports whether the database answers.
func (s *Service) Ping(ctx context.Context) error {
	return s.store.Ping(ctx)
}

// Pinger answers whether the database is reachable.
type Pinger interface {
	Ping(context.Context) error
}
