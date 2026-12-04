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

Each mapping makes a new principal unless `--principal` names an existing one, so give it when the identity is the same person or agent as one already mapped, such as your uid on the server and your laptop's node. It prints the principal it mapped to, and refuses an identity already mapped to another:

```sh
horizon admin bootstrap --principal 01EXAMPLEPRINCIPAL000000000 --tailnet-node nEXAMPLE
```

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

Map each device that may call it with `horizon admin bootstrap --tailnet-node` and that device's stable node ID, with `--principal` when the device is yours and your uid is already mapped. A device nobody mapped is refused, never served anonymously.

The key may be an OAuth client secret (`tskey-client-…`) rather than an auth key. An OAuth secret enrols only a node that advertises ACL tags, so name them:

```sh
export TS_AUTHKEY="tskey-client-…"
horizon serve --tailnet-hostname horizon --tailnet-tag tag:service
```

`serve` refuses an OAuth secret with no tags, rather than leave the tailnet to refuse it.

The node serves the web UI and the API on one origin over TLS, at `https://horizon.example.ts.net/` for a tailnet whose domain is `example.ts.net`, with a certificate the tailnet issues for that name. Turn on MagicDNS and HTTPS certificates in the tailnet's DNS settings first: `serve` refuses a tailnet that gives the node no certificate, and says so. The first start fetches the certificate before the service counts as ready, which can take a minute. Plain HTTP to the node, on port 80, is redirected to the same path there and serves nothing else. Allow your devices port 443 on the node's tags, and port 80 too if a browser should follow the redirect.

## Use the CLI

On the same machine the CLI finds the socket by itself: its own user's service's, under `$XDG_RUNTIME_DIR`, when that is running, and otherwise the system service's at `/run/horizon/horizon.sock`, unless `--socket`, `HORIZON_SOCKET`, or `socket` names one. From another device, point it at the tailnet name:

```sh
horizon capabilities
horizon area list
horizon capabilities --address https://horizon.example.ts.net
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

## Install the package

On a Linux host with systemd, horizon runs as a system unit from an rpm. Each release's rpm is signed and served by [pkgs.stead.ing](https://pkgs.stead.ing), and [How to install horizon](install.md#run-the-server) adds that repository. To package a checkout instead, `make package` builds an unsigned rpm into a directory you serve as a local dnf channel:

```sh
make package PACKAGE_ARCHES=amd64 DESTDIR=/path/to/channel
```

That leaves `horizon-<version>-1.x86_64.rpm` there (`aarch64` for arm64), where a build after a release carries rpm's post-release marker, such as `0.1.0^dev.3.g1a2b3c4`, which sorts after `0.1.0` and before `0.1.1`. It installs:

- `/usr/bin/horizon`, and the unit `horizon.service`, which runs `horizon admin migrate` and then `horizon serve` as the system user `horizon`.
- The socket at `/run/horizon/horizon.sock`, in a directory of group `horizon`: add a caller to that group, which takes effect at its next login, and map its uid with `horizon admin bootstrap`. Its CLI dials this socket by itself unless the caller runs a service of its own.
- `/var/lib/horizon`, the unit's state: the tailnet node's keys in `tailnet/`, and `backups/`, where the package snapshots the database before an upgrade migrates it.
- `/etc/horizon/env`, the settings file, written on the first install, mode 0600 and owned by root, since the database URL carries a password. The package never touches it again; `/usr/share/doc/horizon/env.example` is a commented template.

A first install enables and starts nothing. Create the database and a role that owns it, set `HORIZON_DATABASE_URL` in `/etc/horizon/env`, and the tailnet settings if the node should join one, then:

```sh
systemctl enable --now horizon.service
```

The unit is active only once the socket is bound, the tailnet node is up and listening, the database answers with a current schema, the node has its certificate, and a request to the node over the tailnet reaches the service over TLS and its caller is identified; `systemctl status horizon` says what it is waiting for until then. While it runs it pings systemd's watchdog as long as the server answers its health check on the socket and the tailnet backend is up, so a server that stopped serving, or a node that left the tailnet, is restarted. The certificate is not among those checks: the node serves the one it has while it is valid, and renews it in the background once a caller connects near its expiry, so a renewal that fails stops nothing. A database that stops answering is reported in its status and in the journal instead, since a restart would not bring the database back. A database that is down when the unit starts fails its migration, and systemd starts it again every five seconds until the database answers; a unit for the database on the same host can be ordered before it with a drop-in.

The unit gives `horizon serve` 45 seconds to stop, enough for its default 30-second `HORIZON_SHUTDOWN_TIMEOUT`; raise the unit's `TimeoutStopSec=` with a drop-in before raising that.

The `admin` commands read the same settings, so run them as the unit would:

```sh
systemd-run --uid=horizon -p EnvironmentFile=/etc/horizon/env --wait --pipe \
  horizon admin snapshot --dir /var/lib/horizon/backups
```

An upgrade or a downgrade through dnf restarts a running service onto the new binary, whose start migrates the schema. Before an upgrade that would migrate, the package takes a snapshot itself: its pre-install step has the installed release run `horizon admin snapshot --if-behind` into `/var/lib/horizon/backups`, keeping the five newest there, and if the snapshot fails the upgrade stops and the installed release goes on running. What it did is in dnf's output and in the journal, under `journalctl --identifier horizon-upgrade`. It takes none on a first install, when the database is already at the incoming schema, or when `/etc/horizon/env` names no database ([ADR-012](adrs/012-releases-follow-the-suite.md#before-an-upgrade-migrates)). Removing the package stops and disables the unit, and leaves `/etc/horizon/env` and `/var/lib/horizon` in place.

## Upgrade

An rpm takes its own snapshot before it migrates, as [the package](#install-the-package) describes. Installed any other way, take a snapshot first: a migration is not undone by migrating down, and the snapshot is the way back. Then install the new binary, stop the service, migrate, and start it again. A migration that removes or changes something raises the schema's compatibility floor, and `doctor` says when a schema is newer than a binary can serve:

```sh
horizon admin snapshot --dir backups
horizon admin migrate
horizon doctor
horizon serve
```
