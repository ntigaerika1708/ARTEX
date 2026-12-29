package specialist

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestParseTranscript_ReadsLangGraphMessages(t *testing.T) {
	raw := json.RawMessage(`{
		"values": {
			"messages": [
				{"type": "human", "content": "authorized engagement"},
				{"type": "ai", "content": [{"type": "text", "text": "scope accepted"}]}
			]
		}
	}`)
	got := ParseTranscript(raw)
	if len(got) != 2 || got[0].Role != "human" || got[1].Content != "scope accepted" {
		t.Fatalf("transcript = %+v", got)
	}
}

func TestParseRunSnapshot_NormalizesEngineStatus(t *testing.T) {
	got := ParseRunSnapshot(json.RawMessage(`{"run_id":"r-1","status":"success"}`))
	if got.RunID != "r-1" || got.Status != "completed" {
		t.Fatalf("snapshot = %+v", got)
	}
	if NormalizeRunStatus("interrupted") != "cancelled" {
		t.Fatal("interrupted should map to cancelled")
	}
	if !ActiveRunStatus("running") || ActiveRunStatus("completed") {
		t.Fatal("active status whitelist is wrong")
	}
}

func TestParseFindingMarkdown_ReadsTitleAndSeverity(t *testing.T) {
	f := ParseFindingMarkdown("missing-header.md", "# Missing security header\nseverity: high\nThe login page omitted X-Frame-Options.\n")
	if f.Name != "Missing security header" || f.Severity != "high" {
		t.Fatalf("finding = %+v", f)
	}
}

func TestReadWorkspaceFindings_StaysInsideWorkspace(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "artex-9-lab", "findings")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "header.md"), []byte("# Missing security header\nseverity: low\nObserved on the login response.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.md"), []byte("# outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ReadWorkspaceFindings(root, "artex-9-lab")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "Missing security header" {
		t.Fatalf("findings = %+v", got)
	}
	escaped, err := ReadWorkspaceFindings(root, "../")
	if err != nil {
		t.Fatal(err)
	}
	if len(escaped) != 0 {
		t.Fatalf("escaped engagement read findings: %+v", escaped)
	}
}

func TestParseStateFindings_ReadsEmbeddedObjects(t *testing.T) {
	raw := json.RawMessage(`{"values":{"findings":[{"title":"Missing security header","severity":"low","summary":"X-Frame-Options absent"}]}}`)
	got := ParseStateFindings(raw)
	if len(got) != 1 || got[0].Name != "Missing security header" || got[0].Severity != "low" {
		t.Fatalf("findings = %+v", got)
	}
}
