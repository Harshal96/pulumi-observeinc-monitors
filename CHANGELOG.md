# Changelog

All notable changes to this project are documented here. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project uses
[semantic versioning](https://semver.org/).

## [Unreleased]

### Added

- Initial Pulumi provider for Observe, bridging
  `observeinc/terraform-provider-observe` v0.14.66. Exposes 46 resources and 28
  data sources, including `MonitorV2` and `MonitorV2Action`.
- Descriptions backfilled for the monitor surface, which upstream leaves
  undocumented, via a schema post-processor (`provider/docs.go`).
- Test suite that runs without an Observe account: schema contract assertions, a
  full CRUD lifecycle against an in-process mock of Observe's GraphQL API, and
  golden gRPC replays pinning diff behaviour.
- Examples in TypeScript, Python, Go, C# and YAML.

### Changed

- The `actions` block on the `MonitorV2` resource and the `getMonitorV2` data
  source is exposed as `actionRules`. Under its upstream name the derived nested
  type collides with the `MonitorV2Action` resource and the `getMonitorV2Action`
  function, which breaks Go and C# SDK compilation and aborts Java codegen
  outright. The new name also matches Observe's own `MonitorV2.actionRules`
  field.
- Auto-naming is enabled provider-wide, so `name` is optional and Pulumi appends
  a stack-unique suffix. Pass `name` explicitly to opt out.
- The v1 monitor resources and data sources (`Monitor`, `MonitorAction`,
  `MonitorActionAttachment`) are marked deprecated in the schema. They stay
  bridged for anyone importing an existing v1 monitor, but every example here
  uses `MonitorV2`.
- Confirmed as an independently maintained project, not an official Pulumi or
  Observe package: Go module path, `Repository`/`Homepage`, and `Publisher` now
  point at this repository and its maintainer rather than `pulumi/pulumi-observe`.
  The JavaScript, Python and Java SDK package identifiers were moved off the
  `@pulumi`/`com.pulumi` namespaces, which are reserved for Pulumi's own
  publishes, to `pulumi-observeinc-monitors` / `pulumi_observeinc_monitors` /
  `io.github.harshal96` respectively.
