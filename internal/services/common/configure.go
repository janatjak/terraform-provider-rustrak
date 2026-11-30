// SPDX-License-Identifier: MPL-2.0

// Package common holds helpers shared by resources and data sources.
package common

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
)

// ClientFromProviderData extracts the client passed by the provider's
// Configure. It returns nil without diagnostics when the provider is not
// configured yet (providerData is nil), which happens during validation and
// while the provider configuration still has unknown values.
func ClientFromProviderData(providerData any, diags *diag.Diagnostics) *client.Client {
	if providerData == nil {
		return nil
	}

	c, ok := providerData.(*client.Client)
	if !ok {
		diags.AddError("Unexpected provider data",
			fmt.Sprintf("Expected *client.Client, got %T. This is a bug in the provider.", providerData))

		return nil
	}

	return c
}

// RequireClient reports an error when an operation needs the API but the
// provider was never configured.
func RequireClient(c *client.Client, diags *diag.Diagnostics) bool {
	if c != nil {
		return true
	}

	diags.AddError("Provider not configured",
		"The Rustrak provider has no usable configuration in this run, usually because `endpoint` or `token` "+
			"depends on a value that is not known yet. Apply the resources it depends on first.")

	return false
}
