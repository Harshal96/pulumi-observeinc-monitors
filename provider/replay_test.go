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
	"testing"

	"github.com/pulumi/providertest/replay"

	"github.com/Harshal96/pulumi-observeinc-monitors/provider/pkg/observemock"
)

// Golden gRPC replays.
//
// These pin the exact protocol responses a Pulumi CLI sees, which is where
// bridge upgrades cause silent regressions: a mapping change that looks harmless
// in the schema can turn a no-op refresh into a diff, or an in-place update into
// a destroy-and-recreate of a production alert. Fixtures are recorded by
// `make record_golden` (see gen_golden_test.go); review any change to them.

// TestReplayDiffIsStableWhenNothingChanged pins the property that matters most
// for day-2 operation: re-running `pulumi up` on an unchanged monitor must
// report no changes. A spurious diff here means every CI run proposes to rewrite
// live alerting config.
func TestReplayDiffIsStableWhenNothingChanged(t *testing.T) {
	// No t.Parallel: observemock.Start takes over http.DefaultTransport.
	mock := observemock.Start(t)
	server := newTestServer(t, mock)
	replay.ReplayFile(t, server, "testdata/diff-no-changes.json")
}

// TestReplayDescriptionUpdateIsInPlace pins that editing a monitor's description
// is an UPDATE, never a REPLACE. Replacing a monitor deletes it and creates a
// new one, which drops alert history and can page an on-call rotation.
func TestReplayDescriptionUpdateIsInPlace(t *testing.T) {
	// No t.Parallel: observemock.Start takes over http.DefaultTransport.
	mock := observemock.Start(t)
	server := newTestServer(t, mock)
	replay.ReplayFile(t, server, "testdata/diff-description-update.json")
}

// TestReplayCheckAppliesDefaults pins the inputs the bridge synthesizes during
// preview, including the auto-generated `name`.
func TestReplayCheckAppliesDefaults(t *testing.T) {
	// No t.Parallel: observemock.Start takes over http.DefaultTransport.
	mock := observemock.Start(t)
	server := newTestServer(t, mock)
	replay.ReplayFile(t, server, "testdata/check-valid-monitor.json")
}
