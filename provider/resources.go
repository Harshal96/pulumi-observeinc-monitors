// Copyright 2025, Pulumi Corporation.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package observe bridges the upstream observeinc/terraform-provider-observe
// Terraform provider into a Pulumi provider. See docs/DESIGN.md for the
// rationale behind the mappings encoded here.
package observe

import (
	"bytes"
	"path/filepath"

	_ "embed" // Required for the //go:embed directive below.

	"github.com/observeinc/terraform-provider-observe/observe"

	"github.com/pulumi/pulumi-terraform-bridge/v3/pkg/tfbridge"
	"github.com/pulumi/pulumi-terraform-bridge/v3/pkg/tfbridge/tokens"
	shimv2 "github.com/pulumi/pulumi-terraform-bridge/v3/pkg/tfshim/sdk-v2"

	"github.com/Harshal96/pulumi-observeinc-monitors/provider/pkg/version"
)

const (
	// observePkg is the Pulumi package name. It is deliberately "observe" and not
	// "observeinc": Pulumi package names track the product, and the upstream
	// Terraform provider is likewise registered as observeinc/observe.
	observePkg = "observe"

	// mainMod is the single module all tokens live under. Observe's resource names
	// carry no stable domain prefix (compare datadog_integration_gcp_*), so a module
	// split would have to be maintained by hand and would churn tokens every time
	// upstream adds a resource. See docs/DESIGN.md ยง"Token strategy".
	mainMod = "index"

	// v1MonitorDeprecation is attached to the v1 monitor resources and data
	// sources below. Every monitor in this project is written against V2;
	// V1 is superseded upstream and kept bridged only so that importing an
	// existing v1 monitor does not become a breaking removal.
	v1MonitorDeprecation = "observe_monitor (v1) is superseded by observe_monitor_v2. " +
		"New monitors should use the MonitorV2 resource; see examples/."

	v1MonitorResource           = "observe_monitor"
	v1MonitorActionResource     = "observe_monitor_action"
	v1MonitorAttachmentResource = "observe_monitor_action_attachment"
	v1MonitorDataSource         = "observe_monitor"
	v1MonitorActionDataSource   = "observe_monitor_action"
)

// upstreamLicense records the license of observeinc/terraform-provider-observe so
// that generated SDKs and registry pages attribute it correctly.
var upstreamLicense = tfbridge.MPL20LicenseType

//go:embed cmd/pulumi-resource-observe/bridge-metadata.json
var metadata []byte

