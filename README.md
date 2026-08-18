# Pulumi Observe provider

[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE)

Manage [Observe](https://www.observeinc.com/) monitors, datasets, dashboards and
RBAC as code, from TypeScript, Python, Go, C#, Java or YAML.

```typescript
const creditBurn = new observe.MonitorV2("credit-burn", {
    ruleKind: "threshold",
    inputs: { usage: usageMetrics.oid },
    lookbackTime: "10m0s",
    stages: [{
        pipeline: `align 1m, frame(back: 1h), A_credits_sum:sum(m("credits_adhoc_query"))
aggregate A_credits_sum:sum(A_credits_sum), group_by(^Dashboard...)`,
    }],
    groupings: [{ linkColumn: { name: "Dashboard" } }],
    rules: [{
        level: "error",
        threshold: {
            aggregation: "all_of",
            valueColumnName: "A_credits_sum",
            compareValues: [{ compareFn: "greater", valueFloat64: 100 }],
        },
    }],
});
```

Complete programs in all five languages are in [`examples/`](examples).

## Installing

> [!NOTE]
> This package is not yet published to the Pulumi Registry. Until it is, build it
> from source with the instructions under [Developing](#developing).

Once published:

```bash
npm install @pulumi/observe                # Node.js
pip install pulumi-observe                 # Python
go get github.com/pulumi/pulumi-observe/sdk/go/observe   # Go
dotnet add package Pulumi.Observe          # .NET
```

## Configuring

Observe authenticates with a **two-part bearer credential**:
`Authorization: Bearer <customerid> <token>`. The customer ID also selects the
API hostname (`https://<customerid>.observeinc.com`), so it is required under
every authentication mode.

```bash
pulumi config set observe:customer 180002000001
pulumi config set --secret observe:apiToken "$OBSERVE_API_TOKEN"
```

Prefer a **service account** token over a user token: user tokens stop working
when the user who created them is disabled.

| Setting | Environment variable | Notes |
| --- | --- | --- |
| `observe:customer` | `OBSERVE_CUSTOMER` | Required. Also selects the API host. |
| `observe:apiToken` | `OBSERVE_API_TOKEN` | Secret. Recommended credential. |
| `observe:domain` | `OBSERVE_DOMAIN` | Defaults to `observeinc.com`. |
| `observe:userEmail` / `observe:userPassword` | `OBSERVE_USER_EMAIL` / `OBSERVE_USER_PASSWORD` | Secret. Discouraged in CI. |
| `observe:oauth2` | `OBSERVE_OAUTH2_*` | OAuth2 M2M and OIDC / Workload Identity. |
| `observe:retryCount`, `observe:retryWait`, `observe:httpClientTimeout` | `OBSERVE_RETRY_COUNT`, `OBSERVE_RETRY_WAIT`, `OBSERVE_HTTP_CLIENT_TIMEOUT` | Transport tuning. |

Full details, including the OIDC flow for GitHub Actions and Kubernetes, are in
[docs/installation-configuration.md](docs/installation-configuration.md).

## Documentation

- [Technical design](docs/DESIGN.md) — why this is a bridged provider, the
  mapping decisions, the testing strategy, and known upstream issues.
- [Installation and configuration](docs/installation-configuration.md)
- [Examples](examples)
- Upstream resource reference:
  [`observeinc/observe` on the Terraform Registry](https://registry.terraform.io/providers/observeinc/observe/latest/docs)

## How it works

This is a **bridged** provider. It wraps
[`observeinc/terraform-provider-observe`](https://github.com/observeinc/terraform-provider-observe)
with [`pulumi-terraform-bridge`](https://github.com/pulumi/pulumi-terraform-bridge),
the same way [`pulumi-datadog`](https://github.com/pulumi/pulumi-datadog) wraps
Datadog's Terraform provider. Observe's own provider stays the source of truth
for the API; this repository owns the Pulumi mapping, the generated schema, the
SDKs, and the tests that keep the public surface stable.

The upstream provider is a git submodule at [`upstream/`](upstream), pinned to a
release tag (currently `v0.14.66`).

All 46 upstream resources and 28 data sources are exposed, including
`MonitorV2`, `MonitorV2Action`, `Dataset`, `Dashboard`, `Channel` and the RBAC
resources.

## Developing

Requires Go 1.24+ and the [Pulumi CLI](https://www.pulumi.com/docs/install/).

```bash
git clone --recurse-submodules https://github.com/pulumi/pulumi-observe
cd pulumi-observe
make provider          # generate the schema and build the provider binary
make test              # run the full test suite
make build_sdks        # generate SDKs for all five languages
```

Generated SDKs are not committed; `make build_sdks` reproduces them from the
committed `provider/cmd/pulumi-resource-observe/schema.json`.

### Testing

The suite runs with no Observe account, no credentials and no network:

```bash
make test
```

Three levels, described in full in [docs/DESIGN.md §6](docs/DESIGN.md#6-testing-strategy):

1. **Schema contract** — token names, required inputs, secret marking,
   environment fallbacks, and a check that no resource, function or type name
   collides in the generated SDKs.
2. **Mock API lifecycle** — Check → Create → Read → Diff → Update → Delete driven
   through the real bridge against an in-process stand-in for Observe's GraphQL
   API ([`provider/pkg/observemock`](provider/pkg/observemock)), asserting the
   bearer header format, GraphQL operation names, and error propagation.
3. **Golden gRPC replays** — recorded `pulumirpc` traffic pinning that an
   unchanged monitor produces no diff and that a description change is an update
   rather than a replace.

### Upgrading the upstream provider

```bash
cd upstream && git fetch --tags && git checkout vX.Y.Z && cd ..
make tfgen              # regenerate schema.json and bridge-metadata.json
make test               # TestUpstreamResourceCoverage will flag new resources
git diff provider/cmd/pulumi-resource-observe/schema.json
```

Review the schema diff before committing: it is the public API.

## Status

Pre-1.0. The mapping is complete and tested, but token and property names are not
yet frozen. See [docs/DESIGN.md §9](docs/DESIGN.md#9-open-questions-for-the-pulumi-review)
for the open questions ahead of a 1.0 commitment.

## License

Apache 2.0 — see [LICENSE](LICENSE).

The bridged upstream provider,
[`observeinc/terraform-provider-observe`](https://github.com/observeinc/terraform-provider-observe),
is licensed MPL-2.0 and is included as a git submodule; it is not redistributed
in this repository's source tree.
