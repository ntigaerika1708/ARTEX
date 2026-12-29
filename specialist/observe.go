package specialist

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

const (
	maxTranscriptEntries = 2000
	maxFindingFiles      = 500
	maxFindingBytes      = 256 << 10
	maxFindingText       = 16 << 10
)

// TranscriptEntry is one conversation turn pulled from the engine thread.
type TranscriptEntry struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// EngineFinding is one finding reported by the specialist engine. ARTEX stores
// it as pending; this type never marks a finding verified.
type EngineFinding struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	VulnClass string `json:"vulnclass,omitempty"`
	Severity  string `json:"severity,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Evidence  string `json:"evidence,omitempty"`
}

// RunSnapshot is the latest engine run for a thread.
type RunSnapshot struct {
	RunID  string `json:"run_id"`
	Status string `json:"status"`
}

// Transcript reads the thread state and returns the conversation turns.
func (c *Client) Transcript(ctx context.Context, threadID string) ([]TranscriptEntry, error) {
	raw, err := c.ThreadState(ctx, threadID)
	if err != nil {
		return nil, err
	}
	return ParseTranscript(raw), nil
}

// LatestRunStatus returns the latest run id and a normalized ARTEX status.
func (c *Client) LatestRunStatus(ctx context.Context, threadID string) (RunSnapshot, error) {
	raw, err := c.LatestRun(ctx, threadID)
	if err != nil {
		return RunSnapshot{}, err
	}
	return ParseRunSnapshot(raw), nil
}

// EngineFindings collects findings from the thread state and, when a local
// workspace is configured, from findings/*.md under that directory.
func (c *Client) EngineFindings(ctx context.Context, threadID, engagementName string) ([]EngineFinding, error) {
	var out []EngineFinding
	if strings.TrimSpace(threadID) != "" {
		raw, err := c.ThreadState(ctx, threadID)
		if err != nil {
			return nil, err
		}
		out = append(out, ParseStateFindings(raw)...)
	}
	if c != nil && c.workspace != "" {
		files, err := ReadWorkspaceFindings(c.workspace, engagementName)
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	return dedupeFindings(out), nil
}

// ParseTranscript extracts conversation turns from a LangGraph thread state.
func ParseTranscript(raw json.RawMessage) []TranscriptEntry {
	var state map[string]any
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil
	}
	msgs := lookupSlice(state, "messages")
	if values, ok := state["values"].(map[string]any); ok {
		if nested := lookupSlice(values, "messages"); len(nested) > 0 {
			msgs = nested
		}
	}
	out := make([]TranscriptEntry, 0, len(msgs))
	for _, item := range msgs {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		role := firstString(m, "role", "type")
		content := stringifyContent(m["content"])
		if content == "" {
			continue
		}
		if role == "" {
			role = "unknown"
		}
		out = append(out, TranscriptEntry{Role: clipRunes(role, 64), Content: clipRunes(content, maxFindingText)})
		if len(out) >= maxTranscriptEntries {
			break
		}
	}
	return out
}

// ParseRunSnapshot reads run_id and status from a latest-run payload.
func ParseRunSnapshot(raw json.RawMessage) RunSnapshot {
	if len(raw) == 0 || string(raw) == "null" {
		return RunSnapshot{}
	}
	var run struct {
		RunID  string `json:"run_id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &run); err != nil {
		return RunSnapshot{}
	}
	return RunSnapshot{RunID: strings.TrimSpace(run.RunID), Status: NormalizeRunStatus(run.Status)}
}

// ParseStateFindings reads findings embedded in a thread state, if any.
func ParseStateFindings(raw json.RawMessage) []EngineFinding {
	var state map[string]any
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil
	}
	var items []any
	items = append(items, lookupSlice(state, "findings")...)
	items = append(items, lookupSlice(state, "engagement_findings")...)
	if values, ok := state["values"].(map[string]any); ok {
		items = append(items, lookupSlice(values, "findings")...)
		items = append(items, lookupSlice(values, "engagement_findings")...)
	}
	out := make([]EngineFinding, 0, len(items))
	for _, item := range items {
		if f, ok := findingFromAny(item); ok {
			out = append(out, f)
		}
	}
	return out
}

// NormalizeRunStatus maps engine run states onto the specialist_runs whitelist.
func NormalizeRunStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "null":
		return ""
	case "pending", "queued":
		return "pending"
	case "starting":
		return "starting"
	case "running", "busy", "in_progress":
		return "running"
	case "success", "completed", "complete", "done":
		return "completed"
	case "error", "failed", "timeout", "failure":
		return "failed"
	case "interrupted", "cancelled", "canceled":
		return "cancelled"
	default:
		return "running"
	}
}

// ActiveRunStatus reports whether a specialist run should still be polled.
func ActiveRunStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending", "starting", "running":
		return true
	default:
		return false
	}
}

// ReadWorkspaceFindings reads findings/*.md under workspace, optionally nested
// in an engagement directory. Paths stay inside the configured workspace.
func ReadWorkspaceFindings(workspace, engagementName string) ([]EngineFinding, error) {
	root, err := filepath.Abs(strings.TrimSpace(workspace))
	if err != nil || root == "" {
		return nil, fmt.Errorf("invalid specialist workspace")
	}
	dirs := []string{filepath.Join(root, "findings")}
	if name := safeEngagementDir(engagementName); name != "" {
		dirs = append([]string{filepath.Join(root, name, "findings")}, dirs...)
	}
	var files []string
	seen := map[string]bool{}
	for _, dir := range dirs {
		if !insideRoot(root, dir) {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if !strings.HasSuffix(strings.ToLower(name), ".md") {
				continue
			}
			path := filepath.Join(dir, name)
			if !insideRoot(root, path) || seen[path] {
				continue
			}
			seen[path] = true
			files = append(files, path)
		}
	}
	sort.Strings(files)
	if len(files) > maxFindingFiles {
		files = files[:maxFindingFiles]
	}
	out := make([]EngineFinding, 0, len(files))
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil || info.Size() > maxFindingBytes {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		f := ParseFindingMarkdown(filepath.Base(path), string(raw))
		if f.Name == "" {
			continue
		}
		out = append(out, f)
	}
	return out, nil
}

