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

package observe

import (
	"context"
	"strings"
	"testing"

	"github.com/pulumi/pulumi-terraform-bridge/v3/pkg/tfbridge"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProviderIsWellFormed(t *testing.T) {
	t.Parallel()
	prov := Provider()

	assert.Equal(t, "observe", prov.Name)
	assert.Equal(t, "Apache-2.0", prov.License)
	assert.Equal(t, "observeinc", prov.GitHubOrg)
	assert.Equal(t, "./upstream", prov.UpstreamRepoPath)
	require.NotNil(t, prov.TFProviderLicense)
	assert.Equal(t, tfbridge.MPL20LicenseType, *prov.TFProviderLicense,
		"upstream is MPL-2.0; attribution must survive refactors")

	// This is an independently maintained project, not an official Pulumi or
	// Observe package (see docs/DESIGN.md §9). These fields are the surface a
	// careless copy-paste from a real Pulumi-owned provider would get wrong.
	assert.Equal(t, "https://github.com/Harshal96/pulumi-observeinc-monitors", prov.Repository)
	assert.NotEqual(t, "Pulumi", prov.Publisher,
		"Publisher must not claim this is a Pulumi-maintained package")
	require.NotNil(t, prov.JavaScript)
	assert.NotContains(t, prov.JavaScript.PackageName, "@pulumi/",
		"the @pulumi npm scope is reserved for Pulumi's own publishes")
	require.NotNil(t, prov.Java)
	assert.NotEqual(t, "com.pulumi", prov.Java.BasePackage,
		"com.pulumi is a Maven Central groupId domain-verified to Pulumi Inc")

	require.NoError(t, prov.Validate(context.Background()))
}

// TestMonitorTokens pins the tokens Pulumi programs import. Changing any of
// these is a breaking change for every downstream user, so they are asserted
// literally rather than derived.
func TestMonitorTokens(t *testing.T) {
	t.Parallel()
	schema := renderSchema(t)

	for _, tok := range []string{
		"observe:index/monitorV2:MonitorV2",
		"observe:index/monitorV2Action:MonitorV2Action",
		"observe:index/monitor:Monitor",
		"observe:index/monitorAction:MonitorAction",
		"observe:index/monitorActionAttachment:MonitorActionAttachment",
	} {
		assert.Contains(t, schema.Resources, tok)
	}

	for _, tok := range []string{
		"observe:index/getMonitorV2:getMonitorV2",
		"observe:index/getMonitorV2Action:getMonitorV2Action",
		"observe:index/getWorkspace:getWorkspace",
		"observe:index/getDataset:getDataset",
	} {
		assert.Contains(t, schema.Functions, tok)
	}
}

// TestNoResourceTypeNameCollisions is a regression test covering two real
// failures found while bringing this provider up.
//
// The upstream `actions` block holds MonitorV2ActionRuleInput values, not
// actions. Left under its upstream name it produced:
//
//   - on the resource: the nested type MonitorV2Action, colliding with the
//     MonitorV2Action *resource*, so the Go, C# and Java SDKs did not compile;
//   - on the data source: the nested type getMonitorV2Action, colliding with the
//     getMonitorV2Action *function*, which aborts Java codegen outright with
//     "duplicate file: .../GetMonitorV2ActionArgs.java".
//
// Both are renamed to `actionRules` in resources.go. Resources, functions and
// types share one namespace per module in those SDKs, so this test checks all
// three against each other and catches the same class of clash for anything
// added later.
func TestNoResourceTypeNameCollisions(t *testing.T) {
	t.Parallel()
	schema := renderSchema(t)

	shortName := func(tok string) string {
		parts := strings.Split(tok, ":")
		return parts[len(parts)-1]
	}

	// Case-insensitive, because SDK generators upper-case the first letter of a
	// token's member name: the type `getMonitorV2Action` and the function
	// `getMonitorV2Action` both become the Java class GetMonitorV2Action.
	fold := func(s string) string { return strings.ToLower(s) }

	declared := map[string]string{}
	claim := func(t *testing.T, kind, tok string) {
		t.Helper()
		key := fold(shortName(tok))
		if prev, clash := declared[key]; clash {
			t.Errorf("%s %q collides with %s; both render as the same class in "+
				"Go, C# and Java SDKs", kind, tok, prev)
			return
		}
		declared[key] = kind + " " + tok
	}

	for tok := range schema.Resources {
		claim(t, "resource", tok)
	}
	for tok := range schema.Functions {
		claim(t, "function", tok)
	}
	for tok := range schema.Types {
		claim(t, "type", tok)
	}
}

// TestMonitorV2Shape asserts the surface Pulumi users actually write against.
func TestMonitorV2Shape(t *testing.T) {
	t.Parallel()
	schema := renderSchema(t)

	monitor, ok := schema.Resources["observe:index/monitorV2:MonitorV2"]
	require.True(t, ok)

	// `name` is Required upstream but auto-named here, so it is optional in
	// Pulumi. See TestAutonamingIsEnabled.
	assert.ElementsMatch(t,
		[]string{"inputs", "ruleKind", "stages"},
		monitor.RequiredInputs,
		"required inputs are part of the public contract")
	require.Contains(t, monitor.InputProperties, "name")

	// `stage` is a Min:1 block list upstream; the bridge must pluralize it and
	// must NOT flatten it to a single value.
	stages, ok := monitor.InputProperties["stages"]
	require.True(t, ok, "stage must surface as the plural `stages`")
	assert.Equal(t, "array", stages.Type)

	// Singleton blocks (MaxItems: 1) must flatten to plain objects, not arrays.
	for _, name := range []string{"noDataRules", "ruleTemplate", "scheduling", "serviceBindings"} {
		prop, ok := monitor.InputProperties[name]
		require.True(t, ok, "%s missing", name)
		assert.Empty(t, prop.Type, "%s should be a $ref to a flattened object, got type %q",
			name, prop.Type)
		assert.NotEmpty(t, prop.Ref, "%s should be a $ref", name)
	}

	// The renamed action-rule binding.
	actionRules, ok := monitor.InputProperties["actionRules"]
	require.True(t, ok, "actions must be exposed as actionRules")
	assert.Equal(t, "#/types/observe:index/MonitorV2ActionRule:MonitorV2ActionRule",
		actionRules.Items.Ref)
	assert.NotContains(t, monitor.InputProperties, "actions")

	// `inputs` binds labels to dataset OIDs and must stay a string map.
	inputs := monitor.InputProperties["inputs"]
	assert.Equal(t, "object", inputs.Type)
	require.NotNil(t, inputs.AdditionalProperties)
	assert.Equal(t, "string", inputs.AdditionalProperties.Type)
}

// TestCompareValuesAreScalars guards the most user-visible ergonomic win of the
// bridge over raw Terraform. Upstream models every comparison operand as a
// single-element list (value_float64 = [100]); each carries MaxItems: 1, so the
// bridge must flatten them to scalars (valueFloat64: 100).
func TestCompareValuesAreScalars(t *testing.T) {
	t.Parallel()
	schema := renderSchema(t)

	cmp, ok := schema.Types["observe:index/MonitorV2RuleThresholdCompareValue:MonitorV2RuleThresholdCompareValue"]
	require.True(t, ok)

	expect := map[string]string{
		"compareFn":      "string",
		"valueBool":      "boolean",
		"valueInt64":     "integer",
		"valueFloat64":   "number",
		"valueString":    "string",
		"valueDuration":  "string",
		"valueTimestamp": "string",
	}
	for name, typ := range expect {
		prop, ok := cmp.Properties[name]
		require.True(t, ok, "%s missing from compare value", name)
		assert.Equal(t, typ, prop.Type, "%s should be a scalar %s, not a list", name, typ)
	}
	assert.ElementsMatch(t, []string{"compareFn"}, cmp.Required)
}

// TestProviderConfig checks that every credential is marked secret and that the
// OBSERVE_* environment fallbacks survive into the Pulumi schema. The upstream
// schema expresses these with schema.EnvDefaultFunc, which the bridge cannot
// introspect, so they are restated by hand in configInfo and are easy to drop.
func TestProviderConfig(t *testing.T) {
	t.Parallel()
	schema := renderSchema(t)

	secrets := []string{"apiToken", "userPassword"}
	for _, name := range secrets {
		prop, ok := schema.Config.Variables[name]
		require.True(t, ok, "%s missing from provider config", name)
		assert.True(t, prop.Secret, "%s must be marked secret", name)
	}

	envFallbacks := map[string]string{
		"customer":          "OBSERVE_CUSTOMER",
		"apiToken":          "OBSERVE_API_TOKEN",
		"userEmail":         "OBSERVE_USER_EMAIL",
		"userPassword":      "OBSERVE_USER_PASSWORD",
		"domain":            "OBSERVE_DOMAIN",
		"insecure":          "OBSERVE_INSECURE",
		"retryCount":        "OBSERVE_RETRY_COUNT",
		"retryWait":         "OBSERVE_RETRY_WAIT",
		"httpClientTimeout": "OBSERVE_HTTP_CLIENT_TIMEOUT",
	}
	for name, env := range envFallbacks {
		prop, ok := schema.Config.Variables[name]
		require.True(t, ok, "%s missing from provider config", name)
		require.NotNil(t, prop.DefaultInfo, "%s lost its environment fallback", name)
		assert.Contains(t, prop.DefaultInfo.Environment, env)
	}

	// `customer` stays required: it is not merely a credential, it selects the
	// API hostname (https://<customer>.<domain>), so no auth mode can omit it.
	assert.Contains(t, schema.Config.Required, "customer")
}

// TestAutonamingIsEnabled pins the decision to let Pulumi generate physical
// names. Observe objects are referenced by OID rather than by name, so appending
// a stack-unique suffix is safe and lets the same program deploy to dev and prod
// without name collisions. Users who need an exact name pass `name` explicitly.
func TestAutonamingIsEnabled(t *testing.T) {
	t.Parallel()
	schema := renderSchema(t)

	for _, tok := range []string{
		"observe:index/monitorV2:MonitorV2",
		"observe:index/monitorV2Action:MonitorV2Action",
	} {
		res, ok := schema.Resources[tok]
		require.True(t, ok, tok)
		name, ok := res.InputProperties["name"]
		require.True(t, ok, "%s has no name input", tok)
		assert.NotContains(t, res.RequiredInputs, "name",
			"%s: autonaming should make name optional", tok)
		assert.NotEmpty(t, name.Description)
	}
}

// TestOAuth2SecretsAreMarked covers the nested credentials, which are easy to
// miss because tfbridge.SchemaInfo.Secret has to be set on the Elem's Fields.
func TestOAuth2SecretsAreMarked(t *testing.T) {
	t.Parallel()
	cfg := configInfo()

	oauth2 := cfg["oauth2"]
	require.NotNil(t, oauth2)
	require.NotNil(t, oauth2.Elem)

	for _, name := range []string{"client_secret", "oidc_token"} {
		field := oauth2.Elem.Fields[name]
		require.NotNil(t, field, "oauth2.%s not configured", name)
		require.NotNil(t, field.Secret, "oauth2.%s must be marked secret", name)
		assert.True(t, *field.Secret)
	}
	// A file path is not itself a credential.
	assert.Nil(t, oauth2.Elem.Fields["oidc_token_file_path"].Secret)
}

// TestDocEditRulesRewriteTerraformProse verifies the registry-facing prose fixes.
func TestDocEditRulesRewriteTerraformProse(t *testing.T) {
	t.Parallel()
	edits := docEditRules(nil)
	require.Len(t, edits, 1)

	got, err := edits[0].Edit("monitor_v2.md",
		[]byte("note that we use -1 in the Terraform state to indicate null"))
	require.NoError(t, err)
	assert.Equal(t, "note that we use -1 in the Pulumi state to indicate null", string(got))
}

// TestV1MonitorsAreDeprecated locks in the decision recorded in
// docs/DESIGN.md §9.4: the v1 monitor stack is superseded upstream by
// MonitorV2, every monitor in examples/ is written against V2, and V1 stays
// bridged only so importing a pre-existing v1 monitor is not a breaking
// removal. It must carry a deprecation message so `pulumi preview` says so.
func TestV1MonitorsAreDeprecated(t *testing.T) {
	t.Parallel()
	schema := renderSchema(t)

	for _, tok := range []string{
		"observe:index/monitor:Monitor",
		"observe:index/monitorAction:MonitorAction",
		"observe:index/monitorActionAttachment:MonitorActionAttachment",
	} {
		res, ok := schema.Resources[tok]
		require.True(t, ok, tok)
		assert.NotEmpty(t, res.DeprecationMessage, "%s should be deprecated", tok)
	}

	for _, tok := range []string{
		"observe:index/getMonitor:getMonitor",
		"observe:index/getMonitorAction:getMonitorAction",
	} {
		fn, ok := schema.Functions[tok]
		require.True(t, ok, tok)
		assert.NotEmpty(t, fn.DeprecationMessage, "%s should be deprecated", tok)
	}

	// MonitorV2 itself must stay clean, or the deprecation message is on the
	// wrong resource.
	v2, ok := schema.Resources["observe:index/monitorV2:MonitorV2"]
	require.True(t, ok)
	assert.Empty(t, v2.DeprecationMessage)
}

// TestUpstreamResourceCoverage fails loudly when upstream adds resources, so
// that a version bump cannot silently ship an unreviewed surface.
func TestUpstreamResourceCoverage(t *testing.T) {
	t.Parallel()
	schema := renderSchema(t)
	assert.Equal(t, 46, len(schema.Resources),
		"upstream resource count changed; review the new resources, then update this number")
	assert.Equal(t, 28, len(schema.Functions),
		"upstream data source count changed; review the new data sources, then update this number")
}
