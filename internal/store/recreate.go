package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// DatabaseName is the database a connection URL names.
func DatabaseName(databaseURL string) (string, error) {
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return "", fmt.Errorf("store: parse the database URL: %w", err)
	}
	return cfg.Database, nil
}

// RecreateDatabase drops the database a URL names, disconnecting anyone
// using it, and creates it empty. It connects to the server's postgres
// database to do so, since a database cannot drop itself.
func RecreateDatabase(ctx context.Context, databaseURL string) error {
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return fmt.Errorf("store: parse the database URL: %w", err)
	}
	name := cfg.Database
	cfg.Database = "postgres"
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("store: connect to the server's postgres database: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := conn.Exec(ctx, `DROP DATABASE IF EXISTS `+ident+` WITH (FORCE)`); err != nil {
		return fmt.Errorf("store: drop %s: %w", name, err)
	}
	if _, err := conn.Exec(ctx, `CREATE DATABASE `+ident); err != nil {
		return fmt.Errorf("store: create %s: %w", name, err)
	}
	return nil
}
