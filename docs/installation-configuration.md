---
title: Observe Installation & Configuration
meta_desc: Information on how to install and configure the Observe provider.
layout: package
---

## Installation

The Observe provider is available as a package in all Pulumi languages:

* JavaScript/TypeScript: [`@pulumi/observe`](https://www.npmjs.com/package/@pulumi/observe)
* Python: [`pulumi-observe`](https://pypi.org/project/pulumi-observe/)
* Go: [`github.com/pulumi/pulumi-observe/sdk/go/observe`](https://pkg.go.dev/github.com/pulumi/pulumi-observe/sdk/go/observe)
* .NET: [`Pulumi.Observe`](https://www.nuget.org/packages/Pulumi.Observe)
* Java: [`com.pulumi/observe`](https://central.sonatype.com/artifact/com.pulumi/observe)

## Authentication

Observe uses a **two-part bearer credential**:

```
Authorization: Bearer <customerid> <token>
```

The customer ID is not only half the credential — it also selects the API
hostname, `https://<customerid>.<domain>`. It is therefore required under every
authentication mode, including OAuth2.

Find your customer ID in the Observe UI URL, or under **Manage account**.

### API token (recommended)

Create a token under **Manage account → My API tokens → Create API token**.

Use a **service account** token rather than a user token. User tokens are tied to
the user who created them and stop working when that user is disabled, which is a
poor fit for CI. Tokens auto-extend if used within 10% of their extension period.

```bash
pulumi config set observe:customer 180002000001
pulumi config set --secret observe:apiToken "$OBSERVE_API_TOKEN"
```

Or via environment:

```bash
export OBSERVE_CUSTOMER=180002000001
export OBSERVE_API_TOKEN=...
```

### OAuth2 machine-to-machine

Configure the OAuth2 integration in Observe first, then:

```bash
pulumi config set observe:customer 180002000001
pulumi config set --path observe:oauth2.clientId "$CLIENT_ID"
pulumi config set --path --secret observe:oauth2.clientSecret "$CLIENT_SECRET"
pulumi config set --path observe:oauth2.tokenUrl "https://login.example.com/oauth2/v2.0/token"
pulumi config set --path observe:oauth2.scope "api://<app-id>/.default"
```

### OIDC / Workload Identity (no long-lived secret)

Omit `clientSecret` and let the environment supply a token. For Kubernetes
projected service account tokens:

```bash
pulumi config set --path observe:oauth2.clientId "$CLIENT_ID"
pulumi config set --path observe:oauth2.tokenUrl "https://login.example.com/oauth2/v2.0/token"
pulumi config set --path observe:oauth2.oidcTokenFilePath /var/run/secrets/tokens/observe
```

For GitHub Actions, set `oidcAudience` and let the runner mint the token.

### User credentials

Supported but discouraged — it puts an interactive credential in CI:

```bash
pulumi config set observe:userEmail you@example.com
pulumi config set --secret observe:userPassword "$PASSWORD"
```

## Configuration reference

| Key | Environment variable | Default | Notes |
| --- | --- | --- | --- |
| `observe:customer` | `OBSERVE_CUSTOMER` | — | **Required.** Customer ID; also selects the API host. |
| `observe:apiToken` | `OBSERVE_API_TOKEN` | — | Secret. Conflicts with `userEmail`/`userPassword` and `oauth2`. |
| `observe:userEmail` | `OBSERVE_USER_EMAIL` | — | Requires `userPassword`. |
| `observe:userPassword` | `OBSERVE_USER_PASSWORD` | — | Secret. Requires `userEmail`. |
| `observe:oauth2.clientId` | `OBSERVE_OAUTH2_CLIENT_ID` | — | |
| `observe:oauth2.clientSecret` | `OBSERVE_OAUTH2_CLIENT_SECRET` | — | Secret. Omit for OIDC flows. |
| `observe:oauth2.tokenUrl` | `OBSERVE_OAUTH2_TOKEN_URL` | — | Required for both M2M and OIDC. |
| `observe:oauth2.oidcToken` | `OBSERVE_OAUTH2_OIDC_TOKEN` | — | Secret. Explicit OIDC JWT. |
| `observe:oauth2.oidcTokenFilePath` | `OBSERVE_OAUTH2_OIDC_TOKEN_FILE_PATH` | — | Path to a projected token file. |
| `observe:oauth2.oidcAudience` | `OBSERVE_OAUTH2_OIDC_AUDIENCE` | — | |
| `observe:oauth2.scope` | `OBSERVE_OAUTH2_SCOPE` | — | |
| `observe:domain` | `OBSERVE_DOMAIN` | `observeinc.com` | |
| `observe:insecure` | `OBSERVE_INSECURE` | `false` | Skips TLS verification. Do not use in production. |
| `observe:retryCount` | `OBSERVE_RETRY_COUNT` | `3` | Retries on transient network failures. |
| `observe:retryWait` | `OBSERVE_RETRY_WAIT` | `3s` | |
| `observe:httpClientTimeout` | `OBSERVE_HTTP_CLIENT_TIMEOUT` | `2m` | Raise it if you manage very large datasets. |
| `observe:flags` | `OBSERVE_FLAGS` | — | Experimental feature toggles. |

## Gotchas

**Set `lookbackTime` on every monitor.** The upstream read path dereferences it
without a nil check, so a monitor created without it fails on the next refresh.

**Comparison operands are scalars, not lists.** Terraform writes
`value_float64 = [100]`; Pulumi writes `valueFloat64: 100`.

**`actions` is `actionRules` here.** The block binds actions to alarm levels, and
its upstream name collides with the `MonitorV2Action` resource in generated SDKs.
See [DESIGN.md §5.3](DESIGN.md#53-actions-is-renamed-to-actionrules).

**Names are auto-generated.** Pass `name` explicitly to pin the exact name shown
in the Observe UI.
