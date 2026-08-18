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
	"encoding/json"
	"os"
	"testing"

	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/Harshal96/pulumi-observeinc-monitors/provider/pkg/observemock"
)

// TestRecordGoldenLogs rewrites the gRPC fixtures in testdata/ that
// replay_test.go asserts against. It is a generator, not a test: it is skipped
// unless GEN_GOLDEN=1, and `make record_golden` runs it.
//
// Regenerate whenever a deliberate behaviour change lands, then read the diff:
// an unexpected change in these files is the signal that the bridge upgrade or
// mapping edit altered the wire protocol Pulumi programs depend on.
func TestRecordGoldenLogs(t *testing.T) {
	if os.Getenv("GEN_GOLDEN") == "" {
		t.Skip("set GEN_GOLDEN=1 (or run `make record_golden`) to rewrite testdata/")
	}
	ctx := context.Background()
	mock := observemock.Start(t)
	server := newTestServer(t, mock)

	checkReq := &pulumirpc.CheckRequest{
		Urn:  monitorV2URN,
		News: marshal(t, thresholdMonitor("Credit usage monitor")),
	}
	checked, err := server.Check(ctx, checkReq)
	require.NoError(t, err)

	created, err := server.Create(ctx, &pulumirpc.CreateRequest{
		Urn: monitorV2URN, Properties: checked.Inputs,
	})
	require.NoError(t, err)

	noopReq := &pulumirpc.DiffRequest{
		Urn: monitorV2URN, Id: created.Id,
		Olds: created.Properties, News: checked.Inputs,
	}
	noop, err := server.Diff(ctx, noopReq)
	require.NoError(t, err)

	revised, err := server.Check(ctx, &pulumirpc.CheckRequest{
		Urn:  monitorV2URN,
		Olds: checked.Inputs,
		News: marshal(t, thresholdMonitor("Credit usage monitor (revised)")),
	})
	require.NoError(t, err)
	updateReq := &pulumirpc.DiffRequest{
		Urn: monitorV2URN, Id: created.Id,
		Olds: created.Properties, News: revised.Inputs,
	}
	update, err := server.Diff(ctx, updateReq)
	require.NoError(t, err)

	record(t, "testdata/check-valid-monitor.json",
		"/pulumirpc.ResourceProvider/Check", checkReq, checked)
	record(t, "testdata/diff-no-changes.json",
		"/pulumirpc.ResourceProvider/Diff", noopReq, noop)
	record(t, "testdata/diff-description-update.json",
		"/pulumirpc.ResourceProvider/Diff", updateReq, update)
}

func record(t *testing.T, path, method string, req, resp proto.Message) {
	t.Helper()
	marshaler := protojson.MarshalOptions{Multiline: false}

	reqJSON, err := marshaler.Marshal(req)
	require.NoError(t, err)
	respJSON, err := marshaler.Marshal(resp)
	require.NoError(t, err)

	// providertest replays a *trace*: a JSON array of gRPC log entries.
	trace := []map[string]json.RawMessage{{
		"method":   mustMarshal(t, method),
		"request":  reqJSON,
		"response": respJSON,
	}}
	out, err := json.MarshalIndent(trace, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(out, '\n'), 0o600))
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}
