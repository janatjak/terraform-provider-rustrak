// SPDX-License-Identifier: MPL-2.0

package common

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// ToObject converts a typed value into the free-form JSON object the
// generated client uses for fields the OpenAPI document leaves untyped
// (credentials, conditions, routing overrides).
func ToObject(value any) (map[string]any, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}

	var object map[string]any

	return object, json.Unmarshal(data, &object)
}

// FromObject decodes a free-form JSON object into target.
func FromObject(object map[string]any, target any) error {
	data, err := json.Marshal(object)
	if err != nil {
		return err
	}

	return json.Unmarshal(data, target)
}

// Collection is implemented by types.Set, types.List and types.Map.
type Collection interface {
	IsNull() bool
	IsUnknown() bool
	ElementsAs(ctx context.Context, target any, allowUnhandled bool) diag.Diagnostics
}

// ElementsAs decodes value into target, leaving target as it is when value
// is null or unknown.
func ElementsAs(ctx context.Context, value Collection, target any) diag.Diagnostics {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}

	return value.ElementsAs(ctx, target, false)
}
