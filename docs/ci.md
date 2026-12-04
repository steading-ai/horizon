# CI

What each workflow under `.github/workflows` does, where it runs, and how the repository keeps what it pins current.

## Workflows

[check.yml](../.github/workflows/check.yml) runs on every pull request and every push to `main`, as two jobs side by side. `check` runs `make lint`, then `make test`: every spec, including the ones that need PostgreSQL, through testcontainers on the runner's Docker, and the acceptance scenarios against the built binary. `browser` runs `make test-web`: the Playwright specs in a container that podman builds and runs, against a real server and database. Tools come from `mise.toml` through `jdx/mise-action`, so the versions are the ones a developer runs. The runner ships podman's command but not its API socket, so the workflow points `DOCKER_HOST` at the runner's Docker for testcontainers, and the specs that run `pg_dump` and Playwright call podman directly.

`make lint` is `hk check --all`: every step in `hk.pkl`, side by side, the same checks a developer runs. Among them, [jactionlint](https://github.com/jdx/jactionlint) reads the workflows: their syntax, expressions and shell, and the mistakes that make a workflow exploitable, such as template injection, persisted credentials and over-broad permissions. The root specs hold every workflow to the rest: it declares its default permissions, which grant no more than read, so a job that writes asks for that itself; each job has a timeout, every checkout leaves no token behind, and every action it uses is the one `actions.lock` pins.

[actions-lock.yml](../.github/workflows/actions-lock.yml) runs on every pull request and every push to `main`: `gh actions-lock --verify` fails when [actions.lock](../.github/workflows/actions.lock), which pins the commit behind every action the workflows use, no longer matches them or pins a commit that no longer verifies upstream. `gh actions-lock` rewrites it, and Renovate regenerates it with each action it updates.

## Dependency updates

Renovate ([renovate.json5](../renovate.json5)) opens a pull request when something the repository pins has a newer release:

- the Go modules `go.mod` requires, with `go mod tidy` on every update, and a major update rewriting the imports to the module's new path;
- the tools in `mise.toml`, with `mise.lock`;
- the Go toolchain, pinned in `mise.toml` and as `go.mod`'s `go` directive, moved in one pull request;
- the web UI's packages, with `web/pnpm-lock.yaml`;
- the PostgreSQL image, pinned in `compose.yaml` and in `internal/testsupport/postgres.go`, moved in one pull request with its digest;
- the browser image's Node, which is the one `mise.toml` installs, the Playwright it installs, which is the one `web/package.json` pins, and pnpm, which `mise.toml` installs and `web/package.json` names, each moved with its twin;
- the hk release `hk.pkl` names, with the hk in `mise.toml`;
- the GitHub Actions the workflows use, with `actions.lock`, and the `gh-actions-lock` release `actions-lock.yml` installs.

An update merges by itself once every check on its pull request has passed, which is `check.yml` and `actions-lock.yml`. One that fails a check waits for a person: a buf or sqlc release that changes the generated code fails `make lint` until someone runs `make generate` on the branch. A release from the Go module proxy or from GitHub is proposed three days after it is published; a new image digest and a vulnerability fix are proposed at once. The cooldown and the merge rule come from the preset the configuration extends, [ivy/renovate-config](https://github.com/ivy/renovate-config).

## Runners

`check.yml` runs on [Blacksmith](https://docs.blacksmith.sh) runners with 8 vCPUs. Blacksmith keeps the Go build cache and the Docker images a job pulls through Docker between runs, which covers testcontainers' PostgreSQL. The workflow adds [sticky disks](https://docs.blacksmith.sh/blacksmith-caching/dependencies-sticky-disks) for the mise tools, the Go module cache, golangci-lint's cache, pnpm's store, and podman's image store, which holds the PostgreSQL image `pg_dump` runs from and the Playwright image the browser specs build, so neither is pulled or built again while its pin is unchanged.

Every other workflow runs on GitHub's own runners.
