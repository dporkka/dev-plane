package projectbrain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	agentVaultTokenBudget     = 2048
	agentVaultMaxItems        = 12
	agentVaultMaxResponse     = 256 << 10
	agentVaultMaxContent      = 8192
	agentVaultMaxTotalContent = 16384
)

// AgentVaultBinding is supplied by trusted run orchestration, not by model
// output or repository text. Use a capability bound to this project/session.
// The caller must construct a new binding for a different durable session.
type AgentVaultBinding struct {
	Repository string
	Project    string
	AgentID    string
	SessionID  string
}

// AgentVaultSource calls the existing capability-bound AgentVault MCP server.
// It never falls back to the unscoped capture/read HTTP API.
type AgentVaultSource struct {
	endpoint string
	token    string
	binding  AgentVaultBinding
	client   *http.Client
}

var _ Source = (*AgentVaultSource)(nil)

func NewAgentVaultSource(endpoint, token string, binding AgentVaultBinding) (*AgentVaultSource, error) {
	for _, value := range []string{binding.Repository, binding.Project, binding.AgentID, binding.SessionID} {
		if !validVaultIdentity(value) {
			return nil, errors.New("agentvault requires an explicit repository, project, agent and session binding")
		}
	}
	if !strings.HasPrefix(token, "avc_") || len(token) <= 4 || len(token) > 512 || strings.ContainsAny(token, " \r\n\t") {
		return nil, errors.New("agentvault requires a scoped capability credential")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("agentvault requires a numeric loopback MCP endpoint")
	}
	ip := net.ParseIP(u.Hostname())
	port, err := strconv.Atoi(u.Port())
	if ip == nil || !ip.IsLoopback() || err != nil || port < 1 || port > 65535 {
		return nil, errors.New("agentvault requires a numeric loopback MCP endpoint")
	}
	u.Path = "/"
	return &AgentVaultSource{endpoint: u.String(), token: token, binding: binding, client: &http.Client{
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true, DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext},
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (s *AgentVaultSource) Name() string { return "agentvault" }

func validVaultIdentity(value string) bool {
	return value != "" && len(value) <= 256 && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\x00\r\n\t")
}

type vaultMCPResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Error   json.RawMessage `json:"error"`
	Result  struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"result"`
}

type vaultContextItem struct {
	Kind            string `json:"kind"`
	ID              string `json:"id"`
	Content         string `json:"content"`
	EstimatedTokens int    `json:"estimatedTokens"`
	Provenance      *struct {
		ID         string `json:"id"`
		SourceType string `json:"sourceType"`
		ObservedAt string `json:"observedAt"`
	} `json:"provenance"`
}

type vaultContextBundle struct {
	Version         string          `json:"version"`
	Task            string          `json:"task"`
	Project         string          `json:"project"`
	WorkspaceID     string          `json:"workspaceId"`
	AgentID         string          `json:"agentId"`
	SessionID       string          `json:"sessionId"`
	TokenBudget     int             `json:"tokenBudget"`
	EstimatedTokens *int            `json:"estimatedTokens"`
	Items           json.RawMessage `json:"items"`
}

func (s *AgentVaultSource) Facts(ctx context.Context, q Query) ([]Fact, error) {
	if s == nil || s.client == nil || q.Repository != s.binding.Repository {
		return nil, errors.New("agentvault repository is outside the configured binding")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	task := strings.TrimSpace(q.Objective)
	if task == "" || len(task) > 8192 {
		return nil, errors.New("agentvault task is empty or exceeds the input bound")
	}
	// Only the task objective and trusted binding are sent, never arbitrary
	// object IDs, paths, role selectors, or model-supplied scope overrides.
	payload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
			"name": "agentvault.compile_context", "arguments": map[string]any{
				"task": task, "project": s.binding.Project, "workspace_id": s.binding.Project,
				"agent_id": s.binding.AgentID, "session_id": s.binding.SessionID,
				"token_budget": agentVaultTokenBudget, "max_items": agentVaultMaxItems,
			},
		},
	})
	if err != nil {
		return nil, errors.New("agentvault request encoding failed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, errors.New("agentvault request creation failed")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-AgentVault-Token", s.token)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, errors.New("agentvault scoped MCP unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("agentvault scoped MCP rejected request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, agentVaultMaxResponse+1))
	if err != nil || len(data) > agentVaultMaxResponse {
		return nil, errors.New("agentvault response exceeds bound or is unreadable")
	}
	var envelope vaultMCPResponse
	if json.Unmarshal(data, &envelope) != nil || envelope.JSONRPC != "2.0" || envelope.ID != 1 ||
		(len(envelope.Error) != 0 && string(envelope.Error) != "null") || envelope.Result.IsError ||
		len(envelope.Result.Content) != 1 || envelope.Result.Content[0].Type != "text" {
		return nil, errors.New("agentvault invalid MCP result")
	}
	var bundle vaultContextBundle
	if json.Unmarshal([]byte(envelope.Result.Content[0].Text), &bundle) != nil || bundle.Version != "1" ||
		bundle.Task != task || bundle.Project != s.binding.Project || bundle.WorkspaceID != s.binding.Project ||
		bundle.AgentID != s.binding.AgentID || bundle.SessionID != s.binding.SessionID ||
		bundle.TokenBudget != agentVaultTokenBudget || bundle.EstimatedTokens == nil ||
		*bundle.EstimatedTokens < 0 || *bundle.EstimatedTokens > agentVaultTokenBudget || len(bundle.Items) == 0 {
		return nil, errors.New("agentvault invalid context identity or budget")
	}
	var items []vaultContextItem
	if json.Unmarshal(bundle.Items, &items) != nil || len(items) > agentVaultMaxItems {
		return nil, errors.New("agentvault invalid context items")
	}
	facts := make([]Fact, 0, len(items))
	seen := make(map[string]bool, len(items))
	totalTokens, totalBytes := 0, 0
	for _, item := range items {
		key := url.PathEscape(item.Kind) + "/" + url.PathEscape(item.ID)
		if !validVaultIdentity(item.Kind) || !validVaultIdentity(item.ID) || seen[key] ||
			strings.TrimSpace(item.Content) == "" || len(item.Content) > agentVaultMaxContent ||
			item.EstimatedTokens <= 0 || item.EstimatedTokens > agentVaultTokenBudget {
			return nil, errors.New("agentvault invalid or duplicate evidence item")
		}
		seen[key] = true
		totalTokens += item.EstimatedTokens
		totalBytes += len(item.Content)
		if totalTokens > agentVaultTokenBudget || totalBytes > agentVaultMaxTotalContent {
			return nil, errors.New("agentvault context exceeds local budget")
		}
		digest := sha256.Sum256([]byte(item.Content))
		reference := fmt.Sprintf("agentvault:%s/%s?sha256=%x", url.PathEscape(s.binding.Project), key, digest)
		provenance := Provenance{Source: s.Name(), Reference: reference, Confidence: 0}
		if p := item.Provenance; p != nil {
			if !validVaultIdentity(p.ID) || !validVaultIdentity(p.SourceType) {
				return nil, errors.New("agentvault invalid provenance identity")
			}
			provenance.Reference += "&provenance=" + url.QueryEscape(p.ID) + "&source_type=" + url.QueryEscape(p.SourceType)
			if p.ObservedAt != "" {
				observed, err := time.Parse(time.RFC3339Nano, p.ObservedAt)
				if err != nil {
					return nil, errors.New("agentvault invalid provenance time")
				}
				provenance.ObservedAt = observed
			}
		}
		// A note is a repository-associated observation, not an assertion about
		// the checked-out revision. Confidence is deliberately not inherited.
		facts = append(facts, Fact{Subject: "agentvault:" + key, Relation: "reports_unverified_context",
			Object: item.Content, Repository: s.binding.Repository, Scope: ScopeRepository, Provenance: []Provenance{provenance}})
	}
	if totalTokens != *bundle.EstimatedTokens {
		return nil, errors.New("agentvault context token total mismatch")
	}
	return facts, nil
}
