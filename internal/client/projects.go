// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

// projectsPerPage is the largest page size GET /api/projects accepts.
const projectsPerPage = 100

// GetProject returns the project with id.
func (c *Client) GetProject(ctx context.Context, id int32) (*rustrakapi.ProjectResponse, error) {
	resp, err := c.API.ProjectsGetWithResponse(ctx, id)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "GET /api/projects/{id}")
}

// CreateProject creates a project. Rustrak accepts only the name, slug and
// platform here; everything else needs a follow-up UpdateProject.
func (c *Client) CreateProject(ctx context.Context, body rustrakapi.CreateProject) (*rustrakapi.ProjectResponse, error) {
	resp, err := c.API.ProjectsCreateWithResponse(ctx, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusCreated); err != nil {
		return nil, err
	}

	return decoded(resp.JSON201, "POST /api/projects")
}

// UpdateProject changes the fields set in body. A field left unset stays as
// it is; a field set to null is cleared where Rustrak allows it.
func (c *Client) UpdateProject(ctx context.Context, id int32, body rustrakapi.UpdateProject) (*rustrakapi.ProjectResponse, error) {
	resp, err := c.API.ProjectsUpdateWithResponse(ctx, id, body)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	return decoded(resp.JSON200, "PATCH /api/projects/{id}")
}

// DeleteProject deletes a project together with all its data.
func (c *Client) DeleteProject(ctx context.Context, id int32) error {
	resp, err := c.API.ProjectsDeleteWithResponse(ctx, id)
	if err != nil {
		return err
	}

	return Check(resp.HTTPResponse, resp.Body, http.StatusNoContent)
}

// FindProjectBySlug returns the project whose slug is exactly slug, or an
// *APIError with status 404 when there is none.
func (c *Client) FindProjectBySlug(ctx context.Context, slug string) (*rustrakapi.ProjectResponse, error) {
	perPage := int64(projectsPerPage)
	params := &rustrakapi.ProjectsListParams{Query: &slug, PerPage: &perPage}

	for page := int64(1); ; page++ {
		params.Page = &page

		result, err := c.listProjects(ctx, params)
		if err != nil {
			return nil, err
		}

		for i := range result.Items {
			if result.Items[i].Slug == slug {
				return &result.Items[i], nil
			}
		}

		if page >= result.TotalPages {
			return nil, &APIError{
				Method:     http.MethodGet,
				Path:       "/api/projects",
				StatusCode: http.StatusNotFound,
				Message:    fmt.Sprintf("no project with slug %q", slug),
			}
		}
	}
}

// projectPage is the body of GET /api/projects. The generated client declares
// its items as an anonymous struct, so the body is decoded into
// ProjectResponse here instead.
type projectPage struct {
	Items      []rustrakapi.ProjectResponse `json:"items"`
	TotalPages int64                        `json:"total_pages"`
}

func (c *Client) listProjects(ctx context.Context, params *rustrakapi.ProjectsListParams) (*projectPage, error) {
	resp, err := c.API.ProjectsListWithResponse(ctx, params)
	if err != nil {
		return nil, err
	}

	if err := Check(resp.HTTPResponse, resp.Body, http.StatusOK); err != nil {
		return nil, err
	}

	var result projectPage

	if err := json.Unmarshal(resp.Body, &result); err != nil {
		return nil, fmt.Errorf("decoding GET /api/projects: %w", err)
	}

	return &result, nil
}
