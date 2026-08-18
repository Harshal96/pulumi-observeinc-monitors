package main

import (
	"github.com/Harshal96/pulumi-observeinc-monitors/sdk/go/observe"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		// Every tenant has a "Default" workspace and the usage metrics dataset,
		// so this program runs against a fresh Observe account with no setup.
		defaultWorkspace, err := observe.GetWorkspace(ctx, &observe.GetWorkspaceArgs{
			Name: pulumi.StringRef("Default"),
		}, nil)
		if err != nil {
			return err
		}

		usageMetrics, err := observe.LookupDataset(ctx, &observe.LookupDatasetArgs{
			Workspace: pulumi.StringRef(defaultWorkspace.Oid),
			Name:      pulumi.StringRef("usage/Observe Usage Metrics"),
		}, nil)
		if err != nil {
			return err
		}

		// A shared action is defined once and attached to any number of monitors
		// by OID, so changing where alerts go does not mean editing monitors.
		oncallEmail, err := observe.NewMonitorV2Action(ctx, "oncall-email", &observe.MonitorV2ActionArgs{
			Name:        pulumi.String("oncall-email"),
			Type:        pulumi.String("email"),
			Description: pulumi.String("Notifies the platform on-call rotation."),
			Email: &observe.MonitorV2ActionEmailArgs{
				Subject: pulumi.String("[Observe] {{ monitor.name }} is {{ alarm.level }}"),
				Body: pulumi.String("Monitor: {{ monitor.name }}\n" +
					"Level:   {{ alarm.level }}\n" +
					"Group:   {{ alarm.groupName }}"),
				Addresses: pulumi.StringArray{
					pulumi.String("platform-oncall@example.com"),
				},
			},
		})
		if err != nil {
			return err
		}

		// Threshold monitor: alert when ad-hoc query credit burn exceeds 100
		// credits in an hour, evaluated per dashboard so each alarms separately.
		creditBurn, err := observe.NewMonitorV2(ctx, "credit-burn", &observe.MonitorV2Args{
			Name:        pulumi.String("credit-burn"),
			Description: pulumi.String("Ad-hoc query credit burn above 100 credits/hour."),
			RuleKind:    pulumi.String("threshold"),

			// Keys are labels the pipeline refers to; values are dataset OIDs.
			Inputs: pulumi.StringMap{
				"usage": pulumi.String(usageMetrics.Oid),
			},

			Stages: observe.MonitorV2StageArray{
				&observe.MonitorV2StageArgs{
					Pipeline: pulumi.String(
						"align 1m, frame(back: 1h), A_credits_sum:sum(m(\"credits_adhoc_query\"))\n" +
							"aggregate A_credits_sum:sum(A_credits_sum), group_by(^Dashboard...)"),
				},
			},

			// One alarm per dashboard rather than one for the whole tenant.
			Groupings: observe.MonitorV2GroupingArray{
				&observe.MonitorV2GroupingArgs{
					LinkColumn: &observe.MonitorV2GroupingLinkColumnArgs{
						Name: pulumi.String("Dashboard"),
					},
				},
			},

			// Required in practice: upstream's read path dereferences this
			// without a nil check, so omitting it panics on the next refresh.
			LookbackTime:           pulumi.String("10m0s"),
			DataStabilizationDelay: pulumi.String("0s"),

			Rules: observe.MonitorV2RuleArray{
				&observe.MonitorV2RuleArgs{
					Level: pulumi.String("error"),
					Threshold: &observe.MonitorV2RuleThresholdArgs{
						Aggregation:     pulumi.String("all_of"),
						ValueColumnName: pulumi.String("A_credits_sum"),
						// Terraform writes value_float64 = [100]; the bridge
						// flattens the single-element list to a plain number.
						CompareValues: observe.MonitorV2RuleThresholdCompareValueArray{
							&observe.MonitorV2RuleThresholdCompareValueArgs{
								CompareFn:    pulumi.String("greater"),
								ValueFloat64: pulumi.Float64(100),
							},
						},
					},
				},
			},

			// Without this, a dashboard that stops reporting entirely looks
			// identical to one burning zero credits.
			NoDataRules: &observe.MonitorV2NoDataRulesArgs{
				Expiration: pulumi.String("24h0m0s"),
				Threshold: &observe.MonitorV2NoDataRulesThresholdArgs{
					Aggregation:     pulumi.String("all_of"),
					ValueColumnName: pulumi.String("A_credits_sum"),
				},
			},

			ActionRules: observe.MonitorV2ActionRuleArray{
				&observe.MonitorV2ActionRuleArgs{
					Oid:                   oncallEmail.Oid,
					Levels:                pulumi.StringArray{pulumi.String("error")},
					SendEndNotifications:  pulumi.Bool(true),
					SendRemindersInterval: pulumi.String("1h0m0s"),
				},
			},
		})
		if err != nil {
			return err
		}

		// Anomaly monitor: alert on deviation from the metric's own recent
		// baseline rather than a fixed number, which is what you want when the
		// normal level drifts with usage.
		creditAnomaly, err := observe.NewMonitorV2(ctx, "credit-anomaly", &observe.MonitorV2Args{
			Name:         pulumi.String("credit-anomaly"),
			Description:  pulumi.String("Credit burn more than 3 standard deviations from baseline."),
			RuleKind:     pulumi.String("anomaly"),
			LookbackTime: pulumi.String("30m0s"),

			Inputs: pulumi.StringMap{
				"usage": pulumi.String(usageMetrics.Oid),
			},

			Stages: observe.MonitorV2StageArray{
				&observe.MonitorV2StageArgs{
					Pipeline: pulumi.String(
						"align 2m, frame(back: 2m), A_credits_sum:sum(m(\"credits_adhoc_query\"))/to_minutes(bin_size())\n" +
							"aggregate A_credits_sum:sum(A_credits_sum), group_by(^Dataset...)"),
				},
			},

			Groupings: observe.MonitorV2GroupingArray{
				&observe.MonitorV2GroupingArgs{
					LinkColumn: &observe.MonitorV2GroupingLinkColumnArgs{
						Name: pulumi.String("Dataset"),
					},
				},
			},

			// Anomaly monitors put the detection algorithm in RuleTemplate; the
			// individual rules below only choose severity thresholds.
			RuleTemplate: &observe.MonitorV2RuleTemplateArgs{
				Anomaly: &observe.MonitorV2RuleTemplateAnomalyArgs{
					ValueColumnName: pulumi.String("A_credits_sum"),
					CompareFn:       pulumi.String("above"),
					BasicAlgorithm: &observe.MonitorV2RuleTemplateAnomalyBasicAlgorithmArgs{
						NumStandardDeviations: pulumi.Int(3),
					},
				},
			},

			Rules: observe.MonitorV2RuleArray{
				&observe.MonitorV2RuleArgs{
					Level: pulumi.String("informational"),
					Anomaly: &observe.MonitorV2RuleAnomalyArgs{
						ComparePercentage: pulumi.Int(50),
					},
				},
				&observe.MonitorV2RuleArgs{
					Level: pulumi.String("warning"),
					Anomaly: &observe.MonitorV2RuleAnomalyArgs{
						ComparePercentage: pulumi.Int(75),
					},
				},
			},
		})
		if err != nil {
			return err
		}

		ctx.Export("creditBurnOid", creditBurn.Oid)
		ctx.Export("creditAnomalyOid", creditAnomaly.Oid)
		ctx.Export("oncallEmailOid", oncallEmail.Oid)
		ctx.Export("workspace", pulumi.String(defaultWorkspace.Oid))
		return nil
	})
}