// ParseFindingMarkdown turns one findings/*.md file into an engine finding.
func ParseFindingMarkdown(filename, body string) EngineFinding {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	f := EngineFinding{
		ID:        strings.TrimSuffix(filename, filepath.Ext(filename)),
		VulnClass: "specialist",
		Evidence:  clipRunes(strings.TrimSpace(body), maxFindingText),
	}
	lines := strings.Split(body, "\n")
	inFront := false
	var summary []string
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if i == 0 && trim == "---" {
			inFront = true
			continue
		}
		if inFront {
			if trim == "---" {
				inFront = false
				continue
			}
			key, val, ok := splitMeta(trim)
			if ok {
				applyFindingMeta(&f, key, val)
			}
			continue
		}
		if strings.HasPrefix(trim, "#") && f.Name == "" {
			f.Name = strings.TrimSpace(strings.TrimLeft(trim, "#"))
			continue
		}
		if key, val, ok := splitMeta(trim); ok {
			applyFindingMeta(&f, key, val)
			continue
		}
		if trim != "" && !strings.HasPrefix(trim, "#") {
			summary = append(summary, trim)
		}
	}
	if f.Name == "" {
		f.Name = strings.TrimSuffix(filename, filepath.Ext(filename))
	}
	if f.Summary == "" {
		f.Summary = clipRunes(strings.Join(summary, " "), 2000)
	}
	if f.Summary == "" {
		f.Summary = f.Name
	}
	f.Name = clipRunes(f.Name, 300)
	f.Severity = normalizeSeverity(f.Severity)
	return f
}

func findingFromAny(item any) (EngineFinding, bool) {
	switch v := item.(type) {
	case string:
		name := strings.TrimSpace(v)
		if name == "" {
			return EngineFinding{}, false
		}
		return EngineFinding{Name: clipRunes(name, 300), Summary: clipRunes(name, 2000), VulnClass: "specialist", Severity: "medium"}, true
	case map[string]any:
		f := EngineFinding{
			ID:        firstString(v, "id", "finding_id"),
			Name:      firstString(v, "name", "title"),
			VulnClass: firstString(v, "vulnclass", "class", "category"),
			Severity:  firstString(v, "severity"),
			Summary:   firstString(v, "summary", "description"),
			Evidence:  firstString(v, "evidence", "detail", "proof"),
		}
		if f.Name == "" {
			f.Name = f.Summary
		}
		if f.Name == "" {
			return EngineFinding{}, false
		}
		if f.VulnClass == "" {
			f.VulnClass = "specialist"
		}
		if f.Summary == "" {
			f.Summary = f.Name
		}
		f.Name = clipRunes(f.Name, 300)
		f.Summary = clipRunes(f.Summary, 2000)
		f.Evidence = clipRunes(f.Evidence, maxFindingText)
		f.Severity = normalizeSeverity(f.Severity)
		return f, true
	default:
		return EngineFinding{}, false
	}
}

func applyFindingMeta(f *EngineFinding, key, val string) {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "title", "name":
		if f.Name == "" {
			f.Name = val
		}
	case "severity":
		f.Severity = val
	case "vulnclass", "class", "category":
		f.VulnClass = val
	case "summary", "description":
		if f.Summary == "" {
			f.Summary = val
		}
	case "id", "finding_id":
		if f.ID == "" {
			f.ID = val
		}
	}
}

func splitMeta(line string) (string, string, bool) {
	key, val, ok := strings.Cut(line, ":")
	if !ok {
		return "", "", false
	}
	key = strings.TrimSpace(key)
	val = strings.TrimSpace(val)
	if key == "" || val == "" || strings.ContainsAny(key, " #") {
		return "", "", false
	}
	return key, val, true
}

func normalizeSeverity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical", "high", "medium", "low":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "medium"
	}
}

func lookupSlice(m map[string]any, key string) []any {
	if m == nil {
		return nil
	}
	raw, ok := m[key].([]any)
	if !ok {
		return nil
	}
	return raw
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := stringifyContent(m[k]); s != "" {
			return s
		}
	}
	return ""
}

func stringifyContent(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case []any:
		var parts []string
		for _, item := range t {
			if s := stringifyContent(item); s != "" {
				parts = append(parts, s)
			} else if m, ok := item.(map[string]any); ok {
				if s := firstString(m, "text", "content"); s != "" {
					parts = append(parts, s)
				}
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	case map[string]any:
		return firstString(t, "text", "content")
	default:
		return strings.TrimSpace(fmt.Sprint(t))
	}
}

func dedupeFindings(in []EngineFinding) []EngineFinding {
	seen := map[string]bool{}
	out := make([]EngineFinding, 0, len(in))
	for _, f := range in {
		key := strings.ToLower(strings.TrimSpace(f.ID) + "\x00" + strings.TrimSpace(f.Name) + "\x00" + strings.TrimSpace(f.Summary))
		if f.Name == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, f)
	}
	return out
}

func safeEngagementDir(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, "..") {
		return ""
	}
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			continue
		}
		return ""
	}
	return name
}

func insideRoot(root, path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

func clipRunes(s string, n int) string {
	if n <= 0 || s == "" {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
