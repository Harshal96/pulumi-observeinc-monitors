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
	pschema "github.com/pulumi/pulumi/pkg/v3/codegen/schema"
)

// Parts of the upstream schema carry no descriptions, so the generated SDKs and
// the Pulumi Registry would ship bare property names. tfbridge.SchemaInfo has no
// Description field, so the gap is closed in a schema post-processor instead.
//
// Only descriptions that are *missing* upstream are filled in; anything upstream
// documents is left untouched so that upstream stays the source of truth.
// TestMonitorDocsAreComplete fails if a monitor property is still undocumented,
// which is what keeps this table honest as upstream evolves.
var missingDescriptions = map[string]map[string]string{
	"observe:index/monitorV2Action:MonitorV2Action": {
		"name": "Name of the shared action. Referenced by monitors through " +
			"`actionRules[].oid`.",
		"type": "Delivery mechanism for the action. One of `email` or `webhook`; " +
			"the matching block must also be set.",
		"description": "Human-readable description of what this action does.",
		"email": "Email delivery configuration. Set when `type` is `email`; " +
			"mutually exclusive with `webhook`.",
		"webhook": "Webhook delivery configuration. Set when `type` is `webhook`; " +
			"mutually exclusive with `email`.",
		"workspace": "OID of the workspace this action belongs to. Deprecated " +
			"upstream: the workspace is inferred from the API credentials.",
	},
	"observe:index/MonitorV2ActionEmail:MonitorV2ActionEmail": {
		"subject":   "Subject line of the notification email. Supports mustache templating.",
		"body":      "Body of the notification email. Supports mustache templating.",
		"addresses": "Literal email addresses to notify.",
		"users":     "Observe user IDs to notify.",
		"fragments": "JSON-encoded template fragments made available to `subject` and `body`.",
	},
	"observe:index/MonitorV2ActionWebhook:MonitorV2ActionWebhook": {
		"url":       "Destination URL for the webhook request.",
		"method":    "HTTP method used for the webhook request, for example `POST`.",
		"body":      "Request body. Supports mustache templating.",
		"fragments": "JSON-encoded template fragments made available to `body` and `url`.",
		"headers":   "Additional HTTP headers to send with the request.",
	},
	"observe:index/MonitorV2ActionWebhookHeader:MonitorV2ActionWebhookHeader": {
		"header": "Header name.",
		"value":  "Header value. Supports mustache templating.",
	},
	"observe:index/monitorV2:MonitorV2": {
		"customVariables": "JSON-encoded object of custom variables made available " +
			"to action templates rendered for this monitor.",
	},
}

// backfillDescriptions applies missingDescriptions to the generated schema.
func backfillDescriptions(spec *pschema.PackageSpec) {
	for token, props := range missingDescriptions {
		if res, ok := spec.Resources[token]; ok {
			for name, desc := range props {
				fillProperty(res.InputProperties, name, desc)
				fillProperty(res.Properties, name, desc)
			}
			spec.Resources[token] = res
			continue
		}
		if typ, ok := spec.Types[token]; ok {
			for name, desc := range props {
				fillProperty(typ.Properties, name, desc)
			}
			spec.Types[token] = typ
		}
	}
}

func fillProperty(props map[string]pschema.PropertySpec, name, desc string) {
	prop, ok := props[name]
	if !ok || prop.Description != "" {
		return
	}
	prop.Description = desc
	props[name] = prop
}
