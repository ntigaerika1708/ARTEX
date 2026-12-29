package specialist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	maxResponseBytes = 8 << 20
	defaultAssistant = "decepticon"
)

// ErrNotConfigured is returned when ARTEX_DECEPTICON_URL is empty.
var ErrNotConfigured = errors.New("decepticon engine is not configured: set ARTEX_DECEPTICON_URL")

// ErrRedirect is returned when the engine answers with an HTTP redirect.
var ErrRedirect = errors.New("decepticon: refusing to follow redirect")

// ErrForeignHost is returned when a request would leave the configured host.
var ErrForeignHost = errors.New("decepticon: refusing request to a host other than the configured one")

// Client talks to one configured Decepticon API origin.
type Client struct {
	baseURL    string
	baseParsed *url.URL
	baseErr    error
	token      string
	workspace  string
	http       *http.Client
}

// New builds a client from cfg. An empty URL yields a disabled client whose
// every call returns ErrNotConfigured.
func New(cfg Config) *Client {
	trimmed := strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	c := &Client{
		baseURL:   trimmed,
		token:     strings.TrimSpace(cfg.Token),
		workspace: strings.TrimSpace(cfg.Workspace),
	}
	if trimmed != "" {
		c.baseParsed, c.baseErr = parseBaseURL(trimmed)
	}
	c.http = &http.Client{
		Transport: engineTransport(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return fmt.Errorf("%w to %s", ErrRedirect, req.URL.Redacted())
		},
	}
	return c
}

// FromEnv builds a client from the optional ARTEX_DECEPTICON_* variables.
func NewFromEnv() *Client {
	return New(FromEnv())
}

func engineTransport() *http.Transport {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		clone := t.Clone()
		clone.Proxy = nil
		return clone
	}
	return &http.Transport{Proxy: nil}
}

// ValidateURL reports whether raw is an allowed Decepticon API origin.
// An empty URL is valid and means the engine stays off.
func ValidateURL(raw string) error {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return nil
	}
	_, err := parseBaseURL(trimmed)
	return err
}

func parseBaseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid decepticon URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("decepticon URL scheme %q is not allowed (only http and https)", u.Scheme)
	}
	if u.Host == "" {
		return nil, errors.New("decepticon URL must include a host")
	}
	if u.User != nil {
		return nil, errors.New("decepticon URL must not contain embedded credentials; use ARTEX_DECEPTICON_TOKEN")
	}
	return u, nil
}

func sameConfiguredOrigin(base, got *url.URL) bool {
	if base == nil || got == nil {
		return false
	}
	return strings.EqualFold(base.Scheme, got.Scheme) && strings.EqualFold(base.Host, got.Host)
}

// Configured reports whether a base URL is set.
func (c *Client) Configured() bool { return c != nil && c.baseURL != "" }

// BaseURL is the configured endpoint, for diagnostics.
func (c *Client) BaseURL() string {
	if c == nil {
		return ""
	}
	return c.baseURL
}

// Workspace is the optional local directory for findings files.
func (c *Client) Workspace() string {
	if c == nil {
		return ""
	}
	return c.workspace
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body io.Reader, contentType string) (json.RawMessage, error) {
	if !c.Configured() {
		return nil, ErrNotConfigured
	}
	if c.baseErr != nil {
		return nil, c.baseErr
	}
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return nil, fmt.Errorf("invalid decepticon request URL: %w", err)
	}
	if !sameConfiguredOrigin(c.baseParsed, parsed) {
		return nil, fmt.Errorf("%w: %s", ErrForeignHost, parsed.Host)
	}
	req, err := http.NewRequestWithContext(ctx, method, parsed.String(), body)
	if err != nil {
		return nil, fmt.Errorf("build decepticon request: %w", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("x-api-key", c.token)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("decepticon request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode <= 399 {
		return nil, fmt.Errorf("%w (HTTP %d)", ErrRedirect, resp.StatusCode)
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read decepticon response: %w", err)
	}
	if len(payload) > maxResponseBytes {
		return nil, fmt.Errorf("decepticon response exceeds %d bytes", maxResponseBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("decepticon returned HTTP %d: %s", resp.StatusCode, trimMessage(payload))
	}
	return json.RawMessage(payload), nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, in any) (json.RawMessage, error) {
	var body io.Reader
	contentType := ""
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return nil, fmt.Errorf("encode decepticon request: %w", err)
		}
		body = bytes.NewReader(raw)
		contentType = "application/json"
	}
	return c.do(ctx, method, path, nil, body, contentType)
}

func trimMessage(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 400 {
		s = s[:400] + "..."
	}
	return s
}

// Health calls GET /ok on the configured origin.
func (c *Client) Health(ctx context.Context) (json.RawMessage, error) {
	return c.do(ctx, http.MethodGet, "/ok", nil, nil, "")
}

// StartResult is the handle returned after the engine accepts a start.
type StartResult struct {
	EngagementName string `json:"engagement_name"`
	ThreadID       string `json:"thread_id"`
	RunID          string `json:"run_id"`
	Status         string `json:"status"`
}

