package admin

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/store/migrations"
)

// ErrNotDemo is demo-reset refusing a database not named for the demo.
var ErrNotDemo = errors.New("admin: demo-reset acts only on a database named for the demo")

// DemoSuffix ends the name of every database demo-reset may touch.
const DemoSuffix = "_demo"

// DemoReset drops and recreates the database a URL names, then migrates it,
// leaving it empty for horizon demo seed. It acts only on a database whose
// name ends in _demo (docs/adrs/009-demo-data-through-the-public-api.md),
// so it can never be pointed at real data by mistake.
func DemoReset(ctx context.Context, databaseURL string) (migrations.Report, error) {
	name, err := store.DatabaseName(databaseURL)
	if err != nil {
		return migrations.Report{}, err
	}
	// The name must be the URL's own, not a default the driver fills in.
	if !namesDatabase(databaseURL, name) {
		return migrations.Report{}, fmt.Errorf("%w: %q does not name its database explicitly", ErrNotDemo, redact(databaseURL))
	}
	if !strings.HasSuffix(name, DemoSuffix) || name == DemoSuffix {
		return migrations.Report{}, fmt.Errorf("%w, ending in %s; %q is not", ErrNotDemo, DemoSuffix, name)
	}
	if err := store.RecreateDatabase(ctx, databaseURL); err != nil {
		return migrations.Report{}, err
	}
	return Migrate(ctx, databaseURL)
}

// namesDatabase reports whether a connection string names the database
// itself, as a URL path or a dbname setting.
func namesDatabase(databaseURL, name string) bool {
	if u, err := url.Parse(databaseURL); err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") {
		return strings.TrimPrefix(u.Path, "/") == name && name != ""
	}
	return strings.Contains(databaseURL, "dbname="+name) && name != ""
}

// redact is a connection string without its password, for a message.
func redact(databaseURL string) string {
	if u, err := url.Parse(databaseURL); err == nil && u.User != nil {
		u.User = url.User(u.User.Username())
		return u.String()
	}
	return "the connection string"
}
