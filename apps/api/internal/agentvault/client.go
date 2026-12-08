package agentvault

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Event is a durable activity record to capture in AgentVault.
type Event struct {
	Type       string         `json:"type"`
	Title      string         `json:"title"`
	Text       string         `json:"text"`
	Project    string         `json:"project,omitempty"`
	Tags       []string       `json:"tags,omitempty"`
	Metadata   map[string]any `json:"metadata,omitempty"`
	ExternalID string         `json:"external_id,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
}

// Client writes Dev Plane lifecycle events to AgentVault's local HTTP API.
type Client struct {
	baseURL          string
	authToken        string
	httpClient       *http.Client
	allowedProjectID string
	vaultProject     string
	requireIntegrity bool
}

// NewClient creates an AgentVault client. Empty URLs or tokens disable logging.
func NewClient(baseURL, authToken string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	authToken = strings.TrimSpace(authToken)
	if baseURL == "" || authToken == "" {
		return nil
	}
	return &Client{
		baseURL:   baseURL,
		authToken: authToken,
		httpClient: &http.Client{
			Timeout: 3 * time.Second,
			// A configured capture endpoint is a trust boundary. Do not forward
			// credentials or event contents to a redirect destination.
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// LogEvent captures an event as an AgentVault inbox note.
func (c *Client) LogEvent(ctx context.Context, event Event) error {
	if c != nil && c.allowedProjectID != "" {
		return fmt.Errorf("scoped agentvault client requires typed receipts")
	}
	return c.logEvent(ctx, event)
}

func (c *Client) logEvent(ctx context.Context, event Event) error {
	if c == nil {
		return nil
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = time.Now().UTC()
	}
	if event.Type == "" {
		event.Type = "dev-plane.event"
	}
	if len(event.Tags) == 0 {
		event.Tags = []string{"dev-plane"}
	}
	payload := map[string]any{
		"type":        event.Type,
		"title":       event.Title,
		"text":        renderEventText(event),
		"project":     event.Project,
		"tags":        event.Tags,
		"external_id": event.ExternalID,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal agentvault event: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/capture", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create agentvault request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-AgentVault-Token", c.authToken)
	expectedDigest := ""
	if c.requireIntegrity {
		req.Header.Set("X-AgentVault-Receipt", "sha256-v1")
		expectedDigest = fmt.Sprintf("%x", sha256.Sum256(body))
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("post agentvault capture: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("agentvault capture returned status %d", resp.StatusCode)
	}
	if c.allowedProjectID != "" {
		return validateAcknowledgement(resp, event.ExternalID, expectedDigest)
	}
	return nil
}

func renderEventText(event Event) string {
	var b strings.Builder
	b.WriteString(event.Text)
	if b.Len() > 0 {
		b.WriteString("\n\n")
	}
	b.WriteString("## Event Metadata\n\n")
	_, _ = fmt.Fprintf(&b, "- Type: %s\n", event.Type)
	_, _ = fmt.Fprintf(&b, "- Created: %s\n", event.CreatedAt.UTC().Format(time.RFC3339))
	if event.ExternalID != "" {
		_, _ = fmt.Fprintf(&b, "- External ID: %s\n", event.ExternalID)
	}
	keys := make([]string, 0, len(event.Metadata))
	for key := range event.Metadata {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		_, _ = fmt.Fprintf(&b, "- %s: %v\n", key, event.Metadata[key])
	}
	return b.String()
}
