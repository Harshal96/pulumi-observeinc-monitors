# Examples

Each subdirectory is a complete, runnable Pulumi program that creates the same
thing: a shared email action, a threshold monitor on Observe credit burn, and an
anomaly monitor on the same metric.

They are written against a real Observe tenant. Before running any of them:

```bash
pulumi config set observe:customer <your-customer-id>
pulumi config set --secret observe:apiToken <your-api-token>
```

`getWorkspace` and `getDataset` resolve the "Default" workspace and the
`usage/Observe Usage Metrics` dataset, both of which exist in every tenant, so
the programs run without any prior setup.

| Directory | Language |
| --- | --- |
| [`typescript/`](typescript) | TypeScript |
| [`python/`](python) | Python |
| [`go/`](go) | Go |
| [`csharp/`](csharp) | C# |
| [`yaml/`](yaml) | Pulumi YAML |

## What the programs build

**A shared email action.** A `MonitorV2Action` of type `email`. Shared actions are
defined once and attached to any number of monitors by OID, which is why alert
routing changes do not require touching monitor definitions.

**A threshold monitor.** Alerts when ad-hoc query credit burn exceeds 100 credits
in an hour, grouped by dashboard, so each dashboard alarms independently. The
`stage.pipeline` is [OPAL](https://docs.observeinc.com/en/latest/content/query-languages/OPALdatatypes.html),
Observe's query language; it aligns the metric into one-minute buckets over a
one-hour window, then sums per dashboard.

The `noDataRules` block is what makes this monitor honest: without it, a dashboard
that stops reporting entirely looks identical to a dashboard burning zero
credits.

**An anomaly monitor.** Alerts when credit burn moves more than three standard
deviations from its own recent baseline, with two severity levels — informational
at 50% of points out of bounds, warning at 75%. Anomaly monitors need a
`ruleTemplate` describing the detection algorithm; the individual `rules` then
only set the severity thresholds.

## Notes worth reading before adapting these

- **`lookbackTime` is not optional in practice.** Upstream's read path
  dereferences it without a nil check, so a monitor created without it panics on
  the next refresh. Every example sets it. See
  [DESIGN.md §7](../docs/DESIGN.md#7-known-upstream-issues).
- **Comparison operands are scalars here, lists in Terraform.** Terraform writes
  `value_float64 = [100]`; Pulumi writes `valueFloat64: 100`. The bridge flattens
  the single-element list.
- **`name` is auto-generated.** Passing `name` explicitly, as these examples do,
  opts out and pins the exact name shown in the Observe UI. Omit it and Pulumi
  appends a stack-unique suffix.
- **`inputs` keys are labels, not dataset names.** The key is the alias a
  `stage.pipeline` refers to; the value is the dataset OID.
