// SPDX-License-Identifier: MPL-2.0

package common

import (
	"fmt"
	"math"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"
)

// StringFromNullable converts an API value that may be null into a
// framework value.
func StringFromNullable(value nullable.Nullable[string]) types.String {
	if !value.IsSpecified() || value.IsNull() {
		return types.StringNull()
	}

	return types.StringValue(value.MustGet())
}

// Int64FromNullable converts an API value that may be null into a framework
// value.
func Int64FromNullable(value nullable.Nullable[int64]) types.Int64 {
	if !value.IsSpecified() || value.IsNull() {
		return types.Int64Null()
	}

	return types.Int64Value(value.MustGet())
}

// NullableInt64 converts a framework value into an explicit API value: a
// null attribute becomes JSON null, which clears the field where Rustrak
// allows it.
func NullableInt64(value types.Int64) nullable.Nullable[int64] {
	if value.IsNull() || value.IsUnknown() {
		return nullable.NewNullNullable[int64]()
	}

	return nullable.NewNullableWithValue(value.ValueInt64())
}

// OptionalString converts a framework value into an API value that is left
// out of the request when the attribute is null or unknown.
func OptionalString(value types.String) nullable.Nullable[string] {
	if value.IsNull() || value.IsUnknown() {
		return nullable.Nullable[string]{}
	}

	return nullable.NewNullableWithValue(value.ValueString())
}

// StringPointer returns nil for a null or unknown value.
func StringPointer(value types.String) *string {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}

	s := value.ValueString()

	return &s
}

// Int64Pointer returns nil for a null or unknown value.
func Int64Pointer(value types.Int64) *int64 {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}

	n := value.ValueInt64()

	return &n
}

// ID32 converts a numeric object ID from state into the int32 Rustrak uses.
func ID32(value types.Int64) (int32, error) {
	id := value.ValueInt64()
	if id < 1 || id > math.MaxInt32 {
		return 0, fmt.Errorf("ID %d is out of range", id)
	}

	return int32(id), nil
}

// ParseID32 parses an import ID such as "42".
func ParseID32(raw string) (int32, error) {
	id, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || id < 1 {
		return 0, fmt.Errorf("expected a positive integer ID, got %q", raw)
	}

	return int32(id), nil
}
