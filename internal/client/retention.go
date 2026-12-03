// SPDX-License-Identifier: MPL-2.0

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

// GetRetentionObject returns the instance's retention settings as a JSON
// object, with every field, those this provider version has no type for
// included.
func (c *Client) GetRetentionObject(ctx context.Context) (map[string]any, error) {
	resp, err := c.API.StorageGetRetentionWithResponse(ctx)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	var retention struct {
		Settings map[string]any `json:"settings"`
	}

	if err := json.Unmarshal(resp.Body, &retention); err != nil {
		return nil, err
	}

	if retention.Settings == nil {
		return nil, errors.New("GET /api/storage/retention: the response has no settings")
	}

	return retention.Settings, nil
}

// ReplaceRetention replaces the instance's retention settings with a JSON
// object, so that fields this provider version has no type for are sent
// back as they were read.
func (c *Client) ReplaceRetention(ctx context.Context, settings map[string]any) (*rustrakapi.RetentionSettings, error) {
	body, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}

	resp, err := c.API.StorageUpdateRetentionWithBodyWithResponse(ctx, "application/json", bytes.NewReader(body))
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
