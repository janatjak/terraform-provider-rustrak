// SPDX-License-Identifier: MPL-2.0

package retention

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// stored is what a newer Rustrak might hold: a window this provider version
// does not know (profiles_days), plugin windows, and an override of a
// project the plan no longer lists.
const stored = `{
  "defaults": {"events_days": 30, "transactions_days": null, "logs_days": null, "uptime_days": null,
               "crons_days": null, "metrics_days": 14, "replays_days": 30, "debug_files_days": 365,
               "profiles_days": 60},
  "frequency": "daily", "hour": 3, "weekday": 0,
  "overrides": [
    {"project_id": 4, "events_days": null, "transactions_days": null, "logs_days": null, "uptime_days": null,
     "crons_days": null, "metrics_days": null, "replays_days": null, "debug_files_days": null, "profiles_days": 10},
    {"project_id": 9, "events_days": 1, "transactions_days": null, "logs_days": null, "uptime_days": null,
     "crons_days": null, "metrics_days": null, "replays_days": 1, "debug_files_days": 1, "profiles_days": 1}
  ],
  "plugins": {"uptime": 30}
}`

func storedObject(t *testing.T) map[string]any {
	t.Helper()

	var object map[string]any
	if err := json.Unmarshal([]byte(stored), &object); err != nil {
		t.Fatal(err)
	}

	return object
}

func TestMergedKeepsWhatItDoesNotManage(t *testing.T) {
	t.Parallel()

	plan := resourceModel{
		EventsDays:       types.Int64Value(90),
		TransactionsDays: types.Int64Null(),
		LogsDays:         types.Int64Null(),
		UptimeDays:       types.Int64Value(14),
		CronsDays:        types.Int64Null(),
		MetricsDays:      types.Int64Value(30),
		ReplaysDays:      types.Int64Value(14),
		DebugFilesDays:   types.Int64Value(180),
		ProjectOverrides: []overrideModel{
			{
				ProjectID:        types.Int64Value(4),
				EventsDays:       types.Int64Null(),
				TransactionsDays: types.Int64Value(7),
				LogsDays:         types.Int64Null(),
				UptimeDays:       types.Int64Null(),
				CronsDays:        types.Int64Value(30),
				MetricsDays:      types.Int64Value(7),
				ReplaysDays:      types.Int64Value(3),
				DebugFilesDays:   types.Int64Value(90),
			},
			{
				ProjectID:        types.Int64Value(5),
				EventsDays:       types.Int64Value(2),
				TransactionsDays: types.Int64Null(),
				LogsDays:         types.Int64Null(),
				UptimeDays:       types.Int64Null(),
				CronsDays:        types.Int64Null(),
				MetricsDays:      types.Int64Null(),
				ReplaysDays:      types.Int64Null(),
				DebugFilesDays:   types.Int64Null(),
			},
		},
		Frequency: types.StringValue("weekly"),
		Hour:      types.Int64Value(4),
		Weekday:   types.Int64Value(6),
	}

	body, err := merged(storedObject(t), settings(plan))
	if err != nil {
		t.Fatal(err)
	}

	got, _ := json.Marshal(body)
	want := `{"defaults":{"crons_days":null,"debug_files_days":180,"events_days":90,"logs_days":null,"metrics_days":30,"profiles_days":60,"replays_days":14,"transactions_days":null,"uptime_days":14},` +
		`"frequency":"weekly","hour":4,"overrides":[` +
		`{"crons_days":30,"debug_files_days":90,"events_days":null,"logs_days":null,"metrics_days":7,"profiles_days":10,"project_id":4,"replays_days":3,"transactions_days":7,"uptime_days":null},` +
		`{"crons_days":null,"debug_files_days":null,"events_days":2,"logs_days":null,"metrics_days":null,"project_id":5,"replays_days":null,"transactions_days":null,"uptime_days":null}],` +
		`"plugins":{"uptime":30},"weekday":6}`

	if string(got) != want {
		t.Errorf("merged() =\n%s\nwant\n%s", got, want)
	}
}

func TestMergedDefaultsResetOnlyWhatItManages(t *testing.T) {
	t.Parallel()

	body, err := merged(storedObject(t), defaults())
	if err != nil {
		t.Fatal(err)
	}

	got, _ := json.Marshal(body)
	want := `{"defaults":{"crons_days":null,"debug_files_days":null,"events_days":null,"logs_days":null,"metrics_days":null,"profiles_days":60,"replays_days":null,"transactions_days":null,"uptime_days":null},` +
		`"frequency":"daily","hour":3,"overrides":[],"plugins":{"uptime":30},"weekday":0}`

	if string(got) != want {
		t.Errorf("merged(defaults()) =\n%s\nwant\n%s", got, want)
	}
}
