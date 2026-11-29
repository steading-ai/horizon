// Command schemadump writes the schema a fresh migration produces to the
// file named by its argument, internal/store/schema.sql under `make
// generate`. It starts a throwaway PostgreSQL from the pinned image,
// applies the store's migrations to an empty database, and dumps it with
// the same pg_dump the database specs compare against, so the committed
// file is readable as the current definition of every table, view, and
// function (docs/adrs/007-following-the-wiki-where-skift-differs.md).
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/steading-ai/horizon/internal/testsupport"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: schemadump <output file>")
		os.Exit(2)
	}
	if err := run(context.Background(), os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "schemadump:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, out string) (err error) {
	pg, err := testsupport.Start(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, pg.Stop(ctx)) }()
	const name = "schema_dump"
	url, err := pg.CreateDatabase(ctx, name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, pg.DropDatabase(ctx, name)) }()
	if err := testsupport.MigrateHorizon(ctx, url); err != nil {
		return err
	}
	dump, err := testsupport.DumpSchema(ctx, url)
	if err != nil {
		return err
	}
	return os.WriteFile(out, []byte(dump), 0o644)
}