// Provider returns the ProviderInfo describing how the upstream Terraform provider
// is surfaced to Pulumi.
func Provider() tfbridge.ProviderInfo {
	prov := tfbridge.ProviderInfo{
		P:           shimv2.NewProvider(observe.Provider()),
		Name:        "observe",
		DisplayName: "Observe",
		// Independently maintained; not an official Pulumi or Observe package.
		// See docs/DESIGN.md for why this project exists and who maintains it.
		Publisher: "Harshal Parekh",
		// LogoURL is intentionally unset: using Observe's logo without their
		// sign-off would be a trademark problem for an unofficial package.
		Description: "A Pulumi package for creating and managing Observe resources.",
		Keywords: []string{
			"pulumi",
			"observe",
			"observeinc",
			"monitoring",
			"observability",
			"category/monitoring",
		},
		License:    "Apache-2.0",
		Homepage:   "https://www.pulumi.com",
		Repository: "https://github.com/Harshal96/pulumi-observeinc-monitors",

		// GitHubOrg and UpstreamRepoPath let tfgen locate upstream docs so that
		// generated SDK doc comments and registry pages mirror the Terraform docs.
		GitHubOrg:         "observeinc",
		UpstreamRepoPath:  "./upstream",
		TFProviderLicense: &upstreamLicense,

		Version:      version.Version,
		MetadataInfo: tfbridge.NewProviderMetadata(metadata),
		DocRules:     &tfbridge.DocRuleInfo{EditRules: docEditRules},

		// Backfills descriptions that upstream leaves empty. See docs.go.
		SchemaPostProcessor: backfillDescriptions,

		Config:      configInfo(),
		Resources:   resourceInfo(),
		DataSources: dataSourceInfo(),

		JavaScript: &tfbridge.JavaScriptInfo{
			// Not "@pulumi/observe": that scope is reserved for packages Pulumi
			// itself publishes, and this is an independently maintained bridge.
			PackageName:          "pulumi-observeinc-monitors",
			RespectSchemaVersion: true,
			Dependencies: map[string]string{
				"@pulumi/pulumi": "^3.0.0",
			},
			DevDependencies: map[string]string{
				"@types/node": "^10.0.0",
				"@types/mime": "^2.0.0",
			},
		},
		Python: &tfbridge.PythonInfo{
			PackageName:          "pulumi_observeinc_monitors",
			RespectSchemaVersion: true,
			PyProject:            struct{ Enabled bool }{true},
			Requires: map[string]string{
				"pulumi": ">=3.0.0,<4.0.0",
			},
		},
		Golang: &tfbridge.GolangInfo{
			ImportBasePath: filepath.Join(
				"github.com/Harshal96/pulumi-observeinc-monitors/sdk/",
				tfbridge.GetModuleMajorVersion(version.Version),
				"go",
				"observe",
			),
			RespectSchemaVersion:           true,
			GenerateResourceContainerTypes: true,
		},
		CSharp: &tfbridge.CSharpInfo{
			RootNamespace:        "Pulumi",
			RespectSchemaVersion: true,
			PackageReferences: map[string]string{
				"Pulumi": "3.*",
			},
		},
		Java: &tfbridge.JavaInfo{
			// Not "com.pulumi": that groupId is domain-verified to Pulumi Inc on
			// Maven Central. "io.github.<user>" is the conventional groupId for an
			// independently published, GitHub-hosted package.
			BasePackage: "io.github.harshal96",
		},
	}

	// SingleModule places every token in observe:index/<name>:<Name>. MakeStandard
	// upper-camels the upstream name after stripping the "observe_" prefix, so
	// observe_monitor_v2 -> observe:index/monitorV2:MonitorV2.
	prov.MustComputeTokens(tokens.SingleModule(
		"observe_", mainMod, tokens.MakeStandard(observePkg)))

	// Any token explicitly pinned above keeps its alias history stable across
	// upstream renames.
	prov.MustApplyAutoAliases()
	prov.SetAutonaming(255, "-")

	return prov
}

// configInfo maps the upstream provider block. The upstream schema uses
// schema.EnvDefaultFunc, which the bridge cannot introspect, so each environment
// variable fallback is restated here and each credential is marked secret.
func configInfo() map[string]*tfbridge.SchemaInfo {
	env := func(name string) *tfbridge.DefaultInfo {
		return &tfbridge.DefaultInfo{EnvVars: []string{name}}
	}
	return map[string]*tfbridge.SchemaInfo{
		"customer": {
			Default: env("OBSERVE_CUSTOMER"),
		},
		"api_token": {
			Default: env("OBSERVE_API_TOKEN"),
			Secret:  tfbridge.True(),
		},
		"user_email": {
			Default: env("OBSERVE_USER_EMAIL"),
		},
		"user_password": {
			Default: env("OBSERVE_USER_PASSWORD"),
			Secret:  tfbridge.True(),
		},
		"domain": {
			Default: env("OBSERVE_DOMAIN"),
		},
		"insecure": {
			Default: env("OBSERVE_INSECURE"),
		},
		"retry_count": {
			Default: env("OBSERVE_RETRY_COUNT"),
		},
		"retry_wait": {
			Default: env("OBSERVE_RETRY_WAIT"),
		},
		"http_client_timeout": {
			Default: env("OBSERVE_HTTP_CLIENT_TIMEOUT"),
		},
		"flags": {
			Default: env("OBSERVE_FLAGS"),
		},
		"source_comment": {
			Default: env("OBSERVE_SOURCE_COMMENT"),
		},
		"source_format": {
			Default: env("OBSERVE_SOURCE_FORMAT"),
		},
		"oauth2": {
			Elem: &tfbridge.SchemaInfo{
				Fields: map[string]*tfbridge.SchemaInfo{
					"client_id": {
						Default: env("OBSERVE_OAUTH2_CLIENT_ID"),
					},
					"client_secret": {
						Default: env("OBSERVE_OAUTH2_CLIENT_SECRET"),
						Secret:  tfbridge.True(),
					},
					"oidc_token": {
						Default: env("OBSERVE_OAUTH2_OIDC_TOKEN"),
						Secret:  tfbridge.True(),
					},
					"oidc_token_file_path": {
						Default: env("OBSERVE_OAUTH2_OIDC_TOKEN_FILE_PATH"),
					},
					"oidc_audience": {
						Default: env("OBSERVE_OAUTH2_OIDC_AUDIENCE"),
					},
					"token_url": {
						Default: env("OBSERVE_OAUTH2_TOKEN_URL"),
					},
					"scope": {
						Default: env("OBSERVE_OAUTH2_SCOPE"),
					},
				},
			},
		},
	}
}

