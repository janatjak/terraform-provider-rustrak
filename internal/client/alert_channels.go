// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"fmt"
	"net/http"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// GetAlertChannel returns the alert channel with id.
func (c *Client) GetAlertChannel(ctx context.Context, id int32) (*rustrakapi.AlertIntegration, error) {
	resp, err := c.API.AlertChannelsGetWithResponse(ctx, id)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "GET /api/integrations/{id}")
}

// ListAlertChannels returns every alert channel of the instance.
func (c *Client) ListAlertChannels(ctx context.Context) ([]rustrakapi.AlertIntegration, error) {
	resp, err := c.API.AlertChannelsListWithResponse(ctx)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decodedList(resp.JSON200, "GET /api/integrations")
}

// FindAlertChannelByName returns the alert channel called name (names are
// unique), or an *APIError with status 404 when there is none.
func (c *Client) FindAlertChannelByName(ctx context.Context, name string) (*rustrakapi.AlertIntegration, error) {
	return c.findAlertChannel(ctx, func(channel *rustrakapi.AlertIntegration) bool { return channel.Name == name },
		fmt.Sprintf("no alert channel named %q", name))
}

// FindAlertChannelByID returns the alert channel with id, or an *APIError
// with status 404 when there is none. Unlike GetAlertChannel it reads the
// list, which an alert-rules permission on any project allows, without the
// channel's settings.
func (c *Client) FindAlertChannelByID(ctx context.Context, id int32) (*rustrakapi.AlertIntegration, error) {
	return c.findAlertChannel(ctx, func(channel *rustrakapi.AlertIntegration) bool { return channel.Id == id },
		fmt.Sprintf("no alert channel with ID %d", id))
}

// findAlertChannel returns the first listed channel that matches, or a 404
// with message.
func (c *Client) findAlertChannel(
	ctx context.Context, matches func(*rustrakapi.AlertIntegration) bool, message string,
) (*rustrakapi.AlertIntegration, error) {
	channels, err := c.ListAlertChannels(ctx)
	if err != nil {
		return nil, err
	}

	for i := range channels {
		if matches(&channels[i]) {
			return &channels[i], nil
		}
	}

	return nil, notFound("/api/integrations", message)
}

// CreateAlertChannel creates an alert channel.
func (c *Client) CreateAlertChannel(ctx context.Context, body rustrakapi.CreateAlertIntegration) (*rustrakapi.AlertIntegration, error) {
	resp, err := c.API.AlertChannelsCreateWithResponse(ctx, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusCreated); err != nil {
		return nil, err
	}

	return decoded(resp.JSON201, "POST /api/integrations")
}

// UpdateAlertChannel changes the fields set in body. Credentials are
// replaced as a whole; since Rustrak 0.36.1 a secret left out keeps its
// stored value.
func (c *Client) UpdateAlertChannel(ctx context.Context, id int32, body rustrakapi.UpdateAlertIntegration) (*rustrakapi.AlertIntegration, error) {
	resp, err := c.API.AlertChannelsUpdateWithResponse(ctx, id, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "PATCH /api/integrations/{id}")
}

// DeleteAlertChannel deletes an alert channel.
func (c *Client) DeleteAlertChannel(ctx context.Context, id int32) error {
	resp, err := c.API.AlertChannelsDeleteWithResponse(ctx, id)
	if err != nil {
		return err
	}

	return Check(resp.HTTPResponse, resp.Body, http.StatusNoContent)
}
