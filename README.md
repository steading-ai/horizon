# horizon

What you're exploring, what you want to achieve or maintain, and where you've chosen to invest.

horizon is [Steading](https://stead.ing/)'s component for exploration, strategic direction, and ambitious goal pursuit. It keeps interests, inquiries, possibilities, outcomes, strategies, and commitments, with the decisions, evidence, and assessments around them, so a person and their agents can recover the big picture quickly and change direction. Exploration stands on its own: an inquiry can end in understanding, and a possibility can stay unadopted, without either turning into work.

One Connect-RPC contract serves a web UI built into the binary, a CLI, and MCP tools for agents. Intelligence comes from the agent you bring; horizon needs no model to show your direction. Actionable work belongs in [skift](https://github.com/steading-ai/skift).

## Status

horizon's first version is complete against its [design](docs/): the service, the web UI built into it, the CLI, and the MCP tools. Every requirement and acceptance scenario has its evidence in [the coverage report](docs/coverage.md), which also lists the checks this environment could not run, such as macOS, and the limitations that remain. Releases are published on [GitHub](https://github.com/steading-ai/horizon/releases), attested and signed, for Linux and macOS, with rpms through [pkgs.stead.ing](https://pkgs.stead.ing). A schema change migrates from every release tag, and `buf breaking` holds the contract to the last one.

horizon's concept is on trial: Steading hasn't decided to keep it, and lived use will decide. Until then, the repository carries the [`experimental` topic](https://github.com/steading-ai/wiki/blob/main/pages/repositories.md#topics). The wiki's [horizon page](https://github.com/steading-ai/wiki/blob/main/pages/horizon.md#status) says what the trial judges.

## Documentation

To understand what it is:

- [Vision and decisions](docs/vision.md)
- [Requirements](docs/requirements.md)
- [Research rationale](docs/rationale.md)

To run it or work in it:

- [How to install horizon](docs/install.md): a server, the CLI on Linux or macOS over a tailnet, and your agent
- [Operating horizon](docs/operating.md): from a clean checkout to a running instance, and its backups
- [Coverage](docs/coverage.md): what is implemented, the evidence for it, and what remains, with [screenshots](docs/screenshots/README.md)
- [Working in horizon as an agent](docs/agents.md), with the [Claude Code plugin](plugin/horizon/README.md)
- [The CLI](docs/cli.md) and [its configuration](docs/configuration.md)
- [Recovery](docs/recovery.md) and the [export format](docs/export-format.md)
- [CI](docs/ci.md): the workflows, and how dependencies stay current
- [How to cut a release](docs/releasing.md), and [how to verify one](docs/verifying-a-release.md)

To look something up:

- [Domain model](docs/domain-model.md)
- [API and agent tools](docs/api.md)
- [Architecture](docs/architecture.md), and the [decision records](docs/adrs/)
- [UX design](docs/ux.md)
- [Acceptance scenarios](docs/acceptance.md), and the [demo walkthrough](docs/demo.md)

[AGENTS.md](AGENTS.md) is the map for contributors and their agents.

## Contributing

horizon is built in the open in the [steading-ai](https://github.com/steading-ai) organization, and any maintainer there can merge. Before you spend tokens on a contribution, start with an issue or a discussion on [Discord](https://discord.gg/BjCu2vHgX4). Steading's wiki says how to [contribute](https://github.com/steading-ai/wiki/blob/main/pages/contributing.md) and how [decisions are made](https://github.com/steading-ai/wiki/blob/main/pages/governance.md).

## License

horizon is released under the [ISC license](LICENSE.md).
