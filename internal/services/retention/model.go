// SPDX-License-Identifier: MPL-2.0

// Package retention implements the rustrak_retention resource.
package retention

import (
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

// resourceID is the id of the only rustrak_retention an instance has.
const resourceID = "retention"

// Rustrak's defaults: everything kept forever, cleanup daily at 03:00 UTC.
const (
	defaultFrequency = rustrakapi.CleanupFrequencyDaily
	defaultHour      = 3
	defaultWeekday   = 0
)

type resourceModel struct {
	ID               types.String    `tfsdk:"id"`
	EventsDays       types.Int64     `tfsdk:"events_days"`
	TransactionsDays types.Int64     `tfsdk:"transactions_days"`
	LogsDays         types.Int64     `tfsdk:"logs_days"`
	UptimeDays       types.Int64     `tfsdk:"uptime_days"`
	CronsDays        types.Int64     `tfsdk:"crons_days"`
	MetricsDays      types.Int64     `tfsdk:"metrics_days"`
	ReplaysDays      types.Int64     `tfsdk:"replays_days"`
	DebugFilesDays   types.Int64     `tfsdk:"debug_files_days"`
	ProjectOverrides []overrideModel `tfsdk:"project_overrides"`
	Frequency        types.String    `tfsdk:"frequency"`
	Hour             types.Int64     `tfsdk:"hour"`
	Weekday          types.Int64     `tfsdk:"weekday"`
}

type overrideModel struct {
	ProjectID        types.Int64 `tfsdk:"project_id"`
	EventsDays       types.Int64 `tfsdk:"events_days"`
	TransactionsDays types.Int64 `tfsdk:"transactions_days"`
	LogsDays         types.Int64 `tfsdk:"logs_days"`
	UptimeDays       types.Int64 `tfsdk:"uptime_days"`
	CronsDays        types.Int64 `tfsdk:"crons_days"`
	MetricsDays      types.Int64 `tfsdk:"metrics_days"`
	ReplaysDays      types.Int64 `tfsdk:"replays_days"`
	DebugFilesDays   types.Int64 `tfsdk:"debug_files_days"`
}

// windowKeys are the retention windows this provider version manages.
// Rustrak reads a window left out of a request as "keep forever".
var windowKeys = []string{
	"events_days", "transactions_days", "logs_days", "uptime_days", "crons_days", "metrics_days", "replays_days",
	"debug_files_days",
}

// settings builds the settings to store from the plan.
func settings(plan resourceModel) rustrakapi.RetentionSettings {
	overrides := make([]rustrakapi.ProjectRetention, 0, len(plan.ProjectOverrides))
	for _, override := range plan.ProjectOverrides {
		overrides = append(overrides, rustrakapi.ProjectRetention{
			ProjectId:        int32(override.ProjectID.ValueInt64()),
			EventsDays:       common.NullableInt64(override.EventsDays),
			TransactionsDays: common.NullableInt64(override.TransactionsDays),
			LogsDays:         common.NullableInt64(override.LogsDays),
			UptimeDays:       common.NullableInt64(override.UptimeDays),
			CronsDays:        common.NullableInt64(override.CronsDays),
			MetricsDays:      common.NullableInt64(override.MetricsDays),
			ReplaysDays:      common.NullableInt64(override.ReplaysDays),
			DebugFilesDays:   common.NullableInt64(override.DebugFilesDays),
		})
	}

	return rustrakapi.RetentionSettings{
		Defaults: rustrakapi.RetentionWindows{
			EventsDays:       common.NullableInt64(plan.EventsDays),
			TransactionsDays: common.NullableInt64(plan.TransactionsDays),
			LogsDays:         common.NullableInt64(plan.LogsDays),
			UptimeDays:       common.NullableInt64(plan.UptimeDays),
			CronsDays:        common.NullableInt64(plan.CronsDays),
			MetricsDays:      common.NullableInt64(plan.MetricsDays),
			ReplaysDays:      common.NullableInt64(plan.ReplaysDays),
			DebugFilesDays:   common.NullableInt64(plan.DebugFilesDays),
		},
		Overrides: overrides,
		Frequency: rustrakapi.CleanupFrequency(plan.Frequency.ValueString()),
		Hour:      int32(plan.Hour.ValueInt64()),
		Weekday:   int32(plan.Weekday.ValueInt64()),
	}
}

// defaults are Rustrak's own settings: everything this resource manages
// kept forever, cleanup daily at 03:00 UTC.
func defaults() rustrakapi.RetentionSettings {
	forever := types.Int64Null()

	return settings(resourceModel{
		EventsDays:       forever,
		TransactionsDays: forever,
		LogsDays:         forever,
		UptimeDays:       forever,
		CronsDays:        forever,
		MetricsDays:      forever,
		ReplaysDays:      forever,
		DebugFilesDays:   forever,
		Frequency:        types.StringValue(string(defaultFrequency)),
		Hour:             types.Int64Value(defaultHour),
		Weekday:          types.Int64Value(defaultWeekday),
	})
}

// merged lays planned over the stored settings. Rustrak replaces the
// settings whole, so what this resource does not manage keeps its stored
// value: the plugin windows, and windows a newer Rustrak added. Overrides
// are matched by project; one the plan leaves out is removed whole, and a
// new one has only the windows this resource manages.
func merged(stored map[string]any, planned rustrakapi.RetentionSettings) (map[string]any, error) {
	plannedObject, err := common.ToObject(planned)
	if err != nil {
		return nil, err
	}

	result := common.MergeObject(stored, plannedObject, "frequency", "hour", "weekday")
	result["defaults"] = common.MergeObject(object(stored["defaults"]), object(plannedObject["defaults"]), windowKeys...)
	result["overrides"] = mergedOverrides(list(stored["overrides"]), list(plannedObject["overrides"]))

	return result, nil
}

func mergedOverrides(stored, planned []any) []any {
	storedByProject := make(map[any]map[string]any, len(stored))
	for _, override := range stored {
		storedByProject[object(override)["project_id"]] = object(override)
	}

	keys := slices.Concat(windowKeys, []string{"project_id"})

	result := make([]any, 0, len(planned))
	for _, override := range planned {
		plannedOverride := object(override)
		result = append(result, common.MergeObject(storedByProject[plannedOverride["project_id"]], plannedOverride, keys...))
	}

	return result
}

// object is value as a JSON object, or nil when it is not one.
func object(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

// list is value as a JSON array, or nil when it is not one.
func list(value any) []any {
	result, _ := value.([]any)
	return result
}

// readFrom copies stored settings into m.
func (m *resourceModel) readFrom(stored *rustrakapi.RetentionSettings) {
	m.ID = types.StringValue(resourceID)
	m.EventsDays = common.Int64FromNullable(stored.Defaults.EventsDays)
	m.TransactionsDays = common.Int64FromNullable(stored.Defaults.TransactionsDays)
	m.LogsDays = common.Int64FromNullable(stored.Defaults.LogsDays)
	m.UptimeDays = common.Int64FromNullable(stored.Defaults.UptimeDays)
	m.CronsDays = common.Int64FromNullable(stored.Defaults.CronsDays)
	m.MetricsDays = common.Int64FromNullable(stored.Defaults.MetricsDays)
	m.ReplaysDays = common.Int64FromNullable(stored.Defaults.ReplaysDays)
	m.DebugFilesDays = common.Int64FromNullable(stored.Defaults.DebugFilesDays)
	m.Frequency = types.StringValue(string(stored.Frequency))
	m.Hour = types.Int64Value(int64(stored.Hour))
	m.Weekday = types.Int64Value(int64(stored.Weekday))

	m.ProjectOverrides = make([]overrideModel, 0, len(stored.Overrides))
	for _, override := range stored.Overrides {
		m.ProjectOverrides = append(m.ProjectOverrides, overrideModel{
			ProjectID:        types.Int64Value(int64(override.ProjectId)),
			EventsDays:       common.Int64FromNullable(override.EventsDays),
			TransactionsDays: common.Int64FromNullable(override.TransactionsDays),
			LogsDays:         common.Int64FromNullable(override.LogsDays),
			UptimeDays:       common.Int64FromNullable(override.UptimeDays),
			CronsDays:        common.Int64FromNullable(override.CronsDays),
			MetricsDays:      common.Int64FromNullable(override.MetricsDays),
			ReplaysDays:      common.Int64FromNullable(override.ReplaysDays),
			DebugFilesDays:   common.Int64FromNullable(override.DebugFilesDays),
		})
	}
}
