// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// GetUptimeMonitor returns uptime monitor id of project projectID. Header
// values come back masked.
func (c *Client) GetUptimeMonitor(ctx context.Context, projectID int32, id uuid.UUID) (*rustrakapi.UptimeMonitorResponse, error) {
	resp, err := c.API.UptimeGetWithResponse(ctx, projectID, id)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "GET /api/projects/{project_id}/uptime/{monitor_id}")
}

// CreateUptimeMonitor creates an uptime monitor in project projectID. A new
// monitor is always active; disabling it needs a follow-up
// UpdateUptimeMonitor.
func (c *Client) CreateUptimeMonitor(ctx context.Context, projectID int32, body rustrakapi.CreateUptimeMonitor) (*rustrakapi.UptimeMonitorResponse, error) {
	resp, err := c.API.UptimeCreateWithResponse(ctx, projectID, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusCreated); err != nil {
		return nil, err
	}

	return decoded(resp.JSON201, "POST /api/projects/{project_id}/uptime")
}

// UpdateUptimeMonitor changes the fields set in body. A field left out,
// including each field of the configuration, keeps its current value.
func (c *Client) UpdateUptimeMonitor(ctx context.Context, projectID int32, id uuid.UUID, body rustrakapi.UpdateUptimeMonitor) (*rustrakapi.UptimeMonitorResponse, error) {
	resp, err := c.API.UptimeUpdateWithResponse(ctx, projectID, id, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "PUT /api/projects/{project_id}/uptime/{monitor_id}")
}

// DeleteUptimeMonitor deletes an uptime monitor with its checks. The issues
// its outages opened stay.
func (c *Client) DeleteUptimeMonitor(ctx context.Context, projectID int32, id uuid.UUID) error {
	resp, err := c.API.UptimeDeleteWithResponse(ctx, projectID, id)
	if err != nil {
		return err
	}

	return Check(resp.HTTPResponse, resp.Body, http.StatusNoContent)
}
