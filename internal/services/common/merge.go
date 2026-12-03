// SPDX-License-Identifier: MPL-2.0

package common

import "maps"

// MergeObject returns a copy of stored in which the managed keys hold
// planned's values: a managed key planned leaves out is removed, and every
// other key keeps its stored value. Where Rustrak replaces an object whole,
// this keeps the fields a newer Rustrak added and this provider version
// does not know; a request built only from the plan would drop them.
func MergeObject(stored, planned map[string]any, managed ...string) map[string]any {
	merged := maps.Clone(stored)
	if merged == nil {
		merged = map[string]any{}
	}

	for _, key := range managed {
		delete(merged, key)

		if value, ok := planned[key]; ok {
			merged[key] = value
		}
	}

	return merged
}
