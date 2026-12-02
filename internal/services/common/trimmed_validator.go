// SPDX-License-Identifier: MPL-2.0

package common

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// TrimmedValidator refuses a string that starts or ends with whitespace.
// Rustrak trims such values before storing them, which would make the
// stored value differ from the configured one after every apply.
func TrimmedValidator() validator.String {
	return trimmedValidator{}
}

type trimmedValidator struct{}

func (v trimmedValidator) Description(_ context.Context) string {
	return "must not start or end with whitespace"
}

func (v trimmedValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v trimmedValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()
	if strings.TrimSpace(value) == value {
		return
	}

	resp.Diagnostics.AddAttributeError(req.Path, "Surrounding whitespace",
		"The value "+v.Description(ctx)+": Rustrak would store it trimmed.")
}
