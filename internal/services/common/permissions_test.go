// SPDX-License-Identifier: MPL-2.0

package common_test

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/janatjak/terraform-provider-rustrak/internal/acctest"
	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

// TestAccPermissionCatalogMatchesRustrak compares the provider's copy of
// Rustrak's permission catalog with GET /api/access/catalog of the test
// instance. The built-in part of that catalog is fixed for a Rustrak
// version, so a difference shows up as soon as the tested version moves.
// Plugin permissions differ per instance and are not part of the copy.
func TestAccPermissionCatalogMatchesRustrak(t *testing.T) {
	resp, err := acctest.Client(t).API.AccessCatalogWithResponse(context.Background())
	if err == nil {
		err = client.Check(resp.HTTPResponse, resp.Body, http.StatusOK)
	}

	if err != nil {
		t.Fatalf("reading the permission catalog: %s", err)
	}

	if resp.JSON200 == nil {
		t.Fatal("the permission catalog came back without a JSON body")
	}

	rustrak := make(map[string][]string, len(resp.JSON200.Resources))
	for _, resource := range resp.JSON200.Resources {
		actions := make([]string, 0, len(resource.Actions))
		for _, action := range resource.Actions {
			actions = append(actions, string(action))
		}

		rustrak[resource.Key] = sorted(actions)
	}

	for key, want := range rustrak {
		switch got := sorted(common.AllowedActions(key)); {
		case !slices.Contains(common.PermissionResources, key):
			t.Errorf("Rustrak has the permission resource %q, the provider does not know it", key)
		case !slices.Equal(got, want):
			t.Errorf("%q: the provider allows %v, Rustrak %v", key, got, want)
		}
	}

	for _, key := range common.PermissionResources {
		if _, known := rustrak[key]; !known {
			t.Errorf("the provider allows the permission resource %q, Rustrak does not have it", key)
		}
	}
}

func sorted(values []string) []string {
	return slices.Sorted(slices.Values(values))
}
