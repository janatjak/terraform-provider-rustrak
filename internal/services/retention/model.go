// SPDX-License-Identifier: MPL-2.0

// Package retention implements the rustrak_retention resource.
package retention

import (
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
}

// settings builds the settings to store from the plan. Plugin windows are
// not managed here, so the current ones are kept.
func settings(plan resourceModel, current *rustrakapi.RetentionSettings) rustrakapi.RetentionSettings {
	overrides := make([]rustrakapi.ProjectRetention, 0, len(plan.ProjectOverrides))
	for _, override := range plan.ProjectOverrides {
		overrides = append(overrides, rustrakapi.ProjectRetention{
			ProjectId:        int32(override.ProjectID.ValueInt64()),
			EventsDays:       common.NullableInt64(override.EventsDays),
			TransactionsDays: common.NullableInt64(override.TransactionsDays),
			LogsDays:         common.NullableInt64(override.LogsDays),
			UptimeDays:       common.NullableInt64(override.UptimeDays),
			CronsDays:        common.NullableInt64(override.CronsDays),
		})
	}

	return rustrakapi.RetentionSettings{
		Defaults: rustrakapi.RetentionWindows{
			EventsDays:       common.NullableInt64(plan.EventsDays),
			TransactionsDays: common.NullableInt64(plan.TransactionsDays),
			LogsDays:         common.NullableInt64(plan.LogsDays),
			UptimeDays:       common.NullableInt64(plan.UptimeDays),
			CronsDays:        common.NullableInt64(plan.CronsDays),
		},
		Overrides: overrides,
		Frequency: rustrakapi.CleanupFrequency(plan.Frequency.ValueString()),
		Hour:      int32(plan.Hour.ValueInt64()),
		Weekday:   int32(plan.Weekday.ValueInt64()),
		Plugins:   current.Plugins,
	}
}

// defaults are Rustrak's own settings, with the current plugin windows.
func defaults(current *rustrakapi.RetentionSettings) rustrakapi.RetentionSettings {
	forever := types.Int64Null()

	return settings(resourceModel{
		EventsDays:       forever,
		TransactionsDays: forever,
		LogsDays:         forever,
		UptimeDays:       forever,
		CronsDays:        forever,
		Frequency:        types.StringValue(string(defaultFrequency)),
		Hour:             types.Int64Value(defaultHour),
		Weekday:          types.Int64Value(defaultWeekday),
	}, current)
}

// readFrom copies stored settings into m.
func (m *resourceModel) readFrom(stored *rustrakapi.RetentionSettings) {
	m.ID = types.StringValue(resourceID)
	m.EventsDays = common.Int64FromNullable(stored.Defaults.EventsDays)
	m.TransactionsDays = common.Int64FromNullable(stored.Defaults.TransactionsDays)
	m.LogsDays = common.Int64FromNullable(stored.Defaults.LogsDays)
	m.UptimeDays = common.Int64FromNullable(stored.Defaults.UptimeDays)
	m.CronsDays = common.Int64FromNullable(stored.Defaults.CronsDays)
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
		})
	}
}
