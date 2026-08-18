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
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"

	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"
	"github.com/stretchr/testify/require"
)

// committedSchemaPath is relative to the provider module root, which is the
// working directory for `go test ./provider/...`.
const committedSchemaPath = "cmd/pulumi-resource-observe/schema.json"

var (
	committedSchemaOnce sync.Once
	committedSchema     pschema.PackageSpec
	committedSchemaErr  error
)

// renderSchema returns the Pulumi schema this repository ships. Assertions run
// against the committed artifact because that, not the in-memory ProviderInfo,
// is what SDK codegen and the Pulumi Registry consume.
//
// Drift between the committed schema and the live ProviderInfo is caught in CI
// by `make tfgen_check`, which regenerates and fails on a dirty tree. That check
// lives in the Makefile rather than here because tfgen must run from the repo
// root -- it resolves ProviderInfo.UpstreamRepoPath against the working
// directory, and silently produces empty descriptions otherwise -- and because
// the failure is far more readable as a `git diff` than as a Go assertion over a
// megabyte of JSON.
func renderSchema(t *testing.T) pschema.PackageSpec {
	t.Helper()
	committedSchemaOnce.Do(func() {
		var raw []byte
		raw, committedSchemaErr = os.ReadFile(filepath.Clean(committedSchemaPath))
		if committedSchemaErr != nil {
			return
		}
		committedSchemaErr = json.Unmarshal(raw, &committedSchema)
	})
	require.NoError(t, committedSchemaErr,
		"run `make tfgen` to regenerate %s", committedSchemaPath)
	return committedSchema
}
