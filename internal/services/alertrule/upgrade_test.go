// SPDX-License-Identifier: MPL-2.0

package alertrule_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
)

// stateV0 is a rule as provider 0.2.0 stored it, with alert_type left to
// fill in.
const stateV0 = `{
  "id": 7, "project_id": 1, "name": "New errors", "alert_type": %s, "enabled": true,
  "min_level": "error", "environments": ["production"], "min_events": null, "issue_type": null,
  "cooldown_minutes": 30,
  "channels": [{"channel_id": 4, "email": {"recipients": ["ops@example.com"]}, "slack": null, "webhook": null}]
}`

// A state written before alert_types existed upgrades through the real
// provider server, so the result is checked against the current schema.
func TestUpgradeStateFromV0(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		alertType string
		want      tftypes.Value
	}{
		"one trigger": {
			alertType: `"new_issue"`,
			want: tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, []tftypes.Value{
				tftypes.NewValue(tftypes.String, "new_issue"),
			}),
		},
		"no trigger": {
			alertType: `null`,
			want:      tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, nil),
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			state := upgrade(t, []byte(fmt.Sprintf(stateV0, tc.alertType)))

			if got := state["alert_types"]; !got.Equal(tc.want) {
				t.Errorf("alert_types = %s, want %s", got, tc.want)
			}

			if _, kept := state["alert_type"]; kept {
				t.Error("the upgraded state still has alert_type")
			}

			if want := tftypes.NewValue(tftypes.String, "New errors"); !state["name"].Equal(want) {
				t.Errorf("name = %s, want %s", state["name"], want)
			}
		})
	}
}

// upgrade sends a schema version 0 state of rustrak_alert_rule through the
// provider server and returns the attributes of the upgraded state.
func upgrade(t *testing.T, raw []byte) map[string]tftypes.Value {
	t.Helper()

	ctx := context.Background()

	server, err := acctest.ProtoV6ProviderFactories["rustrak"]()
	if err != nil {
		t.Fatal(err)
	}

	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}

	resp, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
		TypeName: "rustrak_alert_rule",
		Version:  0,
		RawState: &tfprotov6.RawState{JSON: raw},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, diagnostic := range resp.Diagnostics {
		t.Fatalf("upgrading the state: %s: %s", diagnostic.Summary, diagnostic.Detail)
	}

	value, err := resp.UpgradedState.Unmarshal(schemas.ResourceSchemas["rustrak_alert_rule"].ValueType())
	if err != nil {
		t.Fatal(err)
	}

	var attributes map[string]tftypes.Value
	if err := value.As(&attributes); err != nil {
		t.Fatal(err)
	}

	return attributes
}
