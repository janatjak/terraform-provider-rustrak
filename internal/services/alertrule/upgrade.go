// SPDX-License-Identifier: MPL-2.0

package alertrule

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// UpgradeState moves state written by provider 0.2.0 and earlier (schema
// version 0) to the current schema.
func (r *ruleResource) UpgradeState(context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: {StateUpgrader: upgradeFromV0},
	}
}

// upgradeFromV0 turns the single alert_type of schema version 0 into
// alert_types, as Rustrak 0.40 did with its rules. Every other attribute
// is the same in both versions, so the raw state is rewritten instead of
// declaring the whole old schema again.
func upgradeFromV0(_ context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
	upgraded, err := alertTypesFromV0(req.RawState.JSON)
	if err != nil {
		resp.Diagnostics.AddError("Unable to upgrade the "+errorSummary+" state", err.Error())
		return
	}

	resp.DynamicValue = &tfprotov6.DynamicValue{JSON: upgraded}
}

// alertTypesFromV0 replaces alert_type in a version 0 state with
// alert_types holding it.
func alertTypesFromV0(raw []byte) ([]byte, error) {
	var state map[string]json.RawMessage
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, fmt.Errorf("reading the version 0 state: %w", err)
	}

	alertTypes, err := triggersOf(state["alert_type"])
	if err != nil {
		return nil, err
	}

	delete(state, "alert_type")
	state["alert_types"] = alertTypes

	return json.Marshal(state)
}

// triggersOf encodes the alert_types holding a version 0 alert_type. A state
// without one, such as an import that never finished, gets null: the next
// refresh reads the triggers from Rustrak.
func triggersOf(alertType json.RawMessage) (json.RawMessage, error) {
	if len(alertType) == 0 {
		return json.RawMessage("null"), nil
	}

	var value *string
	if err := json.Unmarshal(alertType, &value); err != nil {
		return nil, fmt.Errorf("reading alert_type: %w", err)
	}

	if value == nil {
		return json.RawMessage("null"), nil
	}

	encoded, err := json.Marshal([]string{*value})

	return encoded, err
}
