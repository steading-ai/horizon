# How to install horizon

This guide sets horizon up from a release: one server on a Linux host, the `horizon` CLI on each of your machines, Linux or macOS, reaching it over a [Tailscale](https://tailscale.com/docs) tailnet, and horizon's MCP server in your agent harness. It ends with `horizon doctor`, which checks a machine the way a new shell and a new agent session will find it.

Each step points at the other tool's own documentation for anything that isn't horizon. To build horizon from a checkout instead, [Operating horizon](operating.md) starts there.

## Run the server

One server holds your direction for every machine. It needs PostgreSQL and, to be reachable from your other devices, a tailnet with [MagicDNS](https://tailscale.com/docs/features/magicdns) and [HTTPS certificates](https://tailscale.com/docs/how-to/set-up-https-certificates) turned on.

On a Fedora host, install it from [pkgs.stead.ing](https://pkgs.stead.ing), Steading's package repository, which keeps it current. Download the signing key and print its fingerprint:

```sh
curl -fsSLO https://pkgs.stead.ing/RPM-GPG-KEY-steading
gpg --show-keys RPM-GPG-KEY-steading
```

It must be `9C08AF55275334E2D86259174F5C40EB80780443`. If it is any other, stop. Otherwise import the key, add the repository, and install horizon:

```sh
sudo rpm --import RPM-GPG-KEY-steading
sudo dnf install --setopt=localpkg_gpgcheck=1 https://pkgs.stead.ing/steading-release.noarch.rpm
sudo dnf install horizon
```

The repository's `steading` channel, enabled by default, gets a release two days after it is published; `steading-edge` gets it at once. The [package section of Operating horizon](operating.md#install-the-package) says what the package installs. Create a PostgreSQL database and a role that owns it, and set `HORIZON_DATABASE_URL` in `/etc/horizon/env` to its URL: the unit migrates that database before it serves, and starts again every five seconds until it can. To join the tailnet, set `HORIZON_TAILNET_HOSTNAME` (for example `horizon`) and `TS_AUTHKEY` in `/etc/horizon/env`, with `HORIZON_TAILNET_TAGS` when the key requires tags, then start it:

```sh
sudo systemctl enable --now horizon.service
```

On any other Linux host, install the CLI as [the next section](#install-the-cli) describes, which is also the server, and run `horizon serve` under your own service manager as [Operating horizon](operating.md#serve-it) describes.

Map your own uid on the server, so the CLI there acts as you, and note the principal it prints. The CLI there reaches the service on its socket, which only the `horizon` group may open, so add yourself to it too; that takes effect at your next login:

```sh
sudo systemd-run --uid=horizon -p EnvironmentFile=/etc/horizon/env --wait --pipe \
  horizon admin bootstrap --uid "$(id -u)" --name "$(id -un)"
sudo usermod -aG horizon "$(id -un)"
```

## Install the CLI

On each machine you will use horizon from, Linux or macOS. The CLI is also the MCP server, so an agent harness needs `horizon` on `PATH` too. Install [mise](https://mise.jdx.dev/getting-started.html) if you don't have it, then:

```sh
mise use -g packslip:github.com/steading-ai/horizon
```

mise's [packslip backend](https://mise.jdx.dev/dev-tools/backends/packslip.html) verifies the release's signed manifest and pins who signed it, and installs horizon's agent skill with it. `mise use -g github:steading-ai/horizon` installs the same archive through its [github backend](https://mise.jdx.dev/dev-tools/backends/github.html).

mise holds a release back until it is a day old, which is its [minimum release age](https://mise.jdx.dev/configuration/settings.html#minimum_release_age), so on the day of a release this command installs the one before it, or fails if there is none. To install a release sooner, name it:

```sh
mise use -g packslip:github.com/steading-ai/horizon@<version>
```

mise puts installed tools on `PATH` only once it is activated in your shell. An interactive shell needs [`mise activate`](https://mise.jdx.dev/getting-started.html#activate-mise); an agent harness and anything else that starts `horizon` outside one needs mise's [shims](https://mise.jdx.dev/dev-tools/shims.html) on `PATH` as well.

Confirm it runs:

```sh
horizon version
```

A release's archives are on its [release page](https://github.com/steading-ai/horizon/releases) for any other route; [How to verify a release](verifying-a-release.md) checks one by hand.

## Map the machine

The server serves a device on the tailnet only once an operator has mapped its node. On the machine, print its node's stable ID with the [Tailscale CLI](https://tailscale.com/docs/reference/tailscale-cli), which on macOS is inside the Tailscale app unless you installed it on `PATH`, and [jq](https://jqlang.org), which mise installs with `mise use -g jq`:

```sh
tailscale status --json | jq -r .Self.ID
```

On the server, map that ID to the principal you created for yourself, so every device of yours acts as one person:

```sh
sudo systemd-run --uid=horizon -p EnvironmentFile=/etc/horizon/env --wait --pipe \
  horizon admin bootstrap --tailnet-node <stable id> --principal <principal id>
```

Leave `--principal` out to make the device a principal of its own, and add `--kind agent` for a machine where only agents run. Mapping a node twice changes nothing.

## Point the CLI at the server

Put the server's address in `~/.config/horizon/config.json`, or under `$XDG_CONFIG_HOME` where that is set, so every process reads it, including an MCP server a harness starts:

```json
{"address": "https://horizon.example.ts.net"}
```

`horizon` is the server's `HORIZON_TAILNET_HOSTNAME` and `example.ts.net` stands for your [tailnet's name](https://tailscale.com/docs/features/magicdns). The tailnet's [access rules](https://tailscale.com/docs/features/access-control) must let the machine reach the server on port 443. `HORIZON_ADDRESS` sets the same for one shell and overrides the file, and `--address` for one command.

Confirm the CLI reaches the server and knows you:

```sh
horizon capabilities
```

An `unauthenticated` error saying the identity `maps to no principal` means this machine's node is not mapped: map it as [above](#map-the-machine). Open the same address in a browser for the web UI.

## Connect your agent

`horizon mcp` serves horizon's MCP tools over stdio, reaching the server exactly as the CLI does. [Working in horizon as an agent](agents.md) describes what an agent does with them.

For Claude Code, install the plugin, which registers the server and carries the skill:

```sh
claude plugin marketplace add steading-ai/horizon
claude plugin install horizon@horizon
```

Start a new session afterwards. Claude Code documents plugins under [Discover and install plugins](https://code.claude.com/docs/en/discover-plugins).

For another harness, register the command `horizon mcp` under the name `horizon`, and link the skill mise installed into the directory your harness reads skills from:

```sh
mise skills sync --dir <skills directory>
```

## Check the machine

```sh
horizon doctor
```

`doctor` checks the configuration, whether the server answers and who it says you are, and whether this binary carries the web UI, and prints a fix beside anything that fails. Run it from the shell, and once from your agent, which may start `horizon` with a different `PATH` and environment.
