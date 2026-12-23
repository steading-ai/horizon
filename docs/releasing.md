# How to cut a release

This guide shows a maintainer how to release a version of horizon: set the repository up once, choose the version, rehearse it, tag it, follow the run that publishes it, and recover when a run fails. [ADR-012](adrs/012-releases-follow-the-suite.md) has the reasons a release is built this way, and [CI](ci.md) describes each workflow.

You need push access to the repository, the [GitHub CLI](https://cli.github.com) signed in as someone who administers it, and a checkout with the tools `mise install` provides.

## Set the repository up, once

A repository that has released before has all of this. Do it for a new one, or for a fork that will publish its own releases. Each step is something a release run needs after it has published, when nothing can be added to the release, so do them all before the first tag.

1. Turn on [immutable releases](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases), and check the answer is `true`. `verify-release.yml` checks GitHub's attestation of the release, which only an immutable release has:

   ```sh
   gh api -X PUT repos/steading-ai/horizon/immutable-releases
   gh api repos/steading-ai/horizon/immutable-releases --jq .enabled
   ```

2. Create an [environment](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments) named `release` whose deployment branches and tags are limited to the branch `main` and the tags `v*`. Its only secret is the [release App's key](#release-from-a-pull-request).

3. In the Claude Console, create a service account, register GitHub Actions as a federation issuer, and write a federation rule for this repository, as [Use WIF with GitHub Actions](https://platform.claude.com/docs/en/manage-claude/wif-providers/github-actions) describes. The rule must admit the token `release-notes.yml` presents: its audience is `https://api.anthropic.com`, its job runs in the `release` environment, and its event is the `push` of a tag or a `workflow_dispatch`. Its subject carries the owner's and the repository's numeric ids, as `repo:steading-ai@<owner id>/horizon@<repository id>:environment:release`; the workflow prints the subject it presents in its log, and `gh api repos/steading-ai/horizon --jq '{id, owner: .owner.id}'` prints both ids.

4. Give the environment the four identifiers the token exchange names, as variables. None is a secret:

   ```sh
   gh variable set ANTHROPIC_FEDERATION_RULE_ID --env release --body <federation rule id>
   gh variable set ANTHROPIC_ORGANIZATION_ID --env release --body <organization id>
   gh variable set ANTHROPIC_SERVICE_ACCOUNT_ID --env release --body <service account id>
   gh variable set ANTHROPIC_WORKSPACE_ID --env release --body <workspace id>
   ```

5. Give `release.yml`'s `dispatch` job the `steading-pkgs-dispatch` GitHub App's client ID as a variable and its private key as a secret:

   ```sh
   gh variable set PKGS_DISPATCH_CLIENT_ID --body <client id>
   gh secret set PKGS_DISPATCH_PRIVATE_KEY < <private key file>
   ```

6. Add horizon to [pkgs.stead.ing](https://github.com/steading-ai/pkgs.stead.ing)'s `components.toml`, naming this repository and `.github/workflows/release.yml`, so it verifies, signs and publishes horizon's rpms.

7. Once the repository has a release, prove the token exchange with a dry run of the notes, which writes to the job summary and leaves the release as it is:

   ```sh
   gh workflow run release-notes.yml -f tag=<tag> -f dry_run=true
   ```

   A refused exchange answers HTTP 401 and nothing more. The reason is in the Claude Console's authentication history, and [workload identity federation](https://platform.claude.com/docs/en/manage-claude/workload-identity-federation) explains the terms.

## Choose the version

A person chooses the version: by merging the release pull request that names it, or by tagging it. It is a plain version, `X.Y.Z`, with no pre-release part: the version says what changed, and the channel a build is in says how proven it is. It is the tag without its `v`, and it follows [semantic versioning](https://semver.org) over the public surfaces [ADR-012](adrs/012-releases-follow-the-suite.md#the-version) declares: the Connect API, the CLI, and operator configuration. MCP tools, the database schema and Go packages are not among them.

While horizon is at 0.x, take a new minor version for a change that can break a caller of a public surface, and a patch version for anything else. A minor release may make such a change without a deprecation period; its release notes say what changed and what to do instead. `buf breaking` already fails `make lint` for a break of the contract against the last release tag, so a break there is a choice, not an accident.

To see what has changed since the last release:

```sh
git fetch --tags
git log --oneline "$(git describe --tags --abbrev=0 --match 'v*')"..main
```

## Release from a pull request

[release-please](https://github.com/googleapis/release-please) keeps a pull request open on `main`, titled `chore(main): release X.Y.Z`, whose only change is the version in `.release-please-manifest.json`. Merging it is the release: [release-please.yml](../.github/workflows/release-please.yml) tags the merged commit `vX.Y.Z`, and the tag starts [release.yml](../.github/workflows/release.yml), which does everything [below](#tag-the-release). release-please writes no changelog and no GitHub release; the notes are still `release-notes.yml`'s.

It reads the version from the commit subjects since the last release. While horizon is at 0.x, a `!` or a `BREAKING CHANGE:` footer takes a new minor version, and `feat`, `fix`, `perf` or `revert` takes a patch version, so mark a commit breaking only when it breaks something the version covers. A range with only `chore`, `ci`, `docs`, `test` or `refactor` commits opens no release pull request. To release a different version, put a `Release-As: X.Y.Z` footer in the body of a commit on `main`, which for a squash merge is the pull request's description. It must be in the last paragraph, followed by nothing but other footers, or it is ignored. Edits to a description after the merge are not read.

The workflow does nothing until the repository has a GitHub App to act as, because a tag pushed with `GITHUB_TOKEN` starts no workflow. Once per repository:

1. Install on it a GitHub App that holds write access to Contents, Pull requests and Issues, and nothing else.
2. Give the repository the App's client ID as a variable, and the `release` environment its private key as a secret:

   ```sh
   gh variable set RELEASE_APP_CLIENT_ID --body <client id>
   gh secret set RELEASE_APP_PRIVATE_KEY --env release < <private key file>
   ```

3. Add `pr-title` to the checks `main` requires, so that a title release-please cannot read cannot merge.

Tagging by hand stays available, and needs none of this. After a hand tag, set the version in `.release-please-manifest.json` to it in a pull request, or the next release pull request counts from the old one. Close any open release pull request first: it names a version chosen before your tag.

release-please.yml refuses to tag a version below one already tagged, or one that is tagged on another commit. It then fails on every push until you remove the `autorelease: pending` label from the merged release pull request it names. While the version in the manifest has no tag, as after you delete the tag of a [failed run](#if-the-run-fails), it updates no release pull request; tagging the version again resumes it.

## Rehearse it

Build what the release will upload, on your own machine, from the commit you mean to tag:

```sh
make release VERSION=<version>
```

The archives, their SBOMs, an rpm for each linux architecture, and `SHA256SUMS` land in `dist/release/`. It is the build the workflow runs.

There is no candidate tag. A release candidate is a release in `edge`: every release enters `edge` when it is published, and reaches `stable` when pkgs.stead.ing promotes it.

## Tag the release

Tag the commit you mean to release with the version, on `main` with its checks green, and push the tag:

```sh
git tag -a v<version> -m v<version> <commit>
git push origin v<version>
```

Annotate the tag, with `-a`, so that it is the one `make version` reads even when another tag sits on the same commit: the build refuses a tag that is not the version `make version` computes.

Follow the run:

```sh
gh run list --workflow release.yml --limit 1
gh run watch <run id> --exit-status
```

## What the run does

The jobs of `release.yml`, in order:

- `build` checks that the tag is a plain version, the one the Makefile computes, refuses a tree that is not as the tag left it, runs `make release`, fails if the build changed the tree, and attests each archive's provenance and SBOM and each rpm's provenance. A tag with a pre-release part fails here, before anything is built.
- `draft` refuses an incomplete set of files, or an rpm missing for either architecture, then puts every file on a draft release.
- `sign` signs the packslip manifest installers read.
- `publish` adds the manifest and publishes the draft. From here the release is immutable.
- `dispatch` starts pkgs.stead.ing's publish, so the release reaches `edge` within minutes. Nothing waits on it.
- `notes` has `release-notes.yml` replace the generated notes with written ones. Nothing waits on it.
- `verify` has `verify-release.yml` check the published release from outside, install it with mise on every platform, and install its rpm on Fedora.

## Promote or yank it

A published release is in `edge`. Promotion to `stable` is automatic, and the `pkgs.stead.ing` repository runs it, with two manual controls: promote a security fix now rather than wait, or yank a bad build from both channels. The wiki's [channels](https://github.com/steading-ai/wiki/blob/main/pages/releases.md#channels) has the rule promotion follows and what a yank does. A yank stops a build spreading but does not take it off a machine that installed it, so follow it with a fixed release, which takes the next version.

## If the run fails

**Before `publish`**, nothing is published. The run leaves the tag, and a draft release if `draft` got that far.

1. Delete the draft and its tag:

   ```sh
   gh release delete v<version> --cleanup-tag --yes
   ```

   If there is no draft, delete the tag alone:

   ```sh
   git push origin --delete v<version>
   git tag --delete v<version>
   ```

2. Fix the cause, and merge the fix.
3. Tag again. A version that was never published is still free.

**After `publish`**, the release exists and cannot change, so its version is spent: a published version is never reused, and a fix ships as the next version.

- If `notes` failed, the release keeps the notes GitHub generated. [Regenerate them](#regenerate-the-notes).
- If `dispatch` failed, pkgs.stead.ing's 15-minute schedule picks the release up anyway.
- If `verify` failed for a reason outside the release, such as a runner or a download that did not answer, run it again:

  ```sh
  gh run rerun <run id> --failed
  ```

## Regenerate the notes

`release-notes.yml` can be dispatched for any release. Read what it would write first, in the job summary of a dry run, then let it replace the release's title and notes:

```sh
gh workflow run release-notes.yml -f tag=v<version> -f dry_run=true
gh workflow run release-notes.yml -f tag=v<version>
```

A dispatched run uses the [communique.toml](../communique.toml) on `main`, whichever tag the notes are for. [communiqué](https://communique.jdx.dev) documents what that file configures.
