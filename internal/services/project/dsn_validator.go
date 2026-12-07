// SPDX-License-Identifier: MPL-2.0

package project

import (
	"context"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// sentryDSNValidator accepts what Rustrak accepts as a DSN to forward to
// (parse_dsn in ingest/forward.rs): an http or https URL with a key as its
// user, a host, and a numeric project ID as the last segment of its path.
// The query and fragment do not matter, nor do trailing slashes.
type sentryDSNValidator struct{}

func (sentryDSNValidator) Description(context.Context) string {
	return "must be a Sentry DSN, like https://<key>@sentry.io/<project_id>"
}

func (v sentryDSNValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v sentryDSNValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if !isSentryDSN(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Sentry DSN",
			"The value "+v.Description(ctx)+".")
	}
}

func isSentryDSN(dsn string) bool {
	parsed, err := url.Parse(dsn)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}

	if parsed.User == nil || parsed.User.Username() == "" || parsed.Hostname() == "" {
		return false
	}

	path := strings.TrimRight(parsed.Path, "/")

	slash := strings.LastIndex(path, "/")
	if slash < 0 {
		return false
	}

	project := path[slash+1:]

	return project != "" && strings.Trim(project, "0123456789") == ""
}
