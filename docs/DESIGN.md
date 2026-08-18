# pulumi-observe — technical design

Status: proposed for donation to the Pulumi organization.
Package name: `observe`. Repository name: `pulumi-observe`.

---

## 1. Goal

Let people declare Observe monitors — and the rest of an Observe tenant — as
Pulumi resources in TypeScript, Python, Go, C#, Java or YAML, with the same
lifecycle guarantees Pulumi users expect everywhere else: previews that tell the
truth, in-place updates where the API supports them, and no spurious diffs on
unchanged infrastructure.

The reference point for the shape of this project is
[`pulumi/pulumi-datadog`](https://github.com/pulumi/pulumi-datadog): a Pulumi
package for a monitoring vendor, maintained by Pulumi, published to the Registry,
and generated from that vendor's Terraform provider.

## 2. Why this is a bridged provider, not a hand-written one

`pulumi-datadog` does not talk to the Datadog API. It wraps
`DataDog/terraform-provider-datadog` with
[`pulumi-terraform-bridge`](https://github.com/pulumi/pulumi-terraform-bridge),
which translates a Terraform provider's schema and CRUD handlers into a Pulumi
resource provider at runtime. Nearly every provider in the `pulumi/` organization
is built this way.

Observe maintains
[`observeinc/terraform-provider-observe`](https://github.com/observeinc/terraform-provider-observe)
(MPL-2.0, actively released — v0.14.66 at the time of writing). It already
implements 46 resources and 28 data sources against Observe's GraphQL meta API,
including `observe_monitor_v2` and `observe_monitor_v2_action`.

So the design decision is not "how do we implement Observe monitors" but "do we
re-implement, or bridge". Bridging wins on every axis that matters here:

| | Bridge upstream | Hand-write against the API |
| --- | --- | --- |
| Monitor V2 coverage on day one | complete | threshold rules only, realistically |
| Tracks Observe's GraphQL changes | upstream ships, we bump a submodule | we chase a private, unversioned schema |
| OPAL validation, OID parsing, diff suppression | inherited, battle-tested | re-derived and re-debugged |
| Matches how Pulumi maintains providers | yes | no — an outlier to review and operate |
| Ongoing maintenance | version bump + regenerate | full provider ownership |

Observe's meta API is GraphQL and is not published as a stable, versioned
contract; the upstream provider's generated client is the de-facto specification.
Reimplementing it would mean owning a reverse-engineered client forever. The
non-obvious cost of bridging — that Pulumi inherits upstream's bugs — is real,
and §7 lists the ones found while building this.

**Consequence for scope.** The user request was "create monitors on Observe using
Pulumi". Bridging delivers monitors *and* the datasets, dashboards, RBAC grants
and channels those monitors reference, because the bridge exposes upstream's
whole surface. That is more than was asked for, and it is the correct scope: a
monitor that cannot reference a dataset resource is not usable, and a
monitors-only provider is not something Pulumi would accept as a package.

## 3. Architecture

```
                 pulumi up
                     │
                     ▼
        ┌────────────────────────────┐
        │  Pulumi CLI / engine       │
        └────────────┬───────────────┘
                     │ gRPC (pulumirpc.ResourceProvider)
                     ▼
        ┌────────────────────────────┐
        │ pulumi-resource-observe    │  provider/cmd/pulumi-resource-observe
        │  ├─ embedded schema.json   │
        │  └─ tfbridge runtime       │
        └────────────┬───────────────┘
                     │ shim (tfshim/sdk-v2)
                     ▼
        ┌────────────────────────────┐
        │ terraform-provider-observe │  ./upstream  (git submodule, pinned tag)
        │  └─ client/meta (genqlient)│
        └────────────┬───────────────┘
                     │ HTTPS + GraphQL
                     ▼
     https://<customer>.observeinc.com/v1/meta
```

Build time is a second pipeline:

```
ProviderInfo (provider/resources.go)
        │
        ├── pulumi-tfgen-observe ──► schema.json + bridge-metadata.json
        │                                   │
        └── upstream/docs/*.md ─────────────┘
                                            │
                              pulumi package gen-sdk
                                            │
                    ┌───────────┬───────────┼───────────┬──────────┐
                 nodejs      python        go        dotnet      java
```

`schema.json` is committed. It is the contract the Registry renders and every SDK
is generated from, so it is reviewed like source, and `make tfgen_check` fails CI
if it drifts from `resources.go`.

## 4. Authentication

Observe's API authentication is documented at
<https://docs.observeinc.com/reference/observe-api-authentication>. Two facts
drive the provider configuration:

1. The bearer credential is **two-part**: `Authorization: Bearer <customerid> <token>`.
   The customer ID is not a header of its own and not a query parameter.
2. The API host is **derived from the customer ID**: `https://<customerid>.<domain>/v1/meta`,
   with `domain` defaulting to `observeinc.com`.

Because the customer ID selects the hostname, it is required under *every* auth
mode — it is not merely a credential. That is why `customer` stays a required
config key in the Pulumi schema even though it has an environment fallback, and
it is asserted in `TestProviderConfig`.

Supported credential modes, inherited from upstream:

| Mode | Config | Environment | Notes |
| --- | --- | --- | --- |
| API token | `apiToken` | `OBSERVE_API_TOKEN` | Recommended. Use a **service account** token, not a user token — user tokens stop working when the user is disabled. |
| User credentials | `userEmail` + `userPassword` | `OBSERVE_USER_EMAIL`, `OBSERVE_USER_PASSWORD` | Discouraged; interactive credentials in CI. |
| OAuth2 M2M | `oauth2.clientId` + `oauth2.clientSecret` + `oauth2.tokenUrl` | `OBSERVE_OAUTH2_*` | Exchanged for a JWT at the IdP. |
| OIDC / Workload Identity | `oauth2.clientId` + `oauth2.tokenUrl` + `oauth2.oidcTokenFilePath` (or `oidcToken`) | `OBSERVE_OAUTH2_*` | For GitHub Actions and Kubernetes projected tokens; no long-lived secret. |

Three things the bridge does not get for free, all handled in
`configInfo()` in [`provider/resources.go`](../provider/resources.go):

- **Environment fallbacks.** Upstream expresses these with
  `schema.EnvDefaultFunc`, which is a Go closure the bridge cannot introspect.
  Every `OBSERVE_*` variable is therefore restated as a
  `tfbridge.DefaultInfo{EnvVars: ...}`. `TestProviderConfig` fails if one is
  dropped, because losing a fallback silently breaks every user's CI.
- **Secret marking.** `apiToken`, `userPassword`, `oauth2.clientSecret` and
  `oauth2.oidcToken` are marked `Secret`, so Pulumi encrypts them in state and
  masks them in CLI output. `oidcTokenFilePath` is deliberately *not* secret — a
  path is not a credential, and marking it secret would obscure useful diffs.
- **Nested secrets.** `oauth2` is a block, so the secret flags live on
  `Elem.Fields`, which is easy to get wrong and is covered by
  `TestOAuth2SecretsAreMarked`.

Recommended setup for a real stack:

```bash
pulumi config set observe:customer 180002000001
pulumi config set --secret observe:apiToken "$OBSERVE_API_TOKEN"
```

## 5. Mapping decisions

### 5.1 Token strategy: a single module

Tokens are computed with
`tokens.SingleModule("observe_", "index", tokens.MakeStandard("observe"))`, so
`observe_monitor_v2` becomes `observe:index/monitorV2:MonitorV2`.

The alternative — splitting into `monitoring/`, `rbac/`, `dataset/` modules the
way `pulumi-datadog` splits out `Gcp`, `Aws`, `Slack` — was rejected. Datadog's
split follows an unambiguous upstream prefix (`datadog_integration_gcp_*`).
Observe's resource names have no such structure: `observe_link`,
`observe_grant`, `observe_skill`, `observe_poller` do not sort into obvious
namespaces. A hand-curated split would need a judgement call for every new
upstream resource, and each re-judgement is a breaking token change for users.
One module has no such failure mode.

### 5.2 Auto-naming is enabled

`prov.SetAutonaming(255, "-")` makes `name` optional on every resource that has
one; Pulumi derives the physical name from the logical name plus a random
suffix. Observe objects are referenced by OID rather than by name, so the suffix
is safe, and it is what lets one program deploy to `dev` and `prod` without a
name collision. Users who need an exact name pass `name:` explicitly.

### 5.3 `actions` is renamed to `actionRules`

This is the one rename in the mapping, and it fixes a real defect.

Upstream's `observe_monitor_v2` has an `actions` block whose elements are
`MonitorV2ActionRuleInput` values — a binding of an action to alarm levels and
conditions, not an action itself. The bridge derives nested type names from the
Pulumi property name, so `actions` produced the type `MonitorV2Action` in module
`observe:index` — colliding with the `MonitorV2Action` **resource** in the same
module. Go, C# and Java put resources and types in one namespace per module, so
the generated SDKs would not compile.

Renaming the property to `actionRules` resolves the collision and matches
upstream's own GraphQL type name and its `MonitorV2.actionRules` output field.
`TestNoResourceTypeNameCollisions` fails if the override is dropped, and catches
the same class of clash for any resource added later.

### 5.4 Comparison operands flatten to scalars

Upstream models every comparison operand as a single-element list:

```hcl
compare_values {
  compare_fn    = "greater"
  value_float64 = [100]
}
```

Each of those fields carries `MaxItems: 1`, so the bridge flattens it and Pulumi
users write the natural thing:

```typescript
compareValues: [{ compareFn: "greater", valueFloat64: 100 }]
```

`TestCompareValuesAreScalars` pins this, because a bridge change that stopped
flattening would be a silent breaking change across every monitor definition.

### 5.5 Documentation backfill

Upstream leaves roughly 30% of inputs undocumented, including `name`, `type`,
`email` and `webhook` on `observe_monitor_v2_action`. `tfbridge.SchemaInfo` has
no `Description` field, so the gap is closed with a
`SchemaPostProcessor` — see [`provider/docs.go`](../provider/docs.go) — which
fills in descriptions **only where upstream has none**, leaving upstream as the
source of truth everywhere else. `TestMonitorDocsAreComplete` fails if any
monitor property is still bare, so the table cannot silently rot as upstream
evolves.

`docEditRules` additionally rewrites upstream prose that reads wrong in the
Pulumi Registry ("the Terraform state" → "the Pulumi state").

## 6. Testing strategy

The provider is tested at three levels, all of which run in `go test` with no
Observe account, no credentials and no network.

### Level 1 — schema contract (`provider/resources_test.go`)

Assertions over the committed `schema.json`: token names, required inputs,
`MaxItemsOne` flattening, secret marking, environment fallbacks, auto-naming, and
the resource/type collision check. These are the assertions that catch a breaking
change to the public API before it is published, and they are the cheapest tests
in the suite.

`TestUpstreamResourceCoverage` pins the resource and data-source counts, so
bumping the upstream submodule cannot silently add an unreviewed resource
surface to a published package.

### Level 2 — mock API lifecycle (`provider/lifecycle_test.go`, `provider/pkg/observemock`)

`observemock` is an in-process stand-in for `https://<customer>.<domain>/v1/meta`.
The upstream client builds its base URL itself from `customer` and `domain` and
offers no endpoint override, so `observemock.Start` swaps `http.DefaultTransport`
for one that dials the in-process listener regardless of hostname and skips
verification of the `httptest` certificate. That override is a process-global, so
`Start` holds a mutex for the test's duration and must not be used from a
parallel test — an early version of these tests raced and cross-talked between
servers, which is why the mutex is there rather than a comment.

The mock is an **echo store**, not a reimplementation of Observe: a create or
update records the GraphQL `input` variable verbatim, stamps on the server-owned
fields (`id`, `workspaceId`, `createdBy`, `createdDate`, `rollupStatus`) and
returns it. This is sound because Observe's `MonitorV2Input` and `MonitorV2`
GraphQL types are field-for-field aligned on everything the provider reads back.

What that buys, and what it does not:

- **Verified**: the two-part bearer header format; GraphQL operation names and
  variable shapes; the id lifecycle across Create/Read/Update/Delete; that a
  description change is an update rather than a replace; that upstream errors
  propagate as Pulumi errors; that `ValidateDiagFunc` rules (such as OID
  well-formedness) still fire through the bridge during preview; and that
  snake_case Pulumi input becomes Observe's PascalCase enums on the wire
  (`all_of` → `AllOf`).
- **Not verified**: that Observe accepts the OPAL in a pipeline, or that a
  monitor actually fires. Those need a real tenant and belong in the acceptance
  tests described below.

### Level 3 — golden gRPC replays (`provider/replay_test.go`, `provider/testdata/`)

Recorded `pulumirpc` request/response pairs, replayed with
[`pulumi/providertest`](https://github.com/pulumi/providertest). These pin the
exact protocol behaviour a Pulumi CLI observes, which is where bridge upgrades
regress silently:

- `diff-no-changes.json` — re-running `pulumi up` on an unchanged monitor must
  report `DIFF_NONE`. A spurious diff here means every CI run proposes to rewrite
  live alerting configuration.
- `diff-description-update.json` — editing a description must be
  `UPDATE`, never `REPLACE`. Replacing a monitor deletes and recreates it, which
  drops alert history and can page an on-call rotation.
- `check-valid-monitor.json` — the inputs the bridge synthesizes during preview.

Fixtures are regenerated with `make record_golden`; a change to them in a diff is
the signal to review.

### Acceptance tests against a real tenant

Not run in this repository's default CI, because they need Observe credentials
and create billable objects. Upstream already runs `make testacc` against a real
tenant. The Pulumi-side equivalent is `examples/` compiled and deployed via
`pulumi up` in a nightly job with `OBSERVE_CUSTOMER` / `OBSERVE_API_TOKEN`
secrets; `.ci-mgmt.yaml` carries the environment wiring, with
`integrationTestProvider: false` until a tenant is provisioned for the project.

## 7. Known upstream issues

Found while building this. They are upstream's to fix; they are recorded here so
that whoever maintains the bridge is not surprised.

1. **`insecure` is not applied to the meta API client.** `client/client.go`
   builds a `transport` honouring `Insecure`, then constructs the meta API's
   `http.Client` without it, so the setting only affects other code paths. This
   is what forced `observemock` to override `http.DefaultTransport` rather than
   simply setting `insecure = true`.
2. **`lookbackTime` is dereferenced without a nil check.**
   `monitorV2ToResourceData` calls `monitor.Definition.LookbackTime.String()`
   unconditionally. A monitor whose `lookback_time` is unset will panic on read.
   Every example in this repository sets it.
3. **Roughly 30% of inputs are undocumented**, which is why `docs.go` exists and
   why `PULUMI_MISSING_DOCS_ERROR` is `false`. It should be flipped to `true`
   once upstream closes the gap.

## 8. Versioning and release

- The upstream provider is a git submodule pinned to a release tag
  (currently `v0.14.66`). Upgrading is: move the submodule, `make tfgen`, review
  the `schema.json` diff, run the suite, bump the version.
- `prov.MustApplyAutoAliases()` records token history in
  `bridge-metadata.json`, so upstream renames do not break existing stacks.
- The package starts at `0.x` while the mapping settles. `1.0.0` is the
  commitment that tokens and property names are stable; the token tests in
  §6 exist so that commitment is enforceable rather than aspirational.
- Releases publish the provider binary to GitHub Releases and the five SDKs to
  npm, PyPI, NuGet, Maven Central and the Go module proxy, driven by
  `.ci-mgmt.yaml` and `pulumi/ci-mgmt`.

## 9. Open questions for the Pulumi review

1. **Repository name.** This document assumes `pulumi-observe`. The upstream
   Terraform provider is registered as `observeinc/observe`, so `observe` is the
   consistent package name; confirm before the first publish, since the package
   name is not changeable afterwards.
2. **Co-maintenance with Observe.** Datadog-style providers work best when the
   vendor owns the upstream releases and Pulumi owns the bridge. Observe already
   ships the Terraform provider on a regular cadence, so the same split applies —
   worth confirming with Observe before the transfer.
3. **Monitor V1.** `observe_monitor`, `observe_monitor_action` and
   `observe_monitor_action_attachment` are superseded upstream by the V2 stack.
   They stay bridged for migration. Whether to deprecate them in the Pulumi
   schema ahead of upstream is a call for the reviewers.
4. **Acceptance-test tenant.** Level 3 above is as far as testing goes without an
   Observe tenant funded for CI. Provisioning one is a prerequisite for flipping
   `integrationTestProvider` to `true`.
