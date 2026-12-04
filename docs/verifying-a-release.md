# How to verify a release

This guide shows how to check that what you downloaded from a horizon release is what this repository's release workflow built, and what is inside it: an archive, an rpm, an rpm installed from pkgs.stead.ing, the release as a whole, and an SBOM.

If you install with mise's `packslip:` backend, as [How to install horizon](install.md) does, mise checks the archive for you: it verifies the release's signed manifest and pins who signed it.

You need the [GitHub CLI](https://cli.github.com), signed in, and `jq` to read an SBOM. In the commands, `<version>` is the release's version without its `v`, and `<os>_<arch>` is `linux_amd64`, `linux_arm64`, `darwin_amd64` or `darwin_arm64`.

## Check an archive

```sh
gh attestation verify horizon_<version>_<os>_<arch>.tar.gz --repo steading-ai/horizon --signer-workflow steading-ai/horizon/.github/workflows/release.yml --source-ref refs/tags/v<version>
```

It succeeds only when `release.yml` in this repository built that file from that tag. Leave `--source-ref` out to accept the workflow's build of any tag. GitHub documents the command under [artifact attestations](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations).

To rebuild it yourself and compare, check out the tag and run `make release VERSION=<version>`: every timestamp in an archive is the commit's, so the same commit builds the same bytes, and `dist/release/SHA256SUMS` matches the release's for the archives and rpms.

## Check an rpm

A release carries an rpm for `x86_64` and one for `aarch64`, named `horizon-<version>-1.<arch>.rpm`. Each holds the `horizon` that is in the linux archive for its architecture. Check one as you would an archive:

```sh
gh attestation verify horizon-<version>-1.<arch>.rpm --repo steading-ai/horizon --signer-workflow steading-ai/horizon/.github/workflows/release.yml --source-ref refs/tags/v<version> --deny-self-hosted-runners
```

`--deny-self-hosted-runners` also refuses an rpm built anywhere but a GitHub-hosted runner. The rpm has no SBOM of its own; its binary is the archive's, which has one.

## Check an rpm from pkgs.stead.ing

[pkgs.stead.ing](https://pkgs.stead.ing) serves each release's rpm signed with the Steading key, and signs it only once it has verified the release's attestation for it. Signing changes the file, so `gh attestation verify` does not know the package dnf installs; what it signed is the release's rpm, header and payload unchanged. To check that, download the release's rpm and the repository's into separate directories:

```sh
gh release download v<version> --repo steading-ai/horizon --pattern 'horizon-<version>-1.<arch>.rpm' --dir release
dnf download horizon-<version> --arch <arch> --destdir pkgs
```

Check the release's rpm as [the section above](#check-an-rpm) does, and the repository's signature with the key you imported when you added the repository:

```sh
rpm --checksig pkgs/horizon-<version>-1.<arch>.rpm
```

It prints `digests signatures OK` for a package that key signed. Then print each one's header and payload digests:

```sh
rpm -qp --qf '%{SHA256HEADER} %{PAYLOADSHA256}\n' release/horizon-<version>-1.<arch>.rpm pkgs/horizon-<version>-1.<arch>.rpm
```

The two lines are the same when the package is the release's. For the package already installed on a host, `rpm -q --qf '%{SHA256HEADER} %{PAYLOADSHA256}\n' horizon` prints its line.

## Check the release

To check GitHub's own attestation of the release, which records its tag, its commit and its assets as they were published:

```sh
gh release verify v<version> --repo steading-ai/horizon
```

To check that a file you hold is one of its assets:

```sh
gh release verify-asset v<version> <file> --repo steading-ai/horizon
```

To check every file you downloaded against the release's checksums:

```sh
sha256sum --check --ignore-missing SHA256SUMS
```

`SHA256SUMS` covers every asset but `packslip.sigstore.json`, the manifest mise reads.

## Read an SBOM

Each archive has a CycloneDX SBOM beside it, `horizon_<version>_<os>_<arch>.cdx.json`. To list every module in the binary with its version:

```sh
jq -r '.components[] | "\(.name) \(.version)"' horizon_<version>_<os>_<arch>.cdx.json
```

To find one, such as the module a vulnerability report names:

```sh
jq -r '.components[] | select(.name == "golang.org/x/crypto") | .version' horizon_<version>_<os>_<arch>.cdx.json
```

To check that the release workflow attested an SBOM for the archive, and to print the attested SBOM itself:

```sh
gh attestation verify horizon_<version>_<os>_<arch>.tar.gz --repo steading-ai/horizon --signer-workflow steading-ai/horizon/.github/workflows/release.yml --predicate-type https://cyclonedx.org/bom --format json --jq '.[0].verificationResult.statement.predicate'
```

[ADR-012](adrs/012-releases-follow-the-suite.md) records what a release contains and why it is signed this way.
