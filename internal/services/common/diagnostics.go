// SPDX-License-Identifier: MPL-2.0

package common

import "github.com/hashicorp/terraform-plugin-framework/diag"

// Append adds more to diags and reports whether diags is still free of
// errors. Reading a plan, state or configuration and checking the result
// then fits in one statement, like an error check:
//
//	if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) {
//		return
//	}
func Append(diags *diag.Diagnostics, more diag.Diagnostics) bool {
	diags.Append(more...)

	return !diags.HasError()
}
