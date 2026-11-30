// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"net/http"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// GetAlertRule returns the alert rule ruleID of project projectID.
func (c *Client) GetAlertRule(ctx context.Context, projectID, ruleID int32) (*rustrakapi.AlertRuleResponse, error) {
	resp, err := c.API.AlertRulesGetWithResponse(ctx, projectID, ruleID)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "GET /api/projects/{project_id}/alert-rules/{rule_id}")
}

// CreateAlertRule creates an alert rule in project projectID. A new rule is
// always enabled; disabling it needs a follow-up UpdateAlertRule.
func (c *Client) CreateAlertRule(ctx context.Context, projectID int32, body rustrakapi.CreateAlertRule) (*rustrakapi.AlertRuleResponse, error) {
	resp, err := c.API.AlertRulesCreateWithResponse(ctx, projectID, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusCreated); err != nil {
		return nil, err
	}

	return decoded(resp.JSON201, "POST /api/projects/{project_id}/alert-rules")
}

// UpdateAlertRule changes the fields set in body; channels are replaced as a
// whole.
func (c *Client) UpdateAlertRule(ctx context.Context, projectID, ruleID int32, body rustrakapi.UpdateAlertRule) (*rustrakapi.AlertRuleResponse, error) {
	resp, err := c.API.AlertRulesUpdateWithResponse(ctx, projectID, ruleID, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "PATCH /api/projects/{project_id}/alert-rules/{rule_id}")
}

// DeleteAlertRule deletes an alert rule.
func (c *Client) DeleteAlertRule(ctx context.Context, projectID, ruleID int32) error {
	resp, err := c.API.AlertRulesDeleteWithResponse(ctx, projectID, ruleID)
	if err != nil {
		return err
	}

	return Check(resp.HTTPResponse, resp.Body, http.StatusNoContent)
}
