// SPDX-License-Identifier: MPL-2.0

package common

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// Reader is implemented by tfsdk.Plan, tfsdk.State and tfsdk.Config.
type Reader interface {
	Get(ctx context.Context, target any) diag.Diagnostics
}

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

// PlanAndConfig reads the plan and, for the write-only attributes that a plan
// never holds, the configuration.
func PlanAndConfig[T any](ctx context.Context, plan, config Reader, diags *diag.Diagnostics) (T, T, bool) {
	var planned, configured T

	if !Append(diags, plan.Get(ctx, &planned)) {
		return planned, configured, false
	}

	if !Append(diags, config.Get(ctx, &configured)) {
		return planned, configured, false
	}

	return planned, configured, true
}
