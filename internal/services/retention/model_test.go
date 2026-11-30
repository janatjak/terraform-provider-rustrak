// SPDX-License-Identifier: MPL-2.0

package retention

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func TestSettingsKeepPluginWindowsAndSendNullForForever(t *testing.T) {
	t.Parallel()

	plan := resourceModel{
		EventsDays:       types.Int64Value(90),
		TransactionsDays: types.Int64Null(),
		LogsDays:         types.Int64Null(),
		ProjectOverrides: []overrideModel{{
			ProjectID:        types.Int64Value(4),
			EventsDays:       types.Int64Null(),
			TransactionsDays: types.Int64Value(7),
			LogsDays:         types.Int64Null(),
		}},
		Frequency: types.StringValue("weekly"),
		Hour:      types.Int64Value(4),
		Weekday:   types.Int64Value(6),
	}
	current := &rustrakapi.RetentionSettings{Plugins: map[string]int32{"uptime": 30}}

	got, _ := json.Marshal(settings(plan, current))
	want := `{"defaults":{"events_days":90,"logs_days":null,"transactions_days":null},"frequency":"weekly","hour":4,` +
		`"overrides":[{"events_days":null,"logs_days":null,"project_id":4,"transactions_days":7}],` +
		`"plugins":{"uptime":30},"weekday":6}`

	if string(got) != want {
		t.Errorf("settings() =\n%s\nwant\n%s", got, want)
	}
}

func TestDefaultsKeepEverythingForever(t *testing.T) {
	t.Parallel()

	got, _ := json.Marshal(defaults(&rustrakapi.RetentionSettings{Plugins: map[string]int32{}}))
	want := `{"defaults":{"events_days":null,"logs_days":null,"transactions_days":null},"frequency":"daily",` +
		`"hour":3,"overrides":[],"plugins":{},"weekday":0}`

	if string(got) != want {
		t.Errorf("defaults() =\n%s\nwant\n%s", got, want)
	}
}
