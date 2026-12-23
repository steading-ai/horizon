# The horizon CLI

`horizon` is one binary: the CLI, the MCP server, and the service. Run with a client command, it is a Connect client of the service, over the unix socket by default or over `--address`. Its commands, flags, exit codes, environment variables, and JSON output are public API: they change only under the suite's [release rules](https://github.com/steading-ai/wiki/blob/main/pages/releases.md). Text output is for people and may change. `horizon <command> --help` is the authoritative grammar of each command; this page is the map.

## Where commands come from

Every procedure of the contract has a command, generated from its `horizon.v1.surface` option at build time ([ADR-010](adrs/010-clients-derived-from-the-contract.md)). Each such command takes:

- **`--file FILE`** (`-f`), the whole request as JSON, or `-` to read it from stdin. Every field of the request is reachable this way, the idempotency key included, so multiline prose, masks, references, and ChangeSets never need shell quoting.
- **A flag for each plain field** of the request, and of its `mutation` for a mutation, named after the field in kebab case: `--name`, `--expected-revision`, `--idempotency-key`. Flags override what `--file` gives. A repeated field takes its flag once per value.
- **Positional arguments** for the fields the surface option names, usually an ID.

A mutation that is given no `--idempotency-key` mints one, and a failure names it under `idempotency_key` in the error, so the same request can be retried with `--idempotency-key` and replay rather than write twice.

Conveniences are further commands over the same procedures, with flags for nested fields and some fields fixed. `horizon outcome create --title ... --desired-condition ...` sends the same `CreateRecord` request as `horizon record create --file` with that record, in the kind's initial state. A fixed value wins over everything else, so a `--file` naming another state is overridden; create in another state with `horizon record create`, or transition afterwards; the other kinds have their own `create`, and `horizon commitment activate`, `pause`, `fulfil`, and `withdraw` are `TransitionRecord` with the state fixed.

A few commands are written by hand: `serve`, `mcp`, `doctor`, `version`, `export`, which streams every page of the export to a file ([export-format.md](export-format.md)), `demo seed`, and the `admin` commands, which act on the database directly ([recovery.md](recovery.md)).

## Commands

```text
horizon admin bootstrap
horizon admin demo-reset
horizon admin migrate
horizon admin restore
horizon admin snapshot
horizon allocation get [ID]
horizon area archive [AREA-ID]
horizon area create
horizon area get [ID]
horizon area list
horizon area move [AREA-ID]
horizon area reorder [AREA-ID]
horizon area restore [AREA-ID]
horizon area update [AREA-ID]
horizon assessment get [ID]
horizon assessment list [OUTCOME-ID]
horizon assessment record [OUTCOME-ID]
horizon assessment supersede [ASSESSMENT-ID]
horizon capabilities
horizon changes apply
horizon changes get [ID]
horizon changes head
horizon changes list
horizon changes validate
horizon changeset get [ID]
horizon commitment activate [RECORD-ID]
horizon commitment allocations [RECORD-ID]
horizon commitment create
horizon commitment fulfil [RECORD-ID]
horizon commitment pause [RECORD-ID]
horizon commitment withdraw [RECORD-ID]
horizon context
horizon contribution add [RECORD-ID]
horizon contribution get [ID]
horizon contribution list
horizon contribution supersede [CONTRIBUTION-ID]
horizon decision get [ID]
horizon decision list
horizon decision record
horizon decision supersede [DECISION-ID]
horizon demo seed
horizon doctor
horizon export
horizon get [URI]
horizon history
horizon inquiry create
horizon interest create
horizon lookup [TYPE] [NAMESPACE] [KEY]
horizon mcp
horizon outcome create
horizon placement get [ID]
horizon portfolio show
horizon possibility create
horizon record adopt [POSSIBILITY-ID]
horizon record archive [RECORD-ID]
horizon record create
horizon record get [ID]
horizon record list
horizon record restore [RECORD-ID]
horizon record set-areas [RECORD-ID]
horizon record transition [RECORD-ID]
horizon record update [RECORD-ID]
horizon reference archive [REFERENCE-ID]
horizon reference create
horizon reference get [ID]
horizon reference list
horizon reference restore [REFERENCE-ID]
horizon reference update [REFERENCE-ID]
horizon relation create
horizon relation get [ID]
horizon relation list
horizon relation remove [RELATION-ID]
horizon relation update [RELATION-ID]
horizon roadmap place [SUBJECT-ID]
horizon roadmap show
horizon roadmap unplace [PLACEMENT-ID]
horizon search [QUERY]
horizon serve
horizon strategy create
horizon traverse
horizon version
```

