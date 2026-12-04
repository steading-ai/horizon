// Package testsupport holds the fixtures shared by every Ginkgo suite.
//
// PostgreSQL is the one that matters. Snapshot reads, cycle checks, and the
// one-writer lock only behave like production against a real server, so
// specs that touch the database run against one in a container and nothing
// is faked.
package testsupport

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
	"github.com/testcontainers/testcontainers-go"
	tclog "github.com/testcontainers/testcontainers-go/log"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/store/migrations"
)

// postgresImage is the same pinned PostgreSQL image the development stack in
// compose.yaml runs, so specs and `make db-up` see one server version.
const postgresImage = "docker.io/library/postgres:18@sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328"

// DBLabel marks a spec as needing the container. `make test-unit` filters it
// out; `make test-db` runs nothing else.
const DBLabel = "db"

const (
	superuser = "postgres"
	password  = "postgres"
	// startTimeout covers a cold image pull with margin.
	startTimeout = 3 * time.Minute
)

// EnvServer names a running PostgreSQL to use instead of a container: the
// superuser URL of its maintenance database. Each suite still gets a
// template of its own and drops it when it ends, so any number of suites
// can share the server at once, which is how a suite can run against the
// development database from `make db-up` instead of starting a container.
const EnvServer = "HORIZON_TEST_POSTGRES_URL"

// EnvUnitOnly marks a run that selects no spec labelled [DBLabel], as
// `make test-unit` is. [Start] refuses to run under it, so a spec that
// needs PostgreSQL without the label fails there wherever it runs, even on
// a host whose container runtime answers at its default socket.
const EnvUnitOnly = "HORIZON_TEST_UNIT_ONLY"

// Migrate brings an empty database up to a schema. It runs once, against the
// template every spec database is cloned from, and receives a connection URL
// so any migration tool can be plugged in.
type Migrate func(ctx context.Context, databaseURL string) error

// MigrateHorizon is the Migrate a suite passes to [Start] for horizon's own
// schema: the store's goose migrations, as the binary applies them.
func MigrateHorizon(ctx context.Context, databaseURL string) error {
	return migrations.Migrate(ctx, databaseURL)
}

// Postgres is one server shared by every spec in a suite. Ginkgo runs
// parallel specs in separate processes, so the container is started by the
// first process and the others attach to it by URL: see [Start] and [Attach].
type Postgres struct {
	container testcontainers.Container
	adminURL  string
	// template is the migrated database every spec database is cloned
	// from, named per suite so suites sharing a server never collide.
	template string
	// owned reports that this process created the template, and so drops
	// it: the one that called [Start] on a server it did not start.
	owned bool
}

// Start creates the template database and applies migrate to it, on the
// server [EnvServer] names or, when it names none, on a container it
// starts. A nil migrate leaves the template empty. Call it once per suite,
// from the first process of a SynchronizedBeforeSuite.
//
// Ginkgo runs suite setup whenever any spec in the suite is selected, so a
// suite that calls Start holds only specs labelled [DBLabel]; specs that
// need no database live in a suite of their own.
func Start(ctx context.Context, migrate Migrate) (*Postgres, error) {
	if os.Getenv(EnvUnitOnly) != "" {
		return nil, fmt.Errorf("%s is set, so this run starts no PostgreSQL: label the specs that need it %q, in a suite of their own", EnvUnitOnly, DBLabel)
	}
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()

	p := &Postgres{template: "horizon_template_" + randomSuffix()}
	if server := os.Getenv(EnvServer); server != "" {
		p.adminURL, p.owned = server, true
	} else if err := p.startContainer(ctx); err != nil {
		return nil, err
	}
	if err := p.awaitConnections(ctx); err != nil {
		return nil, errors.Join(err, p.Stop(ctx))
	}
	if err := p.createTemplate(ctx, migrate); err != nil {
		return nil, errors.Join(err, p.Stop(ctx))
	}
	return p, nil
}

