// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"net/http"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// GetRetention returns the instance's retention settings.
func (c *Client) GetRetention(ctx context.Context) (*rustrakapi.RetentionSettings, error) {
	resp, err := c.API.StorageGetRetentionWithResponse(ctx)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	retention, err := decoded(resp.JSON200, "GET /api/storage/retention")
	if err != nil {
		return nil, err
	}

	return &retention.Settings, nil
}

// UpdateRetention replaces the instance's retention settings as a whole,
// plugin windows included.
func (c *Client) UpdateRetention(ctx context.Context, settings rustrakapi.RetentionSettings) (*rustrakapi.RetentionSettings, error) {
	resp, err := c.API.StorageUpdateRetentionWithResponse(ctx, settings)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	retention, err := decoded(resp.JSON200, "PUT /api/storage/retention")
	if err != nil {
		return nil, err
	}

	return &retention.Settings, nil
}