// resourceInfo carries per-resource overrides. Everything not listed here is
// handled by the SingleModule token strategy plus bridge defaults.
func resourceInfo() map[string]*tfbridge.ResourceInfo {
	return map[string]*tfbridge.ResourceInfo{
		// Monitors are the headline resource; give them curated docs.
		"observe_monitor_v2": {
			Docs: &tfbridge.DocInfo{AllowMissing: false},
			Fields: map[string]*tfbridge.SchemaInfo{
				// Upstream calls this block "actions", but its elements are
				// MonitorV2ActionRuleInput values: a binding of a shared or inline
				// action to a set of alarm levels and conditions. Left as "actions",
				// the bridge derives the nested type name MonitorV2Action, which
				// collides with the MonitorV2Action *resource* in the same Pulumi
				// module and breaks C#, Java and Go SDK compilation. Renaming to
				// "actionRules" both resolves the collision and matches the upstream
				// GraphQL type name.
				"actions": {Name: "actionRules"},
			},
		},
		"observe_monitor_v2_action": {
			Docs: &tfbridge.DocInfo{AllowMissing: false},
		},

		// The v1 monitor stack is superseded upstream by monitor_v2 and is not
		// used in this project: every monitor here is written against V2. Kept
		// bridged, since upstream still ships it and dropping it outright would
		// be a breaking removal for anyone who imports an old monitor, but
		// deprecated in the Pulumi schema so `pulumi preview` says so up front
		// rather than a user discovering it only by reading upstream's docs.
		v1MonitorResource:           {DeprecationMessage: v1MonitorDeprecation},
		v1MonitorActionResource:     {DeprecationMessage: v1MonitorDeprecation},
		v1MonitorAttachmentResource: {DeprecationMessage: v1MonitorDeprecation},
	}
}

// dataSourceInfo carries per-data-source overrides.
func dataSourceInfo() map[string]*tfbridge.DataSourceInfo {
	return map[string]*tfbridge.DataSourceInfo{
		"observe_monitor_v2": {
			// Same rename as the resource, for the same reason: left as
			// "actions", the nested type is named getMonitorV2Action, which is
			// already the token of the observe_monitor_v2_action data source.
			// The Java SDK generator aborts outright on the duplicate class.
			Fields: map[string]*tfbridge.SchemaInfo{
				"actions": {Name: "actionRules"},
			},
		},
		"observe_monitor_v2_action": {},
		"observe_workspace":         {},
		"observe_dataset":           {},

		// See the matching deprecation on the v1 monitor resources above.
		v1MonitorDataSource:       {DeprecationMessage: v1MonitorDeprecation},
		v1MonitorActionDataSource: {DeprecationMessage: v1MonitorDeprecation},
	}
}

// docEditRules rewrites upstream Terraform prose that would read wrong in the
// Pulumi registry.
func docEditRules(defaults []tfbridge.DocsEdit) []tfbridge.DocsEdit {
	replacements := []struct{ from, to string }{
		{"terraform-provider-observe", "pulumi-observeinc-monitors"},
		{"Terraform Registry", "Pulumi Registry"},
		{"the Terraform state", "the Pulumi state"},
		{"Terraform limitations", "provider limitations"},
	}
	return append(defaults, tfbridge.DocsEdit{
		Path: "*",
		Edit: func(_ string, content []byte) ([]byte, error) {
			for _, r := range replacements {
				content = bytes.ReplaceAll(content, []byte(r.from), []byte(r.to))
			}
			return content, nil
		},
	})
}
