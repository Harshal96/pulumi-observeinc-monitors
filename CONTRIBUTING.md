# Contributing

Thanks for helping out. This provider is generated from
[`observeinc/terraform-provider-observe`](https://github.com/observeinc/terraform-provider-observe),
so where a change belongs depends on what it is.

## Where does my change go?

| Symptom | Where to fix it |
| --- | --- |
| A resource is missing, or a field does not exist | Upstream. Open an issue on `observeinc/terraform-provider-observe`. |
| Observe rejects a valid configuration | Upstream. |
| A property has an awkward Pulumi name, or a type collides | Here, in `provider/resources.go`. |
| A description is missing from the docs | Here, in `provider/docs.go` — but only if upstream leaves it blank. |
| An SDK does not compile | Here. Almost always a token or nested-type name collision. |
| A `pulumi up` on unchanged infrastructure shows a diff | Here first; add a golden replay, then look upstream. |

## Setup

Requires Go 1.24+ and the [Pulumi CLI](https://www.pulumi.com/docs/install/).

```bash
git clone --recurse-submodules https://github.com/Harshal96/pulumi-observeinc-monitors
cd pulumi-observeinc-monitors
make provider
make test
```

If you cloned without `--recurse-submodules`:

```bash
git submodule update --init --recursive
```

## The loop

Editing the mapping in `provider/resources.go` means regenerating the schema:

```bash
make tfgen     # rewrites provider/cmd/pulumi-resource-observe/schema.json
make test
```

`schema.json` is committed on purpose. It is the public API: the Pulumi Registry
renders it and every SDK is generated from it, so it gets reviewed like source.
CI runs `make tfgen_check`, which fails if the committed schema has drifted from
`resources.go`.

## Tests

The suite needs no Observe account, no credentials and no network.

```bash
make test          # everything
make test_short    # skips the slower cases
```

Three levels — see [docs/DESIGN.md §6](docs/DESIGN.md#6-testing-strategy) for what
each one is for:

- `provider/resources_test.go` — schema contract.
- `provider/lifecycle_test.go` + `provider/pkg/observemock` — full CRUD against an
  in-process mock of Observe's GraphQL API.
- `provider/replay_test.go` + `provider/testdata` — golden gRPC replays.

### A rule about `observemock`

`observemock.Start` takes over `http.DefaultTransport` for the whole process,
because the upstream client builds its base URL from `customer` and `domain` and
offers no endpoint override. **Tests that call it must not call `t.Parallel()`.**
`Start` holds a mutex so that a mistake blocks rather than producing cross-talk
between servers, which is exactly the bug that motivated the mutex.

### Changing golden fixtures

```bash
make record_golden
git diff provider/testdata
```

Read that diff. These fixtures encode whether a change to a monitor is an update
or a replacement, and getting that wrong deletes live alerting configuration.

## Adding a resource mapping

1. Add the entry to `resourceInfo()` or `dataSourceInfo()` in
   `provider/resources.go`.
2. `make tfgen`.
3. If `TestNoResourceTypeNameCollisions` fails, rename the offending property.
   Resources, functions and types share one namespace per module in the Go, C#
   and Java SDKs.
4. If `TestUpstreamResourceCoverage` fails, you have picked up new upstream
   resources — review them, then update the counts.
5. `make build_sdks` and confirm at least the Go and Java SDKs generate. Java's
   generator aborts on duplicate class names, so it is a useful canary.

## Upgrading upstream

```bash
cd upstream && git fetch --tags && git checkout vX.Y.Z && cd ..
make tfgen
make test
git diff provider/cmd/pulumi-resource-observe/schema.json
```

Commit the submodule bump and the regenerated schema together.

## Style

- `make fmt` before committing; `make lint` must pass.
- Comment the *why*, not the *what*. Every override in `resources.go` should say
  what breaks without it.
- New behaviour needs a test that fails without the change.

## Code of conduct

See [CODE-OF-CONDUCT.md](CODE-OF-CONDUCT.md).
