package agentvault

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var canonicalID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// TaskCreatedReceipt is the v1 minimal engineering handoff projection.
// It deliberately excludes task titles, descriptions, specifications,
// arbitrary metadata, credentials and other model-visible text.
type TaskCreatedReceipt struct {
	TaskID       string
	ProjectID    string
	RepositoryID string
	Source       string
	CreatedAt    time.Time
}

// NewScopedClient configures a single-project export boundary. It does not
// authorize reads, route tenants or share a vault between projects.
func NewScopedClient(baseURL, authToken, allowedProjectID, vaultProject string) *Client {
	if !canonicalID.MatchString(allowedProjectID) || strings.TrimSpace(vaultProject) == "" {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return nil
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !net.ParseIP(u.Hostname()).IsLoopback()) {
		return nil
	}
	c := NewClient(baseURL, authToken)
	if c == nil {
		return nil
	}
	c.allowedProjectID = allowedProjectID
	c.vaultProject = vaultProject
	return c
}

// NewIntegrityScopedClient requires the sha256-v1 capture receipt protocol.
// The caller must qualify the receiver before enabling it; there is no downgrade.
func NewIntegrityScopedClient(baseURL, authToken, allowedProjectID, vaultProject string) *Client {
	c := NewScopedClient(baseURL, authToken, allowedProjectID, vaultProject)
	if c != nil {
		c.requireIntegrity = true
	}
	return c
}

func (c *Client) validateTaskCreated(r TaskCreatedReceipt) error {
	if c == nil || c.allowedProjectID == "" || r.ProjectID != c.allowedProjectID {
		return fmt.Errorf("agentvault task receipt project not admitted")
	}
	if !canonicalID.MatchString(r.TaskID) || !canonicalID.MatchString(r.RepositoryID) || r.CreatedAt.IsZero() {
		return fmt.Errorf("agentvault task receipt invalid identity or timestamp")
	}
	switch r.Source {
	case "web", "voice", "dev-plan":
	default:
		return fmt.Errorf("agentvault task receipt source not admitted")
	}
	return nil
}

// LogTaskCreated exports only a deterministic, project-bound receipt.
func (c *Client) LogTaskCreated(ctx context.Context, r TaskCreatedReceipt) error {
	if err := c.validateTaskCreated(r); err != nil {
		return err
	}
	return c.logEvent(ctx, Event{
		Type:       "dev-plane.task.created",
		Title:      "Dev Plane task created",
		Text:       "A task was created. Retrieve authoritative details from Dev Plane under its access policy.",
		Project:    c.vaultProject,
		Tags:       []string{"dev-plane", "task", r.Source},
		ExternalID: "dev-plane:task:" + r.TaskID + ":created",
		CreatedAt:  r.CreatedAt.UTC(),
		Metadata:   map[string]any{"schema_version": 1, "task_id": r.TaskID, "project_id": r.ProjectID, "repository_id": r.RepositoryID, "source": r.Source},
	})
}
