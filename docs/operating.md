# Operating horizon

From a clean checkout to a running instance, and the commands that keep it healthy: setup, migration, serving, client access, MCP registration, the demo, checks, export, snapshot, and restore. [Configuration](configuration.md) lists every setting and its precedence, and [recovery](recovery.md) says what each kind of copy holds and what a restore cannot bring back.

The commands below assume a Linux or macOS shell in the checkout, with [podman](https://podman.io/) installed; everything else comes from [mise](https://mise.jdx.dev/).

## Build it

Install the pinned tools, then build the binary with its web UI inside:

```sh
mise install
make build
export PATH="$PWD:$PATH"
horizon version
```

`make build` leaves `horizon` in the checkout. Put it wherever your binaries live; the rest of this guide calls it `horizon`.

## Give it a database

horizon needs PostgreSQL 18. For a local instance, the checkout's compose stack runs one on `127.0.0.1`, with credentials from `.env`, which `make db-up` copies from `.env.example` the first time:

```sh
make db-up
export HORIZON_DATABASE_URL="postgres://horizon:horizon@127.0.0.1:5442/horizon?sslmode=disable"
```

Those credentials are for a throwaway local database. For anything you keep, run PostgreSQL as you would for any service, and give horizon a database and a role that owns it.

Bring the schema up to date:

```sh
horizon admin migrate
```

## Say who may use it

horizon identifies callers by how they arrive, never by a password ([ADR-003](adrs/003-identity-and-local-trust.md)). Map your own uid to a principal, as the operator:

```sh
horizon admin bootstrap --name "Your name"
```

Map an agent that runs under another uid with `--uid` and `--kind agent`, and a tailnet node with `--tailnet-node` and its stable node ID. Mapping an identity twice changes nothing.

## Serve it

`horizon serve` always listens on a unix socket, by default `$XDG_RUNTIME_DIR/horizon/horizon.sock`, or `/run/horizon/horizon.sock` where `XDG_RUNTIME_DIR` is not set. macOS sets none, and an ordinary user cannot write `/run`, so there choose a socket first; the server and every client read it from the environment:

```sh
export HORIZON_SOCKET="${XDG_RUNTIME_DIR:-$HOME/.horizon}/horizon/horizon.sock"
```

Callers on the socket are the uids you mapped:

```sh
horizon serve
```

It logs JSON to stderr and says `ready` once it can serve. It refuses to serve a database whose schema is behind it, naming `horizon admin migrate`, and stops cleanly on an interrupt, finishing requests in flight.

With it running, check the whole instance from another shell:

```sh
horizon doctor
```

`doctor` reports each check with a fix: the configuration, whether the service answers and knows you, its database, and whether this binary carries the web UI. With `HORIZON_DATABASE_URL` set it also checks the schema, and tells a pending migration (run `horizon admin migrate`) apart from a schema newer than this build can serve.

### The web UI on loopback

To use the UI in a browser on the same machine, add a loopback listener, trusted to act as your own uid:

```sh
horizon serve --http-address 127.0.0.1:7470 --http-trusted
```

Then open `http://127.0.0.1:7470`. The listener binds loopback only, answers only its own host names, refuses other sites' requests, and forbids framing. Any process on the machine can reach a loopback port, so on a shared machine use the tailnet instead.

### The tailnet

To reach horizon from your other devices, let it join your tailnet as its own node. The auth key that enrols it the first time is read only from the environment:

```sh
export TS_AUTHKEY="your tailnet auth key"
horizon serve --tailnet-hostname horizon
```

Map each device that may call it with `horizon admin bootstrap --tailnet-node` and that device's stable node ID. A device nobody mapped is refused, never served anonymously.

## Use the CLI

On the same machine the CLI finds the socket by itself. From another device, point it at the tailnet name:

```sh
horizon capabilities
horizon area list
horizon capabilities --address http://horizon.example.ts.net
```

`--address`, `HORIZON_ADDRESS`, or `address` in `$XDG_CONFIG_HOME/horizon/config.json` set where it goes. Every command prints readable text on a terminal and the response as JSON otherwise, or as `-o text` or `-o json` says, and exits 0, 1 for a refusal with the error as JSON on stderr, or 2 for a usage mistake ([CLI](cli.md)).

## Register it with an agent

`horizon mcp` serves horizon's MCP tools over stdio, reaching the service exactly as the CLI does, so `--address` and the config file apply. An agent harness starts it as a command. For Claude Code, install the plugin in this repository, which registers the server and teaches the workflows in the [agent guide](agents.md). From the checkout:

```sh
claude plugin marketplace add "$PWD"
claude plugin install horizon@horizon
```

For another harness, register the command `horizon mcp` (with `--address` to reach a remote instance) under the name `horizon`. The tools come from the contract, and their names are not a stable interface: an agent discovers them through the protocol's tool list.

## Load the demo

The demo is fictional content for trying horizon out, labelled as demo wherever it appears ([demo](demo.md)). Keep it in its own database, whose name ends in `_demo`: `admin demo-reset` creates or empties only such a database, and migrates it.

```sh
export DEMO_URL="postgres://horizon:horizon@127.0.0.1:5442/horizon_demo?sslmode=disable"
export DEMO_SOCKET="${XDG_RUNTIME_DIR:-$HOME/.horizon}/horizon/demo.sock"
horizon admin demo-reset --database-url "$DEMO_URL"
horizon admin bootstrap --database-url "$DEMO_URL" --name "Your name"
horizon serve --database-url "$DEMO_URL" --socket "$DEMO_SOCKET" --http-address 127.0.0.1:7471 --http-trusted
```

Then, while it serves, seed it through the API:

```sh
horizon demo seed --socket "$DEMO_SOCKET"
```

Seeding again creates nothing, and reports any demo record you changed as diverged without touching it. To start the demo over, stop its server with an interrupt, then run `horizon admin demo-reset` on `$DEMO_URL` again, which empties and migrates the database.

## Check the tree

Lint and every spec, as the repository's checks run them:

```sh
make lint && make test
```

`make test-web` runs the browser specs in a container, `make test-acceptance` the acceptance scenarios against the built binary, and `make screenshots` takes the principal views from the demo.

## Copy and restore

There are two copies, for two purposes ([recovery](recovery.md)).

An export is a readable copy of every resource and its history at one moment, for inspection and interchange. It is not a backup: nothing restores from it.

```sh
horizon export --file horizon-export.jsonl
```

A snapshot is the operator's backup: every table, in one consistent read, with the schema version and the instance's identity. Take it while the service runs:

```sh
horizon admin snapshot --file horizon-snapshot.zip
```

Restore it into an empty database, with the service stopped; restore refuses a database that holds anything unless told `--clean`, and a snapshot whose schema this build cannot serve. Create the database first with whatever administers your PostgreSQL; for the local stack:

```sh
podman compose exec postgres createdb -U horizon horizon_restored
horizon admin restore --file horizon-snapshot.zip --database-url "postgres://horizon:horizon@127.0.0.1:5442/horizon_restored?sslmode=disable"
```

The restored instance keeps every ID, its instance identity, its history, and its idempotency receipts, so a request retried after a restore returns its original answer.

## Upgrade

Take a snapshot first: a migration is not undone by migrating down, and the snapshot is the way back. Then install the new binary, stop the service, migrate, and start it again. A migration that removes or changes something raises the schema's compatibility floor, and `doctor` says when a schema is newer than a binary can serve:

```sh
horizon admin snapshot --file before-upgrade.zip
horizon admin migrate
horizon doctor
horizon serve
```