## Global flags

| Flag | Meaning |
| --- | --- |
| `--address URL` | The service's base URL over the tailnet or a loopback listener. Empty uses the unix socket. |
| `--socket PATH` | The service's unix socket. Empty uses the caller's own service's under `$XDG_RUNTIME_DIR` when it exists, else the system service's at `/run/horizon/horizon.sock`. |
| `--config PATH` | The JSON config file. |
| `-o`, `--output json\|text` | The output format. Text on a terminal and JSON otherwise, unless given. |

Commands that act on the database directly, the `admin` commands, `serve`, and `doctor`'s schema check, also take `--database-url`.

Every command derived from a procedure also takes `-f`, `--file PATH` with the whole request as JSON (`-` reads stdin), and `--schema`, which prints the request's JSON Schema, every field described, and calls nothing.

## Environment variables

Every setting has a variable: `HORIZON_ADDRESS`, `HORIZON_SOCKET`, `HORIZON_CONFIG`, `HORIZON_OUTPUT`, `HORIZON_DATABASE_URL`, and the service's own `HORIZON_HTTP_ADDRESS`, `HORIZON_HTTP_TRUSTED`, `HORIZON_CORS_ORIGINS`, `HORIZON_TAILNET_HOSTNAME`, `HORIZON_TAILNET_STATE_DIR`, `HORIZON_TAILNET_WIREGUARD_PORT`, `HORIZON_SHUTDOWN_TIMEOUT`, and `HORIZON_LOG_LEVEL`. A flag wins over its variable, which wins over the config file, which wins over the default. [configuration.md](configuration.md) lists each with its meaning.

## Output

With `-o json`, every command generated from the contract prints the response message as horizon's JSON on one line: field names in snake_case, enum values by their short names, timestamps in RFC 3339, and 64-bit integers as strings. It is the same JSON the API speaks, so a script reads it as it would the response.

The hand-written commands print their own results, which are public API as well:

| Command | Prints |
| --- | --- |
| `version` | The version, as a bare line of text. |
| `doctor` | A JSON array of checks, each `{"name", "status", "detail", "fix"}`, with `-o json`; the same checks laid out for a person otherwise. |
| `export` | One JSON object summarising the file it wrote: `file`, `export_id`, `snapshot`, `lines`, `counts`. With `--file -`, the export itself instead. |
| `demo seed` | One JSON object: `created`, `already_present`, and `diverged`, each a list of demo aliases. |
| `admin migrate`, `admin snapshot`, `admin restore`, `admin demo-reset`, `admin bootstrap` | One JSON object saying what was done, as each command's help describes. |
| `serve` | Nothing on stdout; it logs JSON to stderr. |
| `mcp` | The MCP protocol on stdout, which is the agent's to read. |

With `-o text`, a command lays the response out for a person. A resource reads as one line: its kind, title, ID, state, revision, and when it last changed, in the local time zone with the zone named. A list is a table of those lines, and a single resource is its line followed by its fields.

## Exit status and errors

| Status | Meaning |
| --- | --- |
| 0 | The command succeeded. |
| 1 | The command failed: the service refused the request, or could not be reached, or a step failed. A request missing a field the service requires, such as an ID left out of both the arguments and `--file`, is the service's refusal, so it exits 1. |
| 2 | The command line was wrong: an unknown command or flag, more arguments than the command takes, or a value a flag does not take. |

A failure prints one JSON object on stderr, and nothing else:

```json
{"code": "failed_precondition", "message": "...", "details": [...], "idempotency_key": "..."}
```

`code` is the Connect error code and `message` says what went wrong. `details`, present when the service gave them, carry the structured `horizon.v1.ErrorDetail`: the reason, the field, the current revision, and what to do next ([ADR-004](adrs/004-wire-formats-and-error-details.md)). `idempotency_key` is present when a mutation minted its key, to retry with.

## Examples

```sh
horizon context --area AREA_ID --descendants -o json
horizon outcome create --title "Keep the archive recoverable" --desired-condition "A restore is rehearsed each quarter" --mode maintain
horizon record get RECORD_ID
horizon record update RECORD_ID --file patch.json
horizon changes apply --file changeset.json
horizon history --type record --id RECORD_ID
horizon export --file horizon-export.jsonl
horizon mcp --address SERVICE_ADDRESS
```
