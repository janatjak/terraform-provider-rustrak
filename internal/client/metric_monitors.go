// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// GetMetricMonitor returns metric monitor id of project projectID.
func (c *Client) GetMetricMonitor(ctx context.Context, projectID int32, id uuid.UUID) (*rustrakapi.MetricMonitor, error) {
	resp, err := c.API.MetricMonitorsGetWithResponse(ctx, projectID, id)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "GET /api/projects/{project_id}/metric-monitors/{monitor_id}")
}

// CreateMetricMonitor creates a metric monitor in project projectID.
func (c *Client) CreateMetricMonitor(ctx context.Context, projectID int32, body rustrakapi.MetricMonitorInput) (*rustrakapi.MetricMonitor, error) {
	resp, err := c.API.MetricMonitorsCreateWithResponse(ctx, projectID, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusCreated); err != nil {
		return nil, err
	}

	return decoded(resp.JSON201, "POST /api/projects/{project_id}/metric-monitors")
}

// UpdateMetricMonitor replaces a metric monitor whole: an optional field
// left out is cleared.
func (c *Client) UpdateMetricMonitor(ctx context.Context, projectID int32, id uuid.UUID, body rustrakapi.MetricMonitorInput) (*rustrakapi.MetricMonitor, error) {
	resp, err := c.API.MetricMonitorsUpdateWithResponse(ctx, projectID, id, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "PUT /api/projects/{project_id}/metric-monitors/{monitor_id}")
}

// DeleteMetricMonitor deletes a metric monitor, resolving the issue it has
// open.
func (c *Client) DeleteMetricMonitor(ctx context.Context, projectID int32, id uuid.UUID) error {
	resp, err := c.API.MetricMonitorsDeleteWithResponse(ctx, projectID, id)
	if err != nil {
		return err
	}

	return Check(resp.HTTPResponse, resp.Body, http.StatusNoContent)
}
