---
status: "accepted"
date: 2026-11-28
---

# Identity comes from the transport; attribution is asserted

## Context and Problem Statement

horizon records who wrote every change and, separately, whom a statement is attributed to. Public writes must never be unauthenticated, the default binding is loopback with a Unix socket for the CLI and MCP, a browser needs to reach the API, and remote access must reuse the suite's identity integration rather than invent one ([architecture.md](../architecture.md) §8). skift already identifies callers by Unix peer credentials and by tailnet node. How does horizon authenticate each transport, and how does it keep that apart from attribution?

## Decision Drivers

- Authenticated writer, attributed subject, and inferred interpretation are distinct facts ([vision.md](../vision.md) D10).
- One identity model across the suite: skift's principals and identities are the precedent.
- A browser cannot present Unix peer credentials, so local browser access needs an explicit trust decision.
- Every transport enforces the same permissions; no client gets a stronger path.

## Considered Options

1. skift's principal model, with an explicit trusted-loopback HTTP listener for the local browser and tailnet identity for remote access.
2. Bearer tokens for every client.
3. No authentication on loopback at all.

## Decision Outcome

Chosen option: **skift's principal model with explicit local trust**, because it reuses the suite's identity integration, keeps the CLI and MCP on peer credentials, and makes the one trust assumption the browser needs visible in configuration.

- **Principals.** A principal has an ID, a kind (`user`, `agent`, or `service`), and a display name. An identity is a scheme and value mapped to one principal. Mapping is an operator act, `horizon admin bootstrap`, never an RPC. An unmapped identity is unauthenticated.
- **Unix socket.** The identity is `unix:<uid>`, read from the peer credentials of the connection (`SO_PEERCRED` on Linux, `LOCAL_PEERCRED` on macOS). Every process one user runs is the same principal. The CLI and the stdio MCP server use the socket by default.
- **Loopback HTTP, for the browser.** `horizon serve` serves the web UI and the API on a loopback HTTP listener only when configured to. Trusting it is a separate, explicit setting: when set, every request on that listener acts as the principal mapped to the server process's own uid. The listener refuses to bind a non-loopback address in trusted mode. It validates `Host` against the listener's loopback names (`127.0.0.1`, `::1`, and `localhost`) on its port, which defeats DNS rebinding, and rejects any request whose `Origin` is present and is not the served origin, which defeats cross-site requests. No CORS origin is admitted there, since a site let through would act as the server's uid; operator-configured CORS origins apply to the tailnet listener only. The documented risk is that any local process can reach a loopback port; on a shared machine, use the tailnet instead.
- **Tailnet.** For remote access the server joins the tailnet as its own node through tsnet. The identity is `tailscale:<node stable ID>` from WhoIs; a WhoIs failure is an error, never anonymous. It serves over TLS, with the certificate the tailnet issues for the node's name, and `Host` and `Origin` must match that name. Enrolment needs an auth key, which is an operator's act.
- **What a request may assert.** Clients name themselves in a request header: a client kind (`ui`, `cli`, `mcp`, `seed`) and an optional label, such as an MCP client's name. horizon records these on the ChangeSet as asserted metadata and shows them as "via", and never uses them for authorization.
- **Attribution.** `attributed_to`, decision-makers, and owners are asserted actors in the request body: a kind (`person`, `agent`, or `unknown`), a name, and an optional URI. horizon stores them as provenance and never verifies them. The authenticated writer is taken only from the transport, never from a request body.
- **Authorization.** Every mapped principal may read and write the whole instance; an instance is one organization ([ADR-008](008-what-the-first-version-leaves-out.md)).

### Consequences

- **Good**: the CLI and MCP need no credentials locally, and remote callers are identified without a token store.
- **Good**: the UI can say who wrote a change, via which client, and separately whom it was attributed to.
- **Bad**: trusted loopback extends a person's identity to every local process that can reach the port; it is off unless configured, and documented as such.
- **Bad**: an agent and its person running as the same OS user are one principal; the asserted client metadata is what tells them apart, and it is only an assertion.

## Rejected Options

### Bearer tokens for every client

- **Good**: works the same everywhere.
- **Bad**: invents a credential store, rotation, and issuance the suite does not have; skift does not use them.

### No authentication on loopback

- **Good**: zero setup.
- **Bad**: no authenticated writer to record, and any website could drive the API through the browser without `Host` and `Origin` checks.

## More Information

skift's `docs/adrs/002-connect-rpc-is-the-only-door.md` and `docs/adrs/006-provenance-not-authority.md` are the precedent. Revisit when the suite settles sign-in for hosted instances (the wiki's [hosting](https://github.com/steading-ai/wiki/blob/main/pages/hosting.md) page names identity that spans organizations as outside the components).
