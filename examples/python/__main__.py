"""Observe monitors declared with Pulumi (Python)."""

import pulumi
import pulumi_observeinc_monitors as observe

# Every tenant has a "Default" workspace and the usage metrics dataset, so this
# program runs against a fresh Observe account with no prior setup.
default_workspace = observe.get_workspace_output(name="Default")

usage_metrics = observe.get_dataset_output(
    workspace=default_workspace.oid,
    name="usage/Observe Usage Metrics",
)

# A shared action is defined once and attached to any number of monitors by OID,
# so changing where alerts go does not mean editing monitor definitions.
oncall_email = observe.MonitorV2Action(
    "oncall-email",
    name="oncall-email",
    type="email",
    description="Notifies the platform on-call rotation.",
    email={
        "subject": "[Observe] {{ monitor.name }} is {{ alarm.level }}",
        "body": "\n".join([
            "Monitor: {{ monitor.name }}",
            "Level:   {{ alarm.level }}",
            "Group:   {{ alarm.groupName }}",
        ]),
        "addresses": ["platform-oncall@example.com"],
    },
)

# Threshold monitor: alert when ad-hoc query credit burn exceeds 100 credits in
# an hour, evaluated per dashboard so each one alarms independently.
credit_burn = observe.MonitorV2(
    "credit-burn",
    name="credit-burn",
    description="Ad-hoc query credit burn above 100 credits/hour.",
    rule_kind="threshold",

    # Keys are labels the pipeline refers to; values are dataset OIDs.
    inputs={"usage": usage_metrics.oid},

    stages=[{
        "pipeline": (
            'align 1m, frame(back: 1h), A_credits_sum:sum(m("credits_adhoc_query"))\n'
            "aggregate A_credits_sum:sum(A_credits_sum), group_by(^Dashboard...)"
        ),
    }],

    # One alarm per dashboard rather than one alarm for the whole tenant.
    groupings=[{
        "link_column": {"name": "Dashboard"},
    }],

    # Required in practice: upstream's read path dereferences this without a nil
    # check, so a monitor created without it panics on the next refresh.
    lookback_time="10m0s",
    data_stabilization_delay="0s",

    rules=[{
        "level": "error",
        "threshold": {
            "aggregation": "all_of",
            "value_column_name": "A_credits_sum",
            # Terraform writes value_float64 = [100]; the bridge flattens the
            # single-element list, so Pulumi takes a plain number.
            "compare_values": [{"compare_fn": "greater", "value_float64": 100}],
        },
    }],

    # Without this, a dashboard that stops reporting entirely is
    # indistinguishable from one burning zero credits.
    no_data_rules={
        "expiration": "24h0m0s",
        "threshold": {
            "aggregation": "all_of",
            "value_column_name": "A_credits_sum",
        },
    },

    action_rules=[{
        "oid": oncall_email.oid,
        "levels": ["error"],
        "send_end_notifications": True,
        "send_reminders_interval": "1h0m0s",
    }],
)

# Anomaly monitor: alert when credit burn deviates from its own recent baseline
# rather than from a fixed number, which is what you want for a metric whose
# normal level drifts with usage.
credit_anomaly = observe.MonitorV2(
    "credit-anomaly",
    name="credit-anomaly",
    description="Credit burn more than 3 standard deviations from baseline.",
    rule_kind="anomaly",
    lookback_time="30m0s",

    inputs={"usage": usage_metrics.oid},

    stages=[{
        "pipeline": (
            'align 2m, frame(back: 2m), A_credits_sum:sum(m("credits_adhoc_query"))'
            "/to_minutes(bin_size())\n"
            "aggregate A_credits_sum:sum(A_credits_sum), group_by(^Dataset...)"
        ),
    }],

    groupings=[{
        "link_column": {"name": "Dataset"},
    }],

    # Anomaly monitors put the detection algorithm in rule_template; the
    # individual rules below only choose severity thresholds.
    rule_template={
        "anomaly": {
            "value_column_name": "A_credits_sum",
            "compare_fn": "above",
            "basic_algorithm": {"num_standard_deviations": 3},
        },
    },

    rules=[
        {"level": "informational", "anomaly": {"compare_percentage": 50}},
        {"level": "warning", "anomaly": {"compare_percentage": 75}},
    ],
)

pulumi.export("creditBurnOid", credit_burn.oid)
pulumi.export("creditAnomalyOid", credit_anomaly.oid)
pulumi.export("oncallEmailOid", oncall_email.oid)
pulumi.export("workspace", default_workspace.oid)
