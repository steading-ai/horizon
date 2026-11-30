---
status: "accepted"
date: 2026-11-28
---

# What the first version leaves out

## Context and Problem Statement

The first version must cover horizon's whole agreed domain, views, and tools ([vision.md](../vision.md) D04). Some suite capabilities that other components have, or that the principles allow, are not needed to deliver that scope. Building them now would add machinery with no use behind it. Which ones does the first version leave out, and what would bring each in?

## Decision Drivers

- No reduced scope: everything in [requirements.md](../requirements.md) ships.
- No machinery without a real use: the wiki's stack introduces River only for a component's own background work.
- Each omission must be reversible without breaking the public API.

## Considered Options

1. Leave out the capabilities below, and record what would bring each in.
2. Build the suite's full operational surface up front.

## Decision Outcome

Chosen option: **leave them out**, because none of them is needed for the agreed behavior, and each can arrive later behind the same contract.

| Left out | In its place | What would bring it in |
|---|---|---|
| A policy engine, and a policy input document | Every mapped principal may read and write the whole instance ([ADR-003](003-identity-and-local-trust.md)). | A need for read-only principals, or for limits on what an agent may do. |
| Background jobs and River | Nothing runs on a schedule: versions and idempotency receipts are kept indefinitely. | A real component-owned job, such as a retention policy. River's schema would then arrive as goose migrations. |
| MCP over HTTP | MCP over stdio through the CLI, local or against `--address`. | A remote agent that cannot run the CLI. |
| Streaming change notifications | Clients poll `ListChanges` from their cursor. | Polling latency or load that matters in use. |
| A logical import | `ExportSnapshot` for inspection and interchange; `admin restore` for recovery. | Moving meaning between instances. |
| Publishing and release automation | `make package` builds an unsigned rpm for each Linux architecture from a checkout, with the systemd unit, its user, and its socket directory, for an operator's own channel ([operating](../operating.md#install-the-package)); there is no signed package, image, release workflow, CI workflow, or listing on `pkgs.stead.ing`, and the repository has no remote yet. | A decision to publish and release. |
| Sign-in for hosted instances | Unix peer credentials, trusted loopback, and tailnet identity. | The suite's hosted identity. |

The [vision](../vision.md) already excludes a built-in model, embeddings, transcript ingestion, automatic planning, and synchronization with skift; those are boundaries, not deferrals, and are not repeated here.

### Consequences

- **Good**: every line of the first version serves a requirement.
- **Bad**: remote agents must run the CLI, and multi-user permission limits do not exist yet.
- **Neutral**: adding any of these later is additive; none changes an existing procedure's behavior.

## Rejected Options

### Build the full operational surface now

- **Good**: parity with skift's operations.
- **Bad**: jobs, policies, and release plumbing with nothing to run, check, or release yet.

## More Information

Revisit each row when its trigger appears in real use; [requirements.md](../requirements.md) "What the real-use trial should teach" is where such evidence is noted.
