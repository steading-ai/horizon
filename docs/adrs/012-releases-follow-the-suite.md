---
status: "accepted"
date: 2026-12-03
---

# Releases follow the suite: plain versions, attested and immutable, through pkgs.stead.ing

## Context and Problem Statement

horizon is about to be released for the first time, to people who should not have to trust its author: as archives for Linux and macOS, as rpms through the suite's package repository, and to agents through mise. The wiki's [releases](https://github.com/steading-ai/wiki/blob/main/pages/releases.md) and [packages](https://github.com/steading-ai/wiki/blob/main/pages/packages.md) pages set the suite's rules, and skift's [ADR-011](https://github.com/steading-ai/skift/blob/main/docs/adrs/011-releases-are-immutable-and-attested.md), [ADR-014](https://github.com/steading-ai/skift/blob/main/docs/adrs/014-what-the-version-covers.md) and [ADR-017](https://github.com/steading-ai/skift/blob/main/docs/adrs/017-release-channels-and-packages.md) build them. What does a horizon release consist of, what does its version promise, and where does horizon differ from skift?

## Decision Drivers

- A stranger can check any artifact against the workflow and the commit that built it, with no key or model credential stored in CI.
- A published release never changes, so it is complete before it is published.
- The version says what changed in the public API, and a channel says how proven a build is.
- A release is rehearsed on a laptop with the same `make` target the workflow runs.
- One answer serves the suite: horizon joins skift's machinery rather than designing its own ([ADR-007](007-following-the-wiki-where-skift-differs.md)).

## Considered Options

1. Release as skift does, leaving out what horizon does not ship
2. A lighter release: archives and checksums from the workflow, no attestations, packages or notes

## Decision Outcome

Chosen option: **release as skift does, leaving out what horizon does not ship**, because the suite's guarantees hold only if every component keeps them, and skift has already built and proven the machinery.

### The version

A pushed tag `vX.Y.Z` is the only event that makes a release; its version is the tag without the `v`, and the Makefile computes it. Every release is a plain version with no pre-release part, and is never a GitHub prerelease: a candidate is a release in the `edge` channel. A person chooses the version. They push the tag, or they merge the release pull request that names it, and a workflow pushes the tag ([How to cut a release](../releasing.md#release-from-a-pull-request)).

The version covers horizon's public API, as the wiki defines it:

- **The Connect-RPC API**, `proto/horizon/v1`: its binary encoding, its JSON field and enum names, and its behaviour, as [api.md](../api.md) states it.
- **The CLI**: its commands, flags, exit codes, `HORIZON_*` environment variables, and its JSON output. Text output is for people and may change.
- **Operator configuration**: every setting [configuration.md](../configuration.md) lists, the systemd unit, `/etc/horizon/env`, and what the tailnet must offer the node.

MCP tools, the database schema, and Go packages are not public, and may change in any release. Before 1.0, a change that can break a caller of a public surface takes a new minor version, with no deprecation period, and its release notes say what changed and what to do instead; anything else takes a patch version.

The first published release is 0.2.0. The `v0.1.0` tag marks the first version complete against the design, on a commit with no release workflow, and was never published. Since it, `horizon serve` refuses a tailnet that gives the node no HTTPS certificate, which breaks an operator's configuration, so the first release is a minor version past it.

### What a release carries

`make release` runs goreleaser with publishing skipped, after building the web UI once into the directory every binary embeds ([ADR-005](005-web-ui-in-the-binary.md)). It compiles `horizon` for linux/amd64, linux/arm64, darwin/amd64 and darwin/arm64 with `CGO_ENABLED=0` and `-trimpath`. Every timestamp is the commit's, so a build depends only on the commit. The release carries exactly:

| Asset | What it is |
|---|---|
| `horizon_<version>_<os>_<arch>.tar.gz` | `horizon`, `README.md` and `LICENSE.md`, owned by root, every mtime the commit's. One per platform |
| `horizon_<version>_<os>_<arch>.cdx.json` | The archive's CycloneDX SBOM, from syft. One per platform |
| `horizon-<version>-1.<arch>.rpm` | The package for Fedora, for `x86_64` and `aarch64`, holding the binary from the linux archive for its architecture: `packaging/nfpm.yaml` around the very bytes the release attests |
| `SHA256SUMS` | The sha256 of every other asset but the manifest |
| `packslip.sigstore.json` | The signed manifest installers read |

The binary embeds no fallback CA roots: horizon ships no image, and every system it runs on has its own.

### Signing, publication and notes

The release workflow attests each archive's provenance and SBOM and each rpm's provenance as [GitHub artifact attestations](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations), puts every asset on a draft, signs a [packslip](https://packslip.dev) manifest that also declares horizon's agent skill, and only then publishes. [Immutable releases](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases) are on, so a version that fails after publication is spent, and the fix is the next version. Each job holds only the permissions its work needs, and the two that write the release run nothing but `gh`.

After publication the workflow starts pkgs.stead.ing's publish, which verifies each rpm's attestation against this repository's release workflow, signs it with the Steading key, and puts it in `edge`; promotion to `stable` and yanking are pkgs.stead.ing's. [communiqué](https://communique.jdx.dev) then writes the notes with Claude, authenticating by [workload identity federation](https://platform.claude.com/docs/en/manage-claude/workload-identity-federation), so the repository stores no model credential; a failure there leaves the notes GitHub generated. Last, a workflow verifies the published release from outside and installs it with mise on every platform and with dnf on Fedora.

Every action is pinned by commit in `actions.lock`, arbitre lints the workflows, and Renovate keeps every pin current. [CI](../ci.md) describes each workflow.

### Before an upgrade migrates

Once a host follows pkgs.stead.ing, dnf-automatic upgrades horizon with nobody watching, and the upgraded unit migrates the database as it starts. So, as the wiki's [snapshots](https://github.com/steading-ai/wiki/blob/main/pages/releases.md#snapshots) rule and skift's [ADR-018](https://github.com/steading-ai/skift/blob/main/docs/adrs/018-unattended-upgrades.md) have it, the rpm's pre-install step has the installed, older binary take a snapshot first, and a failed snapshot fails the transaction, so the older release goes on running and the next run of dnf-automatic tries again.

- **The step.** It creates the `horizon` account before any file lands, with the line `packaging/sysusers.d/horizon.conf` declares. On an upgrade it reads `HORIZON_DATABASE_URL` from `/etc/horizon/env` as text, never running the file, and runs `horizon admin snapshot --dir /var/lib/horizon/backups --if-behind <schema>` as the `horizon` user, handing it the URL on stdin so the password never appears in a process's arguments or environment. `<schema>` is the newest migration the incoming binary carries, which the Makefile writes in with the version when it renders the step.
- **When it takes none.** A first install takes no snapshot. An upgrade goes ahead without one, and says so to dnf and to the journal as `horizon-upgrade`, when the settings name no database, or when the installed binary's snapshot command has no `--if-behind`, as 0.1.0's has not. `--if-behind` itself skips, saying why, when the database is already at that schema, so an upgrade that migrates nothing writes nothing, and when horizon has never migrated the database.
- **Retention.** `admin snapshot --dir` names each file `horizon-snapshot-<UTC time>-schema<version>.zip`, mode 0600 in a 0700 directory, and once the new one is in place removes all but the `--keep` newest, five by default; a failed snapshot removes nothing. horizon prunes in the command rather than in the service, as skift does, because the command is what writes them and horizon has no background jobs to run it.
- **The way back** is `horizon admin restore` from that directory with the older release reinstalled, as [recovery](../recovery.md#upgrades) describes. Nothing restores on its own.

### Where horizon differs from skift

- **No image and no compose file.** horizon runs as an rpm's system unit or as a binary; nothing deploys it as a container. Its entry in pkgs.stead.ing names no image, so promotion moves no image tags.
- **The web UI is in every binary**, built before goreleaser runs, and the specs and the outside verification both check it is there.
- **One agent skill**, `plugin/horizon/skills/horizon`, declared in the manifest.

### Consequences

- **Good**: Anyone can check an archive or an rpm against the workflow and the tag that built it, and rebuild a tag to compare bytes.
- **Good**: Fedora hosts upgrade through dnf from a verified, signed repository, in the channel they choose, with nothing new for horizon to run.
- **Good**: macOS and Linux users and their agents install with one mise command that verifies the manifest and its signer.
- **Bad**: A release that fails after publication cannot be repaired, only superseded.
- **Bad**: Before 1.0 a script or deployment can break on any minor upgrade; the release notes are its only warning.
- **Neutral**: Every release is GitHub's latest the moment it is published, so an installer that takes the newest release, such as mise, follows `edge` rather than `stable`.

## Rejected Options

### A lighter release

Archives and checksums uploaded by the workflow, without attestations, packages or written notes.

- **Good**: Less to build and maintain.
- **Bad**: Nothing would let a stranger check what they downloaded, pkgs.stead.ing would have no attestation to verify before signing, and horizon would be the one component whose upgrades are not unattended. It would also be a second release design for the suite to maintain.