// StartEngagement maps task scope to a RoE, refuses an unsafe start, then
// creates a thread and a background run on the configured engine.
func (c *Client) StartEngagement(ctx context.Context, in TaskRoEInput) (StartResult, error) {
	if !c.Configured() {
		return StartResult{}, ErrNotConfigured
	}
	if c.baseErr != nil {
		return StartResult{}, c.baseErr
	}
	roe, err := MapRoE(in)
	if err != nil {
		return StartResult{}, err
	}
	workspacePath := "/workspace/" + roe.EngagementName
	threadRaw, err := c.doJSON(ctx, http.MethodPost, "/threads", map[string]any{
		"metadata": map[string]any{
			"engagement_name": roe.EngagementName,
			"workspace_path":  workspacePath,
			"assistantId":     defaultAssistant,
		},
	})
	if err != nil {
		return StartResult{}, err
	}
	var thread struct {
		ThreadID string `json:"thread_id"`
	}
	if err := json.Unmarshal(threadRaw, &thread); err != nil || strings.TrimSpace(thread.ThreadID) == "" {
		return StartResult{}, fmt.Errorf("decepticon thread create: missing thread_id")
	}
	scopePayload := map[string]any{
		"targets":     roe.NetworkTargets(),
		"scope_mode":  "full",
		"instruction": startInstruction(roe),
		"roe":         roe,
	}
	runRaw, err := c.doJSON(ctx, http.MethodPost, "/threads/"+url.PathEscape(thread.ThreadID)+"/runs", map[string]any{
		"assistant_id": defaultAssistant,
		"input": map[string]any{
			"messages": []map[string]string{{
				"role":    "user",
				"content": startInstruction(roe),
			}},
			"engagement_name": roe.EngagementName,
			"workspace_path":  workspacePath,
			"scan_scope":      scopePayload,
			"roe":             roe,
		},
		"config": map[string]any{
			"configurable": map[string]any{
				"engagement_name": roe.EngagementName,
				"workspace_path":  workspacePath,
			},
		},
	})
	if err != nil {
		return StartResult{}, err
	}
	var run struct {
		RunID  string `json:"run_id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(runRaw, &run); err != nil {
		return StartResult{}, fmt.Errorf("decepticon run create: %w", err)
	}
	status := run.Status
	if status == "" {
		status = "pending"
	}
	return StartResult{
		EngagementName: roe.EngagementName,
		ThreadID:       thread.ThreadID,
		RunID:          run.RunID,
		Status:         status,
	}, nil
}

func startInstruction(roe RoE) string {
	raw, err := json.MarshalIndent(roe, "", "  ")
	if err != nil {
		raw = []byte("{}")
	}
	return "Run an authorized security engagement. Scope and rules of engagement are attached as JSON:\n\n" + string(raw)
}

// ThreadState calls GET /threads/{id}/state.
func (c *Client) ThreadState(ctx context.Context, threadID string) (json.RawMessage, error) {
	if err := validThreadID(threadID); err != nil {
		return nil, err
	}
	return c.do(ctx, http.MethodGet, "/threads/"+url.PathEscape(threadID)+"/state", nil, nil, "")
}

// LatestRun calls GET /threads/{id}/runs?limit=1 and returns the first run.
func (c *Client) LatestRun(ctx context.Context, threadID string) (json.RawMessage, error) {
	if err := validThreadID(threadID); err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("limit", "1")
	raw, err := c.do(ctx, http.MethodGet, "/threads/"+url.PathEscape(threadID)+"/runs", q, nil, "")
	if err != nil {
		return nil, err
	}
	var runs []json.RawMessage
	if err := json.Unmarshal(raw, &runs); err != nil {
		return raw, nil
	}
	if len(runs) == 0 {
		return json.RawMessage("null"), nil
	}
	return runs[0], nil
}

// SendMessage queues a follow-up user turn on an existing thread.
func (c *Client) SendMessage(ctx context.Context, threadID, message string) (json.RawMessage, error) {
	if err := validThreadID(threadID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(message) == "" {
		return nil, errors.New("message is required")
	}
	return c.doJSON(ctx, http.MethodPost, "/threads/"+url.PathEscape(threadID)+"/runs", map[string]any{
		"assistant_id":       defaultAssistant,
		"multitask_strategy": "enqueue",
		"input": map[string]any{
			"messages": []map[string]string{{
				"role":    "user",
				"content": message,
			}},
		},
	})
}

// CancelEngagement cancels the latest pending or running run on a thread.
func (c *Client) CancelEngagement(ctx context.Context, threadID string) (string, error) {
	raw, err := c.LatestRun(ctx, threadID)
	if err != nil {
		return "", err
	}
	if string(raw) == "null" || len(raw) == 0 {
		return "", nil
	}
	var run struct {
		RunID  string `json:"run_id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &run); err != nil {
		return "", fmt.Errorf("decepticon latest run: %w", err)
	}
	status := strings.ToLower(strings.TrimSpace(run.Status))
	if run.RunID == "" || (status != "pending" && status != "running") {
		return "", nil
	}
	_, err = c.doJSON(ctx, http.MethodPost, "/threads/"+url.PathEscape(threadID)+"/runs/"+url.PathEscape(run.RunID)+"/cancel", map[string]any{})
	if err != nil {
		return "", err
	}
	return run.RunID, nil
}

func validThreadID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("thread id is required")
	}
	if len(id) > 128 {
		return errors.New("thread id is too long")
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return errors.New("thread id contains invalid characters")
		}
	}
	return nil
}
