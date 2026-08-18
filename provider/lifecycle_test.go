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
	"os"
	"path/filepath"
	"testing"

	"github.com/pulumi/pulumi-terraform-bridge/v3/pkg/tfbridge"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/plugin"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/Harshal96/pulumi-observeinc-monitors/provider/pkg/observemock"
)

const monitorV2URN = "urn:pulumi:test::observe::observe:index/monitorV2:MonitorV2::credit-burn"

// newTestServer boots the bridged provider as a Pulumi resource-provider gRPC
// server and configures it against the mock Observe API.
func newTestServer(t *testing.T, mock *observemock.Server) pulumirpc.ResourceProviderServer {
	t.Helper()
	ctx := context.Background()

	raw, err := os.ReadFile(filepath.Clean(committedSchemaPath))
	require.NoError(t, err)

	info := Provider()
	server := tfbridge.NewProvider(ctx, nil, "observe", info.Version, info.P, info, raw)

	cfg := marshal(t, resource.PropertyMap{
		"customer": resource.NewStringProperty(observemock.Customer),
		"apiToken": resource.NewStringProperty(observemock.APIToken),
		"domain":   resource.NewStringProperty(observemock.Domain),
	})

	_, err = server.CheckConfig(ctx, &pulumirpc.CheckRequest{
		Urn:  "urn:pulumi:test::observe::pulumi:providers:observe::default",
		News: cfg,
	})
	require.NoError(t, err)

	_, err = server.Configure(ctx, &pulumirpc.ConfigureRequest{
		Args:                   cfg,
		AcceptSecrets:          true,
		AcceptResources:        true,
		SendsOldInputs:         true,
		SendsOldInputsToDelete: true,
	})
	require.NoError(t, err)

	return server
}

// thresholdMonitor is a complete, valid MonitorV2: a credit-burn threshold alert
// grouped by dashboard, matching the shape in examples/.
func thresholdMonitor(description string) resource.PropertyMap {
	return resource.NewPropertyMapFromMap(map[string]any{
		"name":                   "credit-burn",
		"description":            description,
		"ruleKind":               "threshold",
		"lookbackTime":           "10m0s",
		"dataStabilizationDelay": "0s",
		"inputs": map[string]any{
			"usage": "o:::dataset:41042069",
		},
		"stages": []any{
			map[string]any{
				"pipeline": "align 1m, frame(back: 1h), " +
					"A_credits_sum:sum(m(\"credits_adhoc_query\"))\n" +
					"aggregate A_credits_sum:sum(A_credits_sum), group_by(^Dashboard...)",
			},
		},
		"groupings": []any{
			map[string]any{
				"linkColumn": map[string]any{"name": "Dashboard"},
			},
		},
		"rules": []any{
			map[string]any{
				"level": "error",
				"threshold": map[string]any{
					"aggregation":     "all_of",
					"valueColumnName": "A_credits_sum",
					"compareValues": []any{
						map[string]any{
							"compareFn":    "greater",
							"valueFloat64": 100.0,
						},
					},
				},
			},
		},
	})
}

