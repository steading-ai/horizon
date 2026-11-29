package store

import "github.com/jackc/pgx/v5"

// ErrNoRows is what a query that expects one row returns when there is
// none. The domain compares against it with errors.Is, since it may not
// import pgx.
var ErrNoRows = pgx.ErrNoRows
