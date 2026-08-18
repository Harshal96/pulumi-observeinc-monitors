using System.Collections.Generic;
using Pulumi;
using Observe = Pulumi.Observe;

return await Deployment.RunAsync(() =>
{
    // Every tenant has a "Default" workspace and the usage metrics dataset, so
    // this program runs against a fresh Observe account with no prior setup.
    var defaultWorkspace = Observe.GetWorkspace.Invoke(new()
    {
        Name = "Default",
    });

    var usageMetrics = Observe.GetDataset.Invoke(new()
    {
        Workspace = defaultWorkspace.Apply(w => w.Oid),
        Name = "usage/Observe Usage Metrics",
    });

    // A shared action is defined once and attached to any number of monitors by
    // OID, so changing where alerts go does not mean editing monitor definitions.
    var oncallEmail = new Observe.MonitorV2Action("oncall-email", new()
    {
        Name = "oncall-email",
        Type = "email",
        Description = "Notifies the platform on-call rotation.",
        Email = new Observe.Inputs.MonitorV2ActionEmailArgs
        {
            Subject = "[Observe] {{ monitor.name }} is {{ alarm.level }}",
            Body = "Monitor: {{ monitor.name }}\n"
                 + "Level:   {{ alarm.level }}\n"
                 + "Group:   {{ alarm.groupName }}",
            Addresses = new[] { "platform-oncall@example.com" },
        },
    });

    // Threshold monitor: alert when ad-hoc query credit burn exceeds 100 credits
    // in an hour, evaluated per dashboard so each one alarms independently.
    var creditBurn = new Observe.MonitorV2("credit-burn", new()
    {
        Name = "credit-burn",
        Description = "Ad-hoc query credit burn above 100 credits/hour.",
        RuleKind = "threshold",

        // Keys are labels the pipeline refers to; values are dataset OIDs.
        Inputs =
        {
            { "usage", usageMetrics.Apply(d => d.Oid) },
        },

        Stages = new[]
        {
            new Observe.Inputs.MonitorV2StageArgs
            {
                Pipeline = "align 1m, frame(back: 1h), A_credits_sum:sum(m(\"credits_adhoc_query\"))\n"
                         + "aggregate A_credits_sum:sum(A_credits_sum), group_by(^Dashboard...)",
            },
        },

        // One alarm per dashboard rather than one alarm for the whole tenant.
        Groupings = new[]
        {
            new Observe.Inputs.MonitorV2GroupingArgs
            {
                LinkColumn = new Observe.Inputs.MonitorV2GroupingLinkColumnArgs
                {
                    Name = "Dashboard",
                },
            },
        },

        // Required in practice: upstream's read path dereferences this without a
        // nil check, so a monitor created without it panics on the next refresh.
        LookbackTime = "10m0s",
        DataStabilizationDelay = "0s",

        Rules = new[]
        {
            new Observe.Inputs.MonitorV2RuleArgs
            {
                Level = "error",
                Threshold = new Observe.Inputs.MonitorV2RuleThresholdArgs
                {
                    Aggregation = "all_of",
                    ValueColumnName = "A_credits_sum",
                    // Terraform writes value_float64 = [100]; the bridge flattens
                    // the single-element list, so Pulumi takes a plain number.
                    CompareValues = new[]
                    {
                        new Observe.Inputs.MonitorV2RuleThresholdCompareValueArgs
                        {
                            CompareFn = "greater",
                            ValueFloat64 = 100,
                        },
                    },
                },
            },
        },

        // Without this, a dashboard that stops reporting entirely is
        // indistinguishable from one burning zero credits.
        NoDataRules = new Observe.Inputs.MonitorV2NoDataRulesArgs
        {
            Expiration = "24h0m0s",
            Threshold = new Observe.Inputs.MonitorV2NoDataRulesThresholdArgs
            {
                Aggregation = "all_of",
                ValueColumnName = "A_credits_sum",
            },
        },

        ActionRules = new[]
        {
            new Observe.Inputs.MonitorV2ActionRuleArgs
            {
                Oid = oncallEmail.Oid,
                Levels = new[] { "error" },
                SendEndNotifications = true,
                SendRemindersInterval = "1h0m0s",
            },
        },
    });

    // Anomaly monitor: alert when credit burn deviates from its own recent
    // baseline rather than from a fixed number, which is what you want for a
    // metric whose normal level drifts with usage.
    var creditAnomaly = new Observe.MonitorV2("credit-anomaly", new()
    {
        Name = "credit-anomaly",
        Description = "Credit burn more than 3 standard deviations from baseline.",
        RuleKind = "anomaly",
        LookbackTime = "30m0s",

        Inputs =
        {
            { "usage", usageMetrics.Apply(d => d.Oid) },
        },

        Stages = new[]
        {
            new Observe.Inputs.MonitorV2StageArgs
            {
                Pipeline = "align 2m, frame(back: 2m), A_credits_sum:sum(m(\"credits_adhoc_query\"))/to_minutes(bin_size())\n"
                         + "aggregate A_credits_sum:sum(A_credits_sum), group_by(^Dataset...)",
            },
        },

        Groupings = new[]
        {
            new Observe.Inputs.MonitorV2GroupingArgs
            {
                LinkColumn = new Observe.Inputs.MonitorV2GroupingLinkColumnArgs
                {
                    Name = "Dataset",
                },
            },
        },

        // Anomaly monitors put the detection algorithm in RuleTemplate; the
        // individual rules below only choose severity thresholds.
        RuleTemplate = new Observe.Inputs.MonitorV2RuleTemplateArgs
        {
            Anomaly = new Observe.Inputs.MonitorV2RuleTemplateAnomalyArgs
            {
                ValueColumnName = "A_credits_sum",
                CompareFn = "above",
                BasicAlgorithm = new Observe.Inputs.MonitorV2RuleTemplateAnomalyBasicAlgorithmArgs
                {
                    NumStandardDeviations = 3,
                },
            },
        },

        Rules = new[]
        {
            new Observe.Inputs.MonitorV2RuleArgs
            {
                Level = "informational",
                Anomaly = new Observe.Inputs.MonitorV2RuleAnomalyArgs
                {
                    ComparePercentage = 50,
                },
            },
            new Observe.Inputs.MonitorV2RuleArgs
            {
                Level = "warning",
                Anomaly = new Observe.Inputs.MonitorV2RuleAnomalyArgs
                {
                    ComparePercentage = 75,
                },
            },
        },
    });

    return new Dictionary<string, object?>
    {
        ["creditBurnOid"] = creditBurn.Oid,
        ["creditAnomalyOid"] = creditAnomaly.Oid,
        ["oncallEmailOid"] = oncallEmail.Oid,
        ["workspace"] = defaultWorkspace.Apply(w => w.Oid),
    };
});
