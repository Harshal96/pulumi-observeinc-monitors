import * as pulumi from "@pulumi/pulumi";
import * as observe from "pulumi-observeinc-monitors";

// Every tenant has a "Default" workspace and the usage metrics dataset, so this
// program runs against a fresh Observe account with no prior setup.
const defaultWorkspace = observe.getWorkspaceOutput({ name: "Default" });

const usageMetrics = observe.getDatasetOutput({
    workspace: defaultWorkspace.oid,
    name: "usage/Observe Usage Metrics",
});

// A shared action is defined once and attached to any number of monitors by OID,
// so changing where alerts go does not mean editing monitor definitions.
const oncallEmail = new observe.MonitorV2Action("oncall-email", {
    name: "oncall-email",
    type: "email",
    description: "Notifies the platform on-call rotation.",
    email: {
        subject: "[Observe] {{ monitor.name }} is {{ alarm.level }}",
        body: [
            "Monitor: {{ monitor.name }}",
            "Level:   {{ alarm.level }}",
            "Group:   {{ alarm.groupName }}",
        ].join("\n"),
        addresses: ["platform-oncall@example.com"],
    },
});

// Threshold monitor: alert when ad-hoc query credit burn exceeds 100 credits in
// an hour, evaluated per dashboard so each one alarms independently.
const creditBurn = new observe.MonitorV2("credit-burn", {
    name: "credit-burn",
    description: "Ad-hoc query credit burn above 100 credits/hour.",
    ruleKind: "threshold",

    // Keys are labels the pipeline refers to; values are dataset OIDs.
    inputs: {
        usage: usageMetrics.oid,
    },

    stages: [{
        pipeline: `align 1m, frame(back: 1h), A_credits_sum:sum(m("credits_adhoc_query"))
aggregate A_credits_sum:sum(A_credits_sum), group_by(^Dashboard...)`,
    }],

    // One alarm per dashboard rather than one alarm for the whole tenant.
    groupings: [{
        linkColumn: { name: "Dashboard" },
    }],

    // Required in practice: upstream's read path dereferences this without a nil
    // check, so a monitor created without it panics on the next refresh.
    lookbackTime: "10m0s",
    dataStabilizationDelay: "0s",

    rules: [{
        level: "error",
        threshold: {
            aggregation: "all_of",
            valueColumnName: "A_credits_sum",
            // Terraform writes value_float64 = [100]; the bridge flattens the
            // single-element list, so Pulumi takes a plain number.
            compareValues: [{ compareFn: "greater", valueFloat64: 100 }],
        },
    }],

    // Without this, a dashboard that stops reporting entirely is
    // indistinguishable from one burning zero credits.
    noDataRules: {
        expiration: "24h0m0s",
        threshold: {
            aggregation: "all_of",
            valueColumnName: "A_credits_sum",
        },
    },

    actionRules: [{
        oid: oncallEmail.oid,
        levels: ["error"],
        sendEndNotifications: true,
        sendRemindersInterval: "1h0m0s",
    }],
});

// Anomaly monitor: alert when credit burn deviates from its own recent baseline
// rather than from a fixed number, which is what you want for a metric whose
// normal level drifts with usage.
const creditAnomaly = new observe.MonitorV2("credit-anomaly", {
    name: "credit-anomaly",
    description: "Credit burn more than 3 standard deviations from baseline.",
    ruleKind: "anomaly",
    lookbackTime: "30m0s",

    inputs: {
        usage: usageMetrics.oid,
    },

    stages: [{
        pipeline: `align 2m, frame(back: 2m), A_credits_sum:sum(m("credits_adhoc_query"))/to_minutes(bin_size())
aggregate A_credits_sum:sum(A_credits_sum), group_by(^Dataset...)`,
    }],

    groupings: [{
        linkColumn: { name: "Dataset" },
    }],

    // Anomaly monitors put the detection algorithm in ruleTemplate; the
    // individual rules below only choose severity thresholds.
    ruleTemplate: {
        anomaly: {
            valueColumnName: "A_credits_sum",
            compareFn: "above",
            basicAlgorithm: { numStandardDeviations: 3 },
        },
    },

    rules: [
        { level: "informational", anomaly: { comparePercentage: 50 } },
        { level: "warning", anomaly: { comparePercentage: 75 } },
    ],
});

export const creditBurnOid = creditBurn.oid;
export const creditAnomalyOid = creditAnomaly.oid;
export const oncallEmailOid = oncallEmail.oid;
export const workspace = pulumi.output(defaultWorkspace).apply(w => w.oid);
