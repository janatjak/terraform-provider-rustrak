// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"net/http"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// GetMonitor returns the cron monitor slug of project projectID.
func (c *Client) GetMonitor(ctx context.Context, projectID int32, slug string) (*rustrakapi.MonitorResponse, error) {
	resp, err := c.API.MonitorsGetWithResponse(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "GET /api/projects/{project_id}/monitors/{slug}")
}

// CreateMonitor creates a cron monitor in project projectID. A new monitor
// is never muted; muting it needs a follow-up UpdateMonitor.
func (c *Client) CreateMonitor(ctx context.Context, projectID int32, body rustrakapi.CreateMonitor) (*rustrakapi.MonitorResponse, error) {
	resp, err := c.API.MonitorsCreateWithResponse(ctx, projectID, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusCreated); err != nil {
		return nil, err
	}

	return decoded(resp.JSON201, "POST /api/projects/{project_id}/monitors")
}

// UpdateMonitor changes the fields set in body. A configuration field left
// out keeps its current value.
func (c *Client) UpdateMonitor(ctx context.Context, projectID int32, slug string, body rustrakapi.UpdateMonitor) (*rustrakapi.MonitorResponse, error) {
	resp, err := c.API.MonitorsUpdateWithResponse(ctx, projectID, slug, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "PUT /api/projects/{project_id}/monitors/{slug}")
}

// DeleteMonitor deletes a cron monitor with its check-ins.
func (c *Client) DeleteMonitor(ctx context.Context, projectID int32, slug string) error {
	resp, err := c.API.MonitorsDeleteWithResponse(ctx, projectID, slug)
	if err != nil {
		return err
	}

	return Check(resp.HTTPResponse, resp.Body, http.StatusNoContent)
}