// startContainer pulls the image if needed and starts a server, recording
// where it answers.
func (p *Postgres) startContainer(ctx context.Context) error {
	useRootlessPodmanSocket()
	tclog.SetDefault(ginkgoLogger{})

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        postgresImage,
			ExposedPorts: []string{"5432/tcp"},
			Env: map[string]string{
				"POSTGRES_USER":     superuser,
				"POSTGRES_PASSWORD": password,
				"POSTGRES_DB":       superuser,
			},
			// Spec databases are disposable, so trade durability for speed.
			Cmd: []string{"-c", "fsync=off", "-c", "synchronous_commit=off", "-c", "full_page_writes=off"},
			// Readiness is judged by the server answering over TCP, in
			// awaitConnections, not by the container log: podman's journald
			// log driver intermittently drops everything the server writes
			// after the entrypoint hands over to it, so a wait on the "ready
			// to accept connections" line stalls against a database that is
			// up. The port alone is not enough, since the temporary server
			// initdb runs first does not listen on TCP and the real one is
			// not yet up when it stops; the port is only the cheap first
			// gate before the query loop.
			WaitingFor: wait.ForListeningPort("5432/tcp").WithStartupTimeout(startTimeout),
		},
		Started: true,
	})
	if err != nil {
		return fmt.Errorf("start postgres container: %w", err)
	}
	p.container = container

	host, err := container.Host(ctx)
	if err != nil {
		return errors.Join(fmt.Errorf("container host: %w", err), p.Stop(ctx))
	}
	port, err := container.MappedPort(ctx, "5432/tcp")
	if err != nil {
		return errors.Join(fmt.Errorf("container port: %w", err), p.Stop(ctx))
	}
	p.adminURL = adminURL(host, port.Port(), superuser)
	return nil
}

// Attach connects to the server and template another process prepared.
// The handoff is what [Postgres.URL] returned there.
func Attach(ctx context.Context, handoff string) (*Postgres, error) {
	u, err := url.Parse(handoff)
	if err != nil {
		return nil, fmt.Errorf("attach to postgres: %w", err)
	}
	p := &Postgres{template: u.Fragment}
	u.Fragment = ""
	p.adminURL = u.String()
	if p.template == "" {
		return nil, errors.New("attach to postgres: the handoff names no template database")
	}
	conn, err := pgx.Connect(ctx, p.adminURL)
	if err != nil {
		return nil, fmt.Errorf("attach to postgres: %w", err)
	}
	defer conn.Close(ctx) //nolint:errcheck // probe connection; nothing to flush
	if err := conn.Ping(ctx); err != nil {
		return nil, fmt.Errorf("attach to postgres: %w", err)
	}
	return p, nil
}

// URL is the handoff a SynchronizedBeforeSuite passes from the process
// that called [Start] to the ones that call [Attach]: the superuser URL of
// the maintenance database, carrying the template's name as its fragment.
// It is not a connection string: pgx, like libpq, reads a # as part of
// the value before it, so [Attach] strips the fragment before connecting.
func (p *Postgres) URL() string { return p.adminURL + "#" + p.template }

// Stop removes what this process created: the container, or on a shared
// server the template database. Elsewhere Stop is a no-op.
func (p *Postgres) Stop(ctx context.Context) error {
	switch {
	case p == nil:
		return nil
	case p.container != nil:
		if err := p.container.Terminate(ctx); err != nil {
			return fmt.Errorf("stop postgres container: %w", err)
		}
	case p.owned:
		// A template refuses DROP until it is an ordinary database again.
		if err := p.admin(ctx, `UPDATE pg_database SET datistemplate = false WHERE datname = '`+p.template+`'`); err != nil {
			return fmt.Errorf("unseal template database: %w", err)
		}
		return p.drop(ctx, p.template)
	}
	return nil
}

// Database hands the running spec its own database, cloned from the migrated
// template, and drops it when the spec ends. The spec must carry [DBLabel]:
// that is what lets `make test-unit` leave the container alone.
func (p *Postgres) Database(ctx context.Context) *pgxpool.Pool {
	ginkgo.GinkgoHelper()
	p.requireDBSpec()

	name := "spec_" + randomSuffix()
	pool, err := p.clone(ctx, name)
	gomega.Expect(err).NotTo(gomega.HaveOccurred())
	ginkgo.DeferCleanup(func(ctx context.Context) error {
		pool.Close()
		return p.drop(ctx, name)
	})
	return pool
}

// DatabaseURL hands the running spec its own database cloned from the
// migrated template, as a URL, for code that opens the database itself,
// such as a server or an admin command, and drops it when the spec ends.
// The spec must carry [DBLabel].
func (p *Postgres) DatabaseURL(ctx context.Context) string {
	ginkgo.GinkgoHelper()
	p.requireDBSpec()

	name := "spec_" + randomSuffix()
	err := p.admin(ctx, `CREATE DATABASE `+pgx.Identifier{name}.Sanitize()+` TEMPLATE `+p.template)
	gomega.Expect(err).NotTo(gomega.HaveOccurred())
	ginkgo.DeferCleanup(func(ctx context.Context) error {
		return p.drop(ctx, name)
	})
	return p.databaseURL(name)
}

