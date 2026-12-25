# Plainbase collector

The Plainbase collector takes a read-only snapshot of PostgreSQL catalog and
statistics data for a Plainbase health check. It writes a local JSON file or
prints to stdout; it does not upload anything. The evaluation rules and PDF
report generator are not part of this source repository.

## Inspect and build

Review the [embedded SQL](collector/sql/), [collector implementation](collector/),
and [output schema](schemas/collector-output.v1.schema.json). With Go 1.27.x
installed, build and print all embedded SQL without connecting to PostgreSQL:

```sh
cd collector
go build ./cmd/plainbase-collect
./plainbase-collect --dry-run
```

See the [supported PostgreSQL versions](docs/versions.md). A database
administrator can provision the optional monitoring login using
`psql -f docs/create-role.sql` from the repository root. Review collected output
before sharing it.

## Verify a release

Obtain the collector binary, `SHA256SUMS.txt`, and
`plainbase-collect_<version>.sbom.spdx.json` from the same release in this
repository’s **Releases** section.
Put all six binaries alongside the manifest to check every file:

```sh
sha256sum -c SHA256SUMS.txt
# On macOS:
shasum -a 256 -c SHA256SUMS.txt
```

If you only downloaded one binary, run `sha256sum <binary>` (or
`shasum -a 256 <binary>`) and compare the digest with that filename's entry.
Use the SPDX JSON to inspect the packages and versions that went into the
build; the SBOM is not a signature.
