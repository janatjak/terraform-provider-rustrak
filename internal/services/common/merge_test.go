// SPDX-License-Identifier: MPL-2.0

package common

import (
	"reflect"
	"testing"
)

func TestMergeObject(t *testing.T) {
	t.Parallel()

	stored := map[string]any{"min_level": "error", "min_events": float64(5), "issue_type": "regression"}
	planned := map[string]any{"min_level": "warning", "unmanaged": true}

	merged := MergeObject(stored, planned, "min_level", "min_events")

	want := map[string]any{"min_level": "warning", "issue_type": "regression"}
	if !reflect.DeepEqual(merged, want) {
		t.Errorf("MergeObject() = %v, want %v", merged, want)
	}

	if stored["min_level"] != "error" {
		t.Error("MergeObject changed the stored object")
	}
}

func TestMergeObjectKeepsPlannedNull(t *testing.T) {
	t.Parallel()

	merged := MergeObject(map[string]any{"events_days": float64(30)}, map[string]any{"events_days": nil}, "events_days")

	if value, ok := merged["events_days"]; !ok || value != nil {
		t.Errorf("a planned null must be sent as null, got %v", merged)
	}
}

func TestMergeObjectWithoutStored(t *testing.T) {
	t.Parallel()

	merged := MergeObject(nil, map[string]any{"hour": float64(3)}, "hour")

	if !reflect.DeepEqual(merged, map[string]any{"hour": float64(3)}) {
		t.Errorf("MergeObject(nil, …) = %v", merged)
	}
}