// EmptyDatabase hands the running spec a database with no schema at all,
// for a spec that brings one up from nothing, and drops it when the spec
// ends. It returns the database's URL rather than a pool, since what
// migrates it takes a URL. The spec must carry [DBLabel], as for
// [Postgres.Database].
func (p *Postgres) EmptyDatabase(ctx context.Context) string {
	ginkgo.GinkgoHelper()
	p.requireDBSpec()

	name := "empty_" + randomSuffix()
	err := p.admin(ctx, `CREATE DATABASE `+pgx.Identifier{name}.Sanitize())
	gomega.Expect(err).NotTo(gomega.HaveOccurred())
	ginkgo.DeferCleanup(func(ctx context.Context) error {
		return p.drop(ctx, name)
	})
	return p.databaseURL(name)
}

// requireDBSpec fails the running spec unless it carries [DBLabel] and the
// suite started PostgreSQL.
func (p *Postgres) requireDBSpec() {
	ginkgo.GinkgoHelper()
	report := ginkgo.CurrentSpecReport()
	gomega.Expect(report.Labels()).To(gomega.ContainElement(DBLabel),
		"spec %q uses PostgreSQL and must be labelled %q", report.FullText(), DBLabel)
	gomega.Expect(p).NotTo(gomega.BeNil(), "PostgreSQL was not started for this suite")
}

// clone creates name from the template and opens a pool on it.
func (p *Postgres) clone(ctx context.Context, name string) (*pgxpool.Pool, error) {
	if err := p.admin(ctx, `CREATE DATABASE `+pgx.Identifier{name}.Sanitize()+` TEMPLATE `+p.template); err != nil {
		return nil, fmt.Errorf("create database %s: %w", name, err)
	}
	pool, err := store.NewPool(ctx, p.databaseURL(name))
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open pool on %s: %w", name, err), p.drop(ctx, name))
	}
	return pool, nil
}

func (p *Postgres) drop(ctx context.Context, name string) error {
	if err := p.admin(ctx, `DROP DATABASE IF EXISTS `+pgx.Identifier{name}.Sanitize()+` WITH (FORCE)`); err != nil {
		return fmt.Errorf("drop database %s: %w", name, err)
	}
	return nil
}

