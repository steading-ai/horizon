// Package admin operates a deployment's database directly: migrating it,
// reporting its schema's status, and opening it for the server. It is the
// one package besides the domain that reaches the store, and nothing here
// is an RPC (docs/architecture.md §3).
package admin

import (
	"context"

	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/store/migrations"
)

// SchemaFloorError refuses a database migrated by a newer horizon past what
// this build can serve; it names the floor and this build's newest
// migration.
type SchemaFloorError = migrations.SchemaFloorError

// SchemaBehindError refuses a database not yet migrated to this build's
// schema, saying how to migrate it.
type SchemaBehindError = migrations.SchemaBehindError

// Migrate brings the database at databaseURL up to this build's schema and
// reports what that took. It refuses, before applying anything, a database
// whose compatibility floor is above this build's newest migration.
func Migrate(ctx context.Context, databaseURL string) (migrations.Report, error) {
	return migrations.Apply(ctx, databaseURL)
}

// Trouble names why reaching or reading a database failed, and what to do,
// without anything of its URL.
func Trouble(err error) (reason, fix string) { return migrations.Trouble(err) }

// Status reads where the database's schema stands against this build,
// without changing it.
func Status(ctx context.Context, databaseURL string) (migrations.Status, error) {
	return migrations.Inspect(ctx, databaseURL)
}

// OpenServable opens the database for a server, refusing one this build
// cannot serve: its floor is above this build's newest migration, with a
// [*migrations.SchemaFloorError] naming both, or it has not been migrated
// to this build's schema, with a [*migrations.SchemaBehindError].
func OpenServable(ctx context.Context, databaseURL string) (*store.Store, error) {
	status, err := migrations.Inspect(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	if err := status.Check(); err != nil {
		return nil, err
	}
	return store.Open(ctx, databaseURL)
}

// Open opens the database for a server without checking its schema, which
// the server checks once the database answers and reports through its
// readiness. A command that acts once and exits uses [OpenServable].
func Open(ctx context.Context, databaseURL string) (*store.Store, error) {
	return store.Open(ctx, databaseURL)
}
