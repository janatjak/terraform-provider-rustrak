// SPDX-License-Identifier: MPL-2.0

package alertrule

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// uniqueChannels refuses a channel listed twice in a rule's channels.
// Rustrak keeps the first entry of a channel and drops the others, so the
// rule would come back different from the plan.
type uniqueChannels struct{}

func (uniqueChannels) Description(context.Context) string {
	return "lists each channel at most once"
}

func (v uniqueChannels) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (uniqueChannels) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	seen := map[int64]bool{}

	for _, element := range req.ConfigValue.Elements() {
		id, known := channelID(element)
		if !known {
			continue
		}

		if seen[id] {
			resp.Diagnostics.AddAttributeError(req.Path, "Duplicate channel",
				fmt.Sprintf("Channel %d is listed more than once. Rustrak keeps only one entry per channel; "+
					"merge the entries into one.", id))

			return
		}

		seen[id] = true
	}
}

// channelID returns the channel_id of one entry of channels, and whether it
// is known yet.
func channelID(element any) (int64, bool) {
	entry, ok := element.(types.Object)
	if !ok {
		return 0, false
	}

	id, ok := entry.Attributes()["channel_id"].(types.Int64)
	if !ok || id.IsNull() || id.IsUnknown() {
		return 0, false
	}

	return id.ValueInt64(), true
}