// awaitConnections retries until the server answers a query over TCP. This
// is the readiness check: the temporary server initdb starts listens on a
// unix socket only, so a query that succeeds through the published port
// can only have reached the real server. Refused connections, resets from
// the port forwarder before anything listens, and "the database system is
// starting up" are all retried until the start timeout.
func (p *Postgres) awaitConnections(ctx context.Context) error {
	var err error
	for {
		if err = p.admin(ctx, `SELECT 1`); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("postgres never accepted connections: %w", err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// createTemplate builds the database every spec clones. Cloning is a file
// copy, far cheaper than re-running migrations per spec.
func (p *Postgres) createTemplate(ctx context.Context, migrate Migrate) error {
	if err := p.admin(ctx, `CREATE DATABASE `+p.template); err != nil {
		return fmt.Errorf("create template database: %w", err)
	}
	if migrate != nil {
		if err := migrate(ctx, p.databaseURL(p.template)); err != nil {
			return fmt.Errorf("migrate template database: %w", err)
		}
	}
	// Refuse ordinary connections so nothing can dirty the template, and
	// mark it so CREATE DATABASE accepts it from any role.
	if err := p.admin(ctx, `UPDATE pg_database SET datistemplate = true, datallowconn = false WHERE datname = '`+p.template+`'`); err != nil {
		return fmt.Errorf("seal template database: %w", err)
	}
	return nil
}

// admin runs one statement on the maintenance database over a fresh
// connection. CREATE and DROP DATABASE cannot run inside a transaction or
// through a pool that might be mid-transaction, so each gets its own session.
func (p *Postgres) admin(ctx context.Context, sql string) error {
	conn, err := pgx.Connect(ctx, p.adminURL)
	if err != nil {
		return err
	}
	defer conn.Close(ctx) //nolint:errcheck // single-statement session
	_, err = conn.Exec(ctx, sql)
	return err
}

func (p *Postgres) databaseURL(name string) string {
	u, err := url.Parse(p.adminURL)
	if err != nil {
		panic(err) // adminURL was built by adminURL() and always parses
	}
	u.Path = "/" + name
	return u.String()
}

func adminURL(host, port, database string) string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(superuser, password),
		Host:     host + ":" + port,
		Path:     "/" + database,
		RawQuery: "sslmode=disable",
	}
	return u.String()
}

// ginkgoLogger routes testcontainers' own output to the spec's writer, where
// Ginkgo shows it only for failures or under -v.
type ginkgoLogger struct{}

func (ginkgoLogger) Printf(format string, v ...any) {
	_, _ = fmt.Fprintf(ginkgo.GinkgoWriter, "testcontainers: "+format+"\n", v...)
}

func randomSuffix() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

// useRootlessPodmanSocket points testcontainers at the rootless podman
// socket when nothing else is configured. testcontainers looks for Docker
// sockets only, and podman is the runtime this project assumes. Ryuk, the
// sidecar that removes leftovers after a crashed run, can only reach a
// podman socket from a privileged container, so it defaults to one whenever
// the socket is podman's, whether discovered here or set by hand.
func useRootlessPodmanSocket() {
	host := os.Getenv("DOCKER_HOST")
	if host == "" {
		runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
		if runtimeDir == "" {
			runtimeDir = fmt.Sprintf("/run/user/%d", os.Getuid())
		}
		sock := filepath.Join(runtimeDir, "podman", "podman.sock")
		if _, err := os.Stat(sock); err != nil {
			return
		}
		host = "unix://" + sock
		setDefaultEnv("DOCKER_HOST", host)
	}
	if strings.Contains(host, "podman") {
		setDefaultEnv("TESTCONTAINERS_RYUK_CONTAINER_PRIVILEGED", "true")
	}
}

func setDefaultEnv(key, value string) {
	if os.Getenv(key) == "" {
		os.Setenv(key, value) //nolint:errcheck // fails only on an invalid key
	}
}

// Store wraps a spec's pool in the store the domain runs on, for specs in
// packages that build on the store but may not import pgx themselves.
func Store(pool *pgxpool.Pool) *store.Store {
	return store.FromPool(pool)
}

// CreateDatabase creates an empty database on the server and returns its
// URL. Unlike [Postgres.EmptyDatabase] it does not belong to a spec, so the
// caller drops it with [Postgres.DropDatabase].
func (p *Postgres) CreateDatabase(ctx context.Context, name string) (string, error) {
	if err := p.admin(ctx, `CREATE DATABASE `+pgx.Identifier{name}.Sanitize()); err != nil {
		return "", fmt.Errorf("create database %s: %w", name, err)
	}
	return p.databaseURL(name), nil
}

// DropDatabase drops a database [Postgres.CreateDatabase] made.
func (p *Postgres) DropDatabase(ctx context.Context, name string) error {
	return p.drop(ctx, name)
}

// DumpSchema is pg_dump's account of a database's schema, with the lines
// that vary from run to run removed: the server and pg_dump versions, and
// the random key of pg_dump's \restrict guard. It runs pg_dump from the
// same pinned image the server runs, through podman on the host network,
// so the dump's format matches the server's version exactly.
func DumpSchema(ctx context.Context, databaseURL string) (string, error) {
	useRootlessPodmanSocket()
	cmd := exec.CommandContext(ctx, "podman", "run", "--rm", "--network=host", postgresImage,
		"pg_dump", "--schema-only", "--no-owner", "--no-privileges", databaseURL)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("pg_dump: %w: %s", err, stderr.String())
	}
	var kept []string
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.HasPrefix(line, "-- Dumped from database version") ||
			strings.HasPrefix(line, "-- Dumped by pg_dump version") ||
			strings.HasPrefix(line, `\restrict `) || strings.HasPrefix(line, `\unrestrict `) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n"), nil
}

// Exec runs one statement against the database at databaseURL, for a spec
// outside the store that lays a fixture no query covers, such as a raised
// schema floor. Code that ships sends SQL only through the store.
func Exec(ctx context.Context, databaseURL, sql string, args ...any) error {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer conn.Close(ctx) //nolint:errcheck // single-statement session
	_, err = conn.Exec(ctx, sql, args...)
	return err
}

// QueryInt64 reads one integer from the database at databaseURL, for a spec
// outside the store that checks state no query covers.
func QueryInt64(ctx context.Context, databaseURL, sql string, args ...any) (int64, error) {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return 0, err
	}
	defer conn.Close(ctx) //nolint:errcheck // single-statement session
	var n int64
	err = conn.QueryRow(ctx, sql, args...).Scan(&n)
	return n, err
}
