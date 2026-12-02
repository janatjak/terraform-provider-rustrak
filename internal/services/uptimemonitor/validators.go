// SPDX-License-Identifier: MPL-2.0

package uptimemonitor

import (
	"context"
	"fmt"
	"net/url"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// checkURLValidator accepts the URLs Rustrak checks: http or https with a
// host, without credentials, at most maxURLLength characters.
type checkURLValidator struct{}

func (v checkURLValidator) Description(_ context.Context) string {
	return fmt.Sprintf("must be an http:// or https:// URL without credentials, at most %d characters", maxURLLength)
}

func (v checkURLValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v checkURLValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()

	if utf8.RuneCountInString(value) > maxURLLength {
		resp.Diagnostics.AddAttributeError(req.Path, "URL too long",
			fmt.Sprintf("Rustrak accepts URLs of at most %d characters.", maxURLLength))

		return
	}

	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid URL", "The URL must be an http:// or https:// URL.")
		return
	}

	// Rustrak shows the URL on every response, the outage issue and its
	// alerts; only header values are masked.
	if parsed.User != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Credentials in the URL",
			"The URL must not contain credentials. Send them in a header (`headers_wo`), which Rustrak never shows.")
	}
}
