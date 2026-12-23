# Configuration

Every setting horizon reads (the CLI, `horizon mcp`, and `horizon serve` alike) has a flag, a `HORIZON_*` environment variable, a key in the JSON config file, and a default. horizon takes the first of these that is set, in exactly this order:

1. the flag, when it is given on the command line;
2. the environment variable;
3. the key in the config file;
4. the default.

A command shows the flags of the settings it uses, and reads every other setting from the environment and the file. An environment variable set to the empty string counts as unset. A value horizon cannot read is an error, never a silent default: a boolean must be `true` or `false`, a duration needs a unit (`30s`, not `30`), and the log level must be one of the four below. Specs in `internal/config` pin this order for every key, as [ADR-007](adrs/007-following-the-wiki-where-skift-differs.md) requires.

## The config file

The config file is JSON, with the keys in the table below. horizon reads the file `--config` names, else the one `HORIZON_CONFIG` names, else `$XDG_CONFIG_HOME/horizon/config.json` (`~/.config/horizon/config.json` when `XDG_CONFIG_HOME` is unset). A file named by `--config` or `HORIZON_CONFIG` must exist; the default one may be absent.

```json
{
  "address": "https://horizon.example.ts.net",
  "log_level": "debug"
}
```

## Settings

| Key | Flag | Environment | Default | Meaning |
| --- | --- | --- | --- | --- |
| `address` | `--address` | `HORIZON_ADDRESS` | empty | Base URL of the service over the tailnet or a loopback listener. Empty means the unix socket. |
| `socket` | `--socket` | `HORIZON_SOCKET` | for `serve`, `$XDG_RUNTIME_DIR/horizon/horizon.sock`, else `/run/horizon/horizon.sock`; for a client, the first of those two that exists | The service's unix socket: where `serve` listens and where a client dials when `address` is empty. |
| `output` | `-o`, `--output` | `HORIZON_OUTPUT` | text on a terminal, json otherwise | `json` for one JSON object per line, `text` for output laid out for a person. |
| `database_url` | `--database-url` | `HORIZON_DATABASE_URL` | empty | PostgreSQL connection URL of the instance's database, for `serve`, `admin`, and the schema check of `doctor`. |
| `http_address` | `--http-address` | `HORIZON_HTTP_ADDRESS` | empty | Loopback `host:port` for the web UI and the browser's API calls. Empty serves no HTTP listener. |
| `http_trusted` | `--http-trusted` | `HORIZON_HTTP_TRUSTED` | `false` | Act on loopback HTTP requests as the principal mapped to the server's own uid. |
| `cors_origins` | `--cors-origin`, repeatable | `HORIZON_CORS_ORIGINS`, comma-separated | none | Browser origins the tailnet listener admits besides its own, for a separately hosted UI. Each is exactly `scheme://host[:port]`, lower case. |
| `tailnet_hostname` | `--tailnet-hostname` | `HORIZON_TAILNET_HOSTNAME` | empty | Join the tailnet as this node and serve there too. Empty stays off the tailnet. |
| `tailnet_tags` | `--tailnet-tag`, repeatable | `HORIZON_TAILNET_TAGS`, comma-separated | none | ACL tags the tailnet node advertises, such as `tag:service`. An OAuth client secret in `TS_AUTHKEY` enrols only a tagged node. |
| `tailnet_state_dir` | `--tailnet-state-dir` | `HORIZON_TAILNET_STATE_DIR` | `$XDG_STATE_HOME/horizon/tailnet` | Where the tailnet node keeps its state between runs. |
| `tailnet_wireguard_port` | `--tailnet-wireguard-port` | `HORIZON_TAILNET_WIREGUARD_PORT` | `0` | UDP port the tailnet node's WireGuard listens on. `0` lets tsnet pick one at every start; a fixed port is one a router can forward, so a peer behind a NAT that defeats hole punching connects directly instead of through a relay. |
| `log_level` | `--log-level` | `HORIZON_LOG_LEVEL` | `info` | Least severe log level `serve` writes: `debug`, `info`, `warn`, or `error`. |
| `shutdown_timeout` | `--shutdown-timeout` | `HORIZON_SHUTDOWN_TIMEOUT` | `30s` | How long a stopping server waits for requests in flight. |

`TS_AUTHKEY` holds the tailnet auth key that enrols the node the first time; it is read only from the environment, so it never appears in a config file or a process listing. It may be an OAuth client secret, `tskey-client-…`, which enrols only a node that advertises `tailnet_tags`.

## Listeners and identity

`horizon serve` always listens on its unix socket. Callers there are identified by their uid, which an operator maps to a principal with `horizon admin bootstrap` ([ADR-003](adrs/003-identity-and-local-trust.md)).

`http_address` adds a loopback HTTP listener for the web UI and the browser. It binds loopback addresses only. It answers only requests whose `Host` is one of its loopback names (`127.0.0.1`, `::1`, `localhost`, or the address it was given) on its port. It refuses a request whose `Origin` is present and is not the served origin, and a cross-site request a browser sent without one. It admits no CORS origin, since any site it let through would act as the server's uid when the listener is trusted. Every response forbids framing, so no other site can frame the UI. Its callers are identified only when `http_trusted` is set, and then every request acts as the principal mapped to the server's own uid. Any process on the machine can reach a loopback port, so on a shared machine use the tailnet instead.

`tailnet_hostname` joins the tailnet as its own node, which serves over TLS on port 443 at the name the tailnet's certificate is for, such as `horizon.example.ts.net`, and redirects plain HTTP on port 80 there. The tailnet must have MagicDNS and HTTPS certificates turned on. Callers there are identified by their node's stable ID through WhoIs, which an operator maps with `horizon admin bootstrap --tailnet-node ID`. `Host` must be that name, with or without `:443`, and `Origin` must be its `https` origin or one of `cors_origins`.

`serve` refuses settings that contradict each other: `http_trusted` without `http_address`, `cors_origins` or `tailnet_tags` without `tailnet_hostname`, and an OAuth client secret in `TS_AUTHKEY` with no `tailnet_tags`. A tag is `tag:` and a name of letters, digits, and hyphens that starts with a letter.

## Exit status and errors

Every command exits 0 on success, 1 on any failure the operation returns, and 2 on a usage error. A failure prints one JSON object on stderr: `{"code": …, "message": …, "details": […]}`, where `code` is the Connect code and `details` holds the `ErrorDetail` the API returned ([ADR-004](adrs/004-wire-formats-and-error-details.md)). When the CLI minted the idempotency key of a mutation that failed, the object also carries it as `idempotency_key`, so retrying the same intended action can reuse it with `--idempotency-key`.
