// SPDX-License-Identifier: MPL-2.0

package cronmonitor

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func planWith(schedule func(*resourceModel)) resourceModel {
	plan := resourceModel{
		Name:                  types.StringValue("Backup"),
		Slug:                  types.StringUnknown(),
		Crontab:               types.StringNull(),
		Timezone:              types.StringValue("UTC"),
		CheckinMarginMinutes:  types.Int64Value(1),
		MaxRuntimeMinutes:     types.Int64Value(30),
		FailureIssueThreshold: types.Int64Value(1),
		RecoveryThreshold:     types.Int64Value(1),
		Muted:                 types.BoolValue(false),
	}

	schedule(&plan)

	return plan
}

func TestUpdateRequestSendsEveryConfigField(t *testing.T) {
	t.Parallel()

	plan := planWith(func(p *resourceModel) {
		p.Crontab = types.StringValue("0 3 * * *")
	})

	body, err := updateRequest(plan)
	if err != nil {
		t.Fatal(err)
	}

	got, _ := json.Marshal(body)
	want := `{"config":{"checkin_margin":1,"failure_issue_threshold":1,"max_runtime":30,"recovery_threshold":1,` +
		`"schedule":{"type":"crontab","value":"0 3 * * *"},"timezone":"UTC"},"is_muted":false,"name":"Backup"}`

	if string(got) != want {
		t.Errorf("updateRequest() =\n%s\nwant\n%s", got, want)
	}
}

func TestCreateRequestLeavesOutUnknownSlug(t *testing.T) {
	t.Parallel()

	plan := planWith(func(p *resourceModel) {
		p.Interval = &intervalModel{Value: types.Int64Value(6), Unit: types.StringValue("hour")}
	})

	body, err := createRequest(plan)
	if err != nil {
		t.Fatal(err)
	}

	got, _ := json.Marshal(body)
	want := `{"config":{"checkin_margin":1,"failure_issue_threshold":1,"max_runtime":30,"recovery_threshold":1,` +
		`"schedule":{"type":"interval","unit":"hour","value":6},"timezone":"UTC"},"name":"Backup"}`

	if string(got) != want {
		t.Errorf("createRequest() =\n%s\nwant\n%s", got, want)
	}
}

func TestReadScheduleRoundTrip(t *testing.T) {
	t.Parallel()

	for _, plan := range []resourceModel{
		planWith(func(p *resourceModel) { p.Crontab = types.StringValue("@daily") }),
		planWith(func(p *resourceModel) {
			p.Interval = &intervalModel{Value: types.Int64Value(15), Unit: types.StringValue("minute")}
		}),
	} {
		schedule, err := scheduleFromPlan(plan)
		if err != nil {
			t.Fatal(err)
		}

		var model resourceModel
		if err := model.readSchedule(schedule); err != nil {
			t.Fatal(err)
		}

		if !model.Crontab.Equal(plan.Crontab) {
			t.Errorf("crontab = %s, want %s", model.Crontab, plan.Crontab)
		}

		if (model.Interval == nil) != (plan.Interval == nil) {
			t.Errorf("interval = %+v, want %+v", model.Interval, plan.Interval)
		}
	}
}

func TestReadScheduleRejectsUnknownType(t *testing.T) {
	t.Parallel()

	var value rustrakapi.Schedule
	if err := value.UnmarshalJSON([]byte(`{"type":"solar","value":1}`)); err != nil {
		t.Fatal(err)
	}

	var model resourceModel
	if err := model.readSchedule(value); err == nil {
		t.Error("an unknown schedule type must be an error")
	}
}