// TestMonitorV2Lifecycle drives Check -> Create -> Read -> Update -> Delete
// through the real bridge against the mock Observe API. It is the end-to-end
// check that the bridged provider speaks Observe's wire protocol correctly, and
// it runs with no Observe account.
func TestMonitorV2Lifecycle(t *testing.T) {
	// No t.Parallel: observemock.Start takes over http.DefaultTransport.
	ctx := context.Background()
	mock := observemock.Start(t)
	server := newTestServer(t, mock)

	// Check: validates and applies defaults.
	checked, err := server.Check(ctx, &pulumirpc.CheckRequest{
		Urn:  monitorV2URN,
		News: marshal(t, thresholdMonitor("Credit usage monitor")),
	})
	require.NoError(t, err)
	require.Empty(t, checked.Failures, "valid monitor should not produce check failures")

	// Create.
	created, err := server.Create(ctx, &pulumirpc.CreateRequest{
		Urn:        monitorV2URN,
		Properties: checked.Inputs,
	})
	require.NoError(t, err)
	require.NotEmpty(t, created.Id)
	assert.Equal(t, 1, mock.MonitorCount())

	props := unmarshal(t, created.Properties)
	assert.Equal(t, "Credit usage monitor", props["description"].StringValue())
	assert.Equal(t, "threshold", props["ruleKind"].StringValue())
	assert.Equal(t, "o:::monitorv2:"+created.Id, props["oid"].StringValue())

	// The monitor Observe stored must carry the rule we sent, at the right path.
	stored, ok := mock.Monitor(created.Id)
	require.True(t, ok)
	rules := stored["definition"].(map[string]any)["rules"].([]any)
	require.Len(t, rules, 1)
	threshold := rules[0].(map[string]any)["threshold"].(map[string]any)
	assert.Equal(t, "AllOf", threshold["aggregation"],
		"the provider must convert snake_case Pulumi input to Observe's PascalCase enum")
	assert.Equal(t, "A_credits_sum", threshold["valueColumnName"])

	// Read: refresh must round-trip without drifting.
	read, err := server.Read(ctx, &pulumirpc.ReadRequest{
		Urn:        monitorV2URN,
		Id:         created.Id,
		Properties: created.Properties,
		Inputs:     checked.Inputs,
	})
	require.NoError(t, err)
	assert.Equal(t, created.Id, read.Id)
	readProps := unmarshal(t, read.Properties)
	assert.Equal(t, "Credit usage monitor", readProps["description"].StringValue())

	// Update: description change must be an in-place update, not a replace.
	updatedInputs := marshal(t, thresholdMonitor("Credit usage monitor (revised)"))
	diff, err := server.Diff(ctx, &pulumirpc.DiffRequest{
		Urn:  monitorV2URN,
		Id:   created.Id,
		Olds: created.Properties,
		News: updatedInputs,
	})
	require.NoError(t, err)
	assert.Empty(t, diff.Replaces, "changing description must not force replacement")
	assert.Equal(t, pulumirpc.DiffResponse_DIFF_SOME, diff.Changes)

	updated, err := server.Update(ctx, &pulumirpc.UpdateRequest{
		Urn:  monitorV2URN,
		Id:   created.Id,
		Olds: created.Properties,
		News: updatedInputs,
	})
	require.NoError(t, err)
	assert.Equal(t, "Credit usage monitor (revised)",
		unmarshal(t, updated.Properties)["description"].StringValue())
	assert.Equal(t, 1, mock.MonitorCount(), "update must not create a second monitor")

	// Delete.
	_, err = server.Delete(ctx, &pulumirpc.DeleteRequest{
		Urn:        monitorV2URN,
		Id:         created.Id,
		Properties: updated.Properties,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, mock.MonitorCount())

	// Every call must have carried Observe's two-part bearer credential.
	for _, req := range mock.Requests() {
		assert.Equal(t, "Bearer "+observemock.Customer+" "+observemock.APIToken,
			req.Authorization)
	}
	assert.Subset(t, mock.OperationNames(),
		[]string{"saveMonitorV2WithActions", "getMonitorV2", "deleteMonitorV2"})
}

// TestMonitorV2ReportsUpstreamErrors checks that an Observe-side failure surfaces
// as a Pulumi error rather than a silently empty resource.
func TestMonitorV2ReportsUpstreamErrors(t *testing.T) {
	// No t.Parallel: observemock.Start takes over http.DefaultTransport.
	ctx := context.Background()
	mock := observemock.Start(t)
	server := newTestServer(t, mock)

	mock.FailOperation("saveMonitorV2WithActions", "invalid OPAL: unknown verb 'alignn'")

	_, err := server.Create(ctx, &pulumirpc.CreateRequest{
		Urn:        monitorV2URN,
		Properties: marshal(t, thresholdMonitor("bad pipeline")),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown verb")
	assert.Equal(t, 0, mock.MonitorCount())
}

// TestMonitorV2RejectsInvalidInput checks that upstream's ValidateDiagFunc rules
// still fire through the bridge, so bad programs fail at `pulumi preview` rather
// than at apply time.
func TestMonitorV2RejectsInvalidInput(t *testing.T) {
	// No t.Parallel: observemock.Start takes over http.DefaultTransport.
	ctx := context.Background()
	mock := observemock.Start(t)
	server := newTestServer(t, mock)

	bad := thresholdMonitor("bad inputs")
	bad["inputs"] = resource.NewObjectProperty(resource.PropertyMap{
		"usage": resource.NewStringProperty("not-an-oid"),
	})

	checked, err := server.Check(ctx, &pulumirpc.CheckRequest{
		Urn:  monitorV2URN,
		News: marshal(t, bad),
	})
	require.NoError(t, err)
	require.NotEmpty(t, checked.Failures,
		"a malformed dataset OID must be rejected during preview")
	assert.Contains(t, checked.Failures[0].Reason, "invalid oid")
}

// TestProviderRejectsBadCredentials proves the Authorization header contract is
// actually enforced end to end rather than assumed.
func TestProviderRejectsBadCredentials(t *testing.T) {
	// No t.Parallel: observemock.Start takes over http.DefaultTransport.
	ctx := context.Background()
	mock := observemock.Start(t)

	raw, err := os.ReadFile(filepath.Clean(committedSchemaPath))
	require.NoError(t, err)
	info := Provider()
	server := tfbridge.NewProvider(ctx, nil, "observe", info.Version, info.P, info, raw)

	_, err = server.Configure(ctx, &pulumirpc.ConfigureRequest{
		Args: marshal(t, resource.PropertyMap{
			"customer": resource.NewStringProperty(observemock.Customer),
			"apiToken": resource.NewStringProperty("wrong-token"),
			"domain":   resource.NewStringProperty(observemock.Domain),
		}),
		AcceptSecrets:   true,
		AcceptResources: true,
	})
	require.NoError(t, err)

	_, err = server.Create(ctx, &pulumirpc.CreateRequest{
		Urn:        monitorV2URN,
		Properties: marshal(t, thresholdMonitor("unauthorized")),
	})
	require.Error(t, err)
	assert.Equal(t, 0, mock.MonitorCount())
}

// TestMonitorDocsAreComplete keeps the monitor surface fully documented. Upstream
// leaves parts of it blank; docs.go backfills them. If upstream adds an
// undocumented monitor property, this fails and the table in docs.go is updated.
func TestMonitorDocsAreComplete(t *testing.T) {
	t.Parallel()
	schema := renderSchema(t)

	for _, tok := range []string{
		"observe:index/monitorV2:MonitorV2",
		"observe:index/monitorV2Action:MonitorV2Action",
	} {
		res, ok := schema.Resources[tok]
		require.True(t, ok, tok)
		assert.NotEmpty(t, res.Description, "%s has no resource description", tok)
		for name, prop := range res.InputProperties {
			assert.NotEmptyf(t, prop.Description,
				"%s.%s is undocumented; add it to missingDescriptions in docs.go",
				tok, name)
		}
	}
}

func marshal(t *testing.T, props resource.PropertyMap) *structpb.Struct {
	t.Helper()
	s, err := plugin.MarshalProperties(props, plugin.MarshalOptions{
		KeepSecrets:   true,
		KeepResources: true,
		KeepUnknowns:  true,
	})
	require.NoError(t, err)
	return s
}

func unmarshal(t *testing.T, s *structpb.Struct) resource.PropertyMap {
	t.Helper()
	props, err := plugin.UnmarshalProperties(s, plugin.MarshalOptions{
		KeepSecrets:   true,
		KeepResources: true,
		KeepUnknowns:  true,
	})
	require.NoError(t, err)
	return props
}
