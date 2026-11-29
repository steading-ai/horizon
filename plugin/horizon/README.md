# horizon plugin

Registers horizon's MCP server and ships a skill teaching an agent to work in horizon: orienting within bounds, authoring safely, keeping attribution honest, reconciling a conversation, and working beside skift.

## What it installs

| Component | Path | Effect |
| --- | --- | --- |
| MCP server | `.mcp.json` | a `horizon` server, run as `horizon mcp` over stdio |
| Skill | `skills/horizon/SKILL.md` | `horizon:horizon`, model-invoked when the conversation concerns a person's exploration, outcomes, strategies, or commitments in horizon |

## Installing

The repository is its own marketplace. From a checkout:

```sh
claude plugin marketplace add "$PWD"
claude plugin install horizon@horizon
```

## Requirements

`horizon` must be on `PATH` and able to reach a running service: `horizon serve` on this machine, or one reached with `--address` or `HORIZON_ADDRESS`. The plugin does not install or build it; the [operator guide](../../docs/operating.md) covers building, serving, and mapping your uid. A caller whose identity maps to no principal is refused as unauthenticated, which an operator fixes with `horizon admin bootstrap`.

Check before installing, and again after:

```sh
horizon doctor
horizon capabilities
```

## If you already registered `horizon mcp` by hand

The plugin's server is registered beside any you configured yourself, not instead of it, so a session would carry two copies of the same tools. Remove one registration.

## Tool names

The tools are derived from horizon's contract, one per procedure, and their names are not a stable interface. The skill names none: it teaches the workflows and how to find the tool for each from the tool list. The [agent guide](../../docs/agents.md) is the same material at length.
