// SPDX-License-Identifier: MPL-2.0

// Package cronmonitor implements the rustrak_cron_monitor resource.
package cronmonitor

import (
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

// resourceModel is the state of a rustrak_cron_monitor resource. Exactly one of
// crontab and interval is set.
type resourceModel struct {
	ID                    types.String   `tfsdk:"id"`
	ProjectID             types.Int64    `tfsdk:"project_id"`
	Slug                  types.String   `tfsdk:"slug"`
	Name                  types.String   `tfsdk:"name"`
	Crontab               types.String   `tfsdk:"crontab"`
	Interval              *intervalModel `tfsdk:"interval"`
	Timezone              types.String   `tfsdk:"timezone"`
	CheckinMarginMinutes  types.Int64    `tfsdk:"checkin_margin_minutes"`
	MaxRuntimeMinutes     types.Int64    `tfsdk:"max_runtime_minutes"`
	FailureIssueThreshold types.Int64    `tfsdk:"failure_issue_threshold"`
	RecoveryThreshold     types.Int64    `tfsdk:"recovery_threshold"`
	Muted                 types.Bool     `tfsdk:"muted"`
}

type intervalModel struct {
	Value types.Int64  `tfsdk:"value"`
	Unit  types.String `tfsdk:"unit"`
}

// identityModel identifies a monitor for import blocks and resource identity.
type identityModel struct {
	ProjectID types.Int64  `tfsdk:"project_id"`
	Slug      types.String `tfsdk:"slug"`
}

// schedule is the JSON shape of both schedule kinds; value is a crontab
// string or an interval count.
type schedule struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
	Unit  string          `json:"unit,omitempty"`
}

// createRequest holds everything Rustrak accepts when creating a monitor.
func createRequest(plan resourceModel) (rustrakapi.CreateMonitor, error) {
	config, err := configFromPlan(plan)

	return rustrakapi.CreateMonitor{
		Name:   plan.Name.ValueString(),
		Slug:   common.OptionalString(plan.Slug),
		Config: config,
	}, err
}

// updateRequest holds the full desired state of a monitor. Every
// configuration field is sent: Rustrak keeps the current value of one left
// out, so removing an attribute would otherwise not restore its default.
func updateRequest(plan resourceModel) (rustrakapi.UpdateMonitor, error) {
	config, err := configFromPlan(plan)

	return rustrakapi.UpdateMonitor{
		Name:    nullable.NewNullableWithValue(plan.Name.ValueString()),
		Config:  nullable.NewNullableWithValue(config),
		IsMuted: nullable.NewNullableWithValue(plan.Muted.ValueBool()),
	}, err
}

func configFromPlan(plan resourceModel) (rustrakapi.MonitorConfigInput, error) {
	scheduleValue, err := scheduleFromPlan(plan)
	if err != nil {
		return rustrakapi.MonitorConfigInput{}, err
	}

	return rustrakapi.MonitorConfigInput{
		Schedule:              nullable.NewNullableWithValue(scheduleValue),
		Timezone:              nullable.NewNullableWithValue(plan.Timezone.ValueString()),
		CheckinMargin:         nullable.NewNullableWithValue(plan.CheckinMarginMinutes.ValueInt64()),
		MaxRuntime:            nullable.NewNullableWithValue(plan.MaxRuntimeMinutes.ValueInt64()),
		FailureIssueThreshold: nullable.NewNullableWithValue(plan.FailureIssueThreshold.ValueInt64()),
		RecoveryThreshold:     nullable.NewNullableWithValue(plan.RecoveryThreshold.ValueInt64()),
	}, nil
}

func scheduleFromPlan(plan resourceModel) (rustrakapi.Schedule, error) {
	var value rustrakapi.Schedule

	if plan.Interval != nil {
		err := value.FromSchedule1(rustrakapi.Schedule1{
			Type:  rustrakapi.Schedule1TypeInterval,
			Value: int32(plan.Interval.Value.ValueInt64()),
			Unit:  rustrakapi.IntervalUnit(plan.Interval.Unit.ValueString()),
		})

		return value, err
	}

	err := value.FromSchedule0(rustrakapi.Schedule0{
		Type:  rustrakapi.Schedule0TypeCrontab,
		Value: plan.Crontab.ValueString(),
	})

	return value, err
}

// readFrom copies a monitor returned by the API into m.
func (m *resourceModel) readFrom(monitor *rustrakapi.MonitorResponse) error {
	m.ID = types.StringValue(monitor.Id.String())
	m.Slug = types.StringValue(monitor.Slug)
	m.Name = types.StringValue(monitor.Name)
	m.Muted = types.BoolValue(monitor.IsMuted)

	config := monitor.Config
	m.Timezone = types.StringValue(config.Timezone)
	m.CheckinMarginMinutes = types.Int64Value(int64(config.CheckinMargin))
	m.MaxRuntimeMinutes = types.Int64Value(int64(config.MaxRuntime))
	m.FailureIssueThreshold = types.Int64Value(int64(config.FailureIssueThreshold))
	m.RecoveryThreshold = types.Int64Value(int64(config.RecoveryThreshold))

	return m.readSchedule(config.Schedule)
}

func (m *resourceModel) readSchedule(value rustrakapi.Schedule) error {
	data, err := value.MarshalJSON()
	if err != nil {
		return err
	}

	var stored schedule
	if err := json.Unmarshal(data, &stored); err != nil {
		return err
	}

	switch stored.Type {
	case string(rustrakapi.Schedule0TypeCrontab):
		var crontab string
		if err := json.Unmarshal(stored.Value, &crontab); err != nil {
			return err
		}

		m.Crontab = types.StringValue(crontab)
		m.Interval = nil

	case string(rustrakapi.Schedule1TypeInterval):
		var count int64
		if err := json.Unmarshal(stored.Value, &count); err != nil {
			return err
		}

		m.Crontab = types.StringNull()
		m.Interval = &intervalModel{Value: types.Int64Value(count), Unit: types.StringValue(stored.Unit)}

	default:
		return fmt.Errorf("unsupported schedule type %q", stored.Type)
	}

	return nil
}
