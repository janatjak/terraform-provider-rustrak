// SPDX-License-Identifier: MPL-2.0

// Package metricmonitor implements the rustrak_metric_monitor resource.
package metricmonitor

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

// resourceModel is the state of a rustrak_metric_monitor resource. What the
// monitor last measured is left out: it changes at every evaluation.
type resourceModel struct {
	ID            types.String  `tfsdk:"id"`
	ProjectID     types.Int64   `tfsdk:"project_id"`
	Name          types.String  `tfsdk:"name"`
	MetricName    types.String  `tfsdk:"metric_name"`
	MetricType    types.String  `tfsdk:"metric_type"`
	MetricUnit    types.String  `tfsdk:"metric_unit"`
	Aggregate     types.String  `tfsdk:"aggregate"`
	Query         types.String  `tfsdk:"query"`
	Environment   types.String  `tfsdk:"environment"`
	WindowMinutes types.Int64   `tfsdk:"window_minutes"`
	Comparison    types.String  `tfsdk:"comparison"`
	Threshold     types.Float64 `tfsdk:"threshold"`
}

// identityModel identifies a monitor for import blocks and resource identity.
type identityModel struct {
	ProjectID types.Int64  `tfsdk:"project_id"`
	ID        types.String `tfsdk:"id"`
}

// request is the whole monitor. Rustrak replaces a monitor whole on update,
// so an optional setting the plan leaves out is sent as null, which clears
// it.
func request(plan resourceModel) rustrakapi.MetricMonitorInput {
	return rustrakapi.MetricMonitorInput{
		Name:          plan.Name.ValueString(),
		MetricName:    plan.MetricName.ValueString(),
		MetricType:    rustrakapi.MetricType(plan.MetricType.ValueString()),
		MetricUnit:    nullableString(plan.MetricUnit),
		Aggregate:     rustrakapi.MetricAggregate(plan.Aggregate.ValueString()),
		Query:         nullableString(plan.Query),
		Environment:   nullableString(plan.Environment),
		WindowMinutes: plan.WindowMinutes.ValueInt64(),
		Comparison:    rustrakapi.ThresholdComparison(plan.Comparison.ValueString()),
		Threshold:     plan.Threshold.ValueFloat64(),
	}
}

func nullableString(value types.String) nullable.Nullable[string] {
	if value.IsNull() {
		return nullable.NewNullNullable[string]()
	}

	return nullable.NewNullableWithValue(value.ValueString())
}

// readFrom copies a monitor returned by the API into m.
func (m *resourceModel) readFrom(monitor *rustrakapi.MetricMonitor) {
	m.ID = types.StringValue(monitor.Id.String())
	m.ProjectID = types.Int64Value(int64(monitor.ProjectId))
	m.Name = types.StringValue(monitor.Name)
	m.MetricName = types.StringValue(monitor.MetricName)
	m.MetricType = types.StringValue(string(monitor.MetricType))
	m.MetricUnit = common.StringFromNullable(monitor.MetricUnit)
	m.Aggregate = types.StringValue(string(monitor.Aggregate))
	m.Query = common.StringFromNullable(monitor.Query)
	m.Environment = common.StringFromNullable(monitor.Environment)
	m.WindowMinutes = types.Int64Value(monitor.WindowMinutes)
	m.Comparison = types.StringValue(string(monitor.Comparison))
	m.Threshold = types.Float64Value(monitor.Threshold)
}

// aggregatesOf lists the aggregates Rustrak lets a monitor read from a
// metric of each type (MetricAggregate::parse): counters their sum and its
// rates, gauges everything but percentiles, distributions everything.
var aggregatesOf = map[string][]string{
	"counter":      {"sum", "per_second", "per_minute"},
	"gauge":        {"sum", "per_second", "per_minute", "min", "max", "avg", "count"},
	"distribution": {"sum", "per_second", "per_minute", "min", "max", "avg", "count", "p50", "p75", "p90", "p95", "p99"},
}
