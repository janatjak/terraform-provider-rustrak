// SPDX-License-Identifier: MPL-2.0

package teammember

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
)

// caseOnlyChange refuses an address that differs from the stored one only
// in letter case, before RequiresReplace turns the change into a
// replacement. Only non-ASCII letters can differ so (the configuration and
// the state are lower case in ASCII), and Rustrak with PostgreSQL compares
// them without regard to case: the replacement would delete the account and
// then fail to create the new one, the address being taken.
func caseOnlyChange() planmodifier.String {
	return caseOnlyChangeModifier{}
}

type caseOnlyChangeModifier struct{}

func (m caseOnlyChangeModifier) Description(_ context.Context) string {
	return "refuses an address that differs from the stored one only in letter case"
}

func (m caseOnlyChangeModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m caseOnlyChangeModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}

	stored := req.StateValue.ValueString()
	planned := req.PlanValue.ValueString()

	if stored == planned || !strings.EqualFold(stored, planned) {
		return
	}

	resp.Diagnostics.AddAttributeError(req.Path, "Address differs only in letter case", fmt.Sprintf(
		"Rustrak stores this account as %q: write the address that way. A new spelling would replace the "+
			"account, deleting it with the API tokens the person created, and Rustrak with PostgreSQL treats "+
			"both spellings as one address. To manage another account, remove this resource and add a new one.",
		stored))
}
