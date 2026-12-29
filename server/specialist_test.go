package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func TestDecepticonTokenStoredEncrypted(t *testing.T) {
	g := newGateServer(t)
	const token = "decepticon-api-plain-0013"
	t.Cleanup(func() {
		_, _ = g.m.pg.Exec(`DELETE FROM settings WHERE key='decepticon_token'`)
	})
	code, body := g.do(t, http.MethodPut, "/api/settings", `{"decepticon_token":"`+token+`"}`)
	if code != 200 {
		t.Fatalf("PUT token: %d %v", code, body)
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), token) {
		t.Fatal("PUT /api/settings returned the decepticon token in clear")
	}
	var stored string
	if err := g.m.pg.QueryRow(`SELECT value FROM settings WHERE key='decepticon_token'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == token || !strings.HasPrefix(stored, "enc:v1:") {
		t.Fatalf("decepticon_token stored as %q, want enc:v1 ciphertext", stored)
	}
	got, ok, err := g.m.pg.GetSetting("decepticon_token")
	if err != nil || !ok || got != token {
		t.Fatalf("GetSetting(decepticon_token) = %q %v %v", got, ok, err)
	}
	code, body = g.do(t, http.MethodGet, "/api/settings", "")
	if code != 200 {
		t.Fatalf("GET settings: %d %v", code, body)
	}
	raw, _ = json.Marshal(body)
	if strings.Contains(string(raw), token) {
		t.Fatal("GET /api/settings returned the decepticon token in clear")
	}
	if body["decepticon_token_set"] != true {
		t.Fatalf("decepticon_token_set = %#v", body["decepticon_token_set"])
	}
}

func TestSpecialistRoutesRequireAuth(t *testing.T) {
	g := newGateServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/specialist/status", nil)
	rec := httptest.NewRecorder()
	g.s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}
}

func TestSpecialistStartRefusesMissingScopeAndAuthorization(t *testing.T) {
	engine := newFakeDecepticon(t)
	t.Setenv("ARTEX_DECEPTICON_URL", engine.URL)
	g := newGateServer(t)
	task := g.newTask(t, db.TaskCreateOptions{})

	code, body := g.do(t, http.MethodPost, "/api/tasks/"+task.ID+"/specialist/start", `{}`)
	if code != 400 || !strings.Contains(fmtErr(body), "authorization") {
		t.Fatalf("missing authorization: %d %v", code, body)
	}
	code, body = g.do(t, http.MethodPost, "/api/tasks/"+task.ID+"/specialist/start", `{"authorization_reference":"AUTH-1"}`)
	if code != 400 || !strings.Contains(fmtErr(body), "network scope") {
		t.Fatalf("missing scope: %d %v", code, body)
	}
	if engine.starts.Load() != 0 {
		t.Fatal("refused start reached the engine")
	}
}

func TestSpecialistTurboDoesNotStartOrApprove(t *testing.T) {
	engine := newFakeDecepticon(t)
	t.Setenv("ARTEX_DECEPTICON_URL", engine.URL)
	g := newGateServer(t)
	turboOn := true
	task := g.newTask(t, db.TaskCreateOptions{Turbo: turboOn})
	if !task.turbo.Load() {
		t.Fatal("fixture task is not turbo")
	}
	id, _ := strconv.ParseInt(task.ID, 10, 64)
	run, err := g.m.pg.LatestSpecialistRun(id)
	if err != nil {
		t.Fatal(err)
	}
	if run != nil {
		t.Fatalf("turbo task creation started a specialist run: %+v", run)
	}
	code, body := g.do(t, http.MethodPost, "/api/tasks/"+task.ID+"/specialist/start", `{"authorization_reference":"AUTH-TURBO"}`)
	if code != 400 {
		t.Fatalf("turbo start without scope: %d %v", code, body)
	}
	if engine.starts.Load() != 0 {
		t.Fatal("turbo approved or started the specialist engine")
	}
}

func TestSpecialistStartSyncCancelAndPendingImport(t *testing.T) {
	workspace := t.TempDir()
	engine := newFakeDecepticon(t)
	t.Setenv("ARTEX_DECEPTICON_URL", engine.URL)
	t.Setenv("ARTEX_DECEPTICON_WORKSPACE", workspace)
	g := newGateServer(t)
	task := g.newTask(t, db.TaskCreateOptions{})
	id, _ := strconv.ParseInt(task.ID, 10, 64)
	if _, err := g.m.pg.Assets().AddOperatorScope(id, "ip", "192.0.2.10", "fixture approval"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workspace, "findings"), 0o755); err != nil {
		t.Fatal(err)
	}
	findingPath := filepath.Join(workspace, "findings", "header.md")
	if err := os.WriteFile(findingPath, []byte("# Missing security header\nseverity: low\nThe login page omitted X-Frame-Options.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, body := g.do(t, http.MethodGet, "/api/specialist/status", "")
	if code != 200 || body["configured"] != true || body["reachable"] != true {
		t.Fatalf("status: %d %v", code, body)
	}

	code, body = g.do(t, http.MethodPost, "/api/tasks/"+task.ID+"/specialist/start", `{"authorization_reference":"AUTH-9"}`)
	if code != 200 {
		t.Fatalf("start: %d %v", code, body)
	}
	run, _ := body["run"].(map[string]any)
	if run == nil || run["thread_id"] != "t-1" {
		t.Fatalf("start run = %#v", body["run"])
	}

	code, body = g.do(t, http.MethodPost, "/api/tasks/"+task.ID+"/specialist/sync", `{}`)
	if code != 200 {
		t.Fatalf("sync: %d %v", code, body)
	}
	var source, status, verification string
	if err := g.m.pg.QueryRow(`SELECT source, status, verification_status FROM findings WHERE task_id=$1 AND source='decepticon'`, id).
		Scan(&source, &status, &verification); err != nil {
		t.Fatalf("imported finding: %v", err)
	}
	if source != "decepticon" || status != "pending" || verification != "unverified" {
		t.Fatalf("imported finding source=%s status=%s verification=%s", source, status, verification)
	}

	code, body = g.do(t, http.MethodPost, "/api/tasks/"+task.ID+"/specialist/sync", `{}`)
	if code != 200 {
		t.Fatalf("second sync: %d %v", code, body)
	}
	var n int
	if err := g.m.pg.QueryRow(`SELECT COUNT(*) FROM findings WHERE task_id=$1 AND source='decepticon'`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("idempotent import count = %d", n)
	}

	code, body = g.do(t, http.MethodGet, "/api/tasks/"+task.ID+"/specialist", "")
	if code != 200 {
		t.Fatalf("get: %d %v", code, body)
	}
	transcript, _ := body["transcript"].([]any)
	if len(transcript) == 0 {
		t.Fatalf("sync stored no transcript: %v", body)
	}

	code, body = g.do(t, http.MethodPost, "/api/tasks/"+task.ID+"/specialist/message", `{"message":"continue within the approved scope"}`)
	if code != 200 {
		t.Fatalf("message: %d %v", code, body)
	}

	code, body = g.do(t, http.MethodPost, "/api/tasks/"+task.ID+"/specialist/cancel", `{}`)
	if code != 200 {
		t.Fatalf("cancel: %d %v", code, body)
	}
	run, _ = body["run"].(map[string]any)
	if run["status"] != "cancelled" {
		t.Fatalf("cancel status = %#v", run)
	}
}

type fakeDecepticon struct {
	*httptest.Server
	starts atomic.Int32
}

func newFakeDecepticon(t *testing.T) *fakeDecepticon {
	t.Helper()
	f := &fakeDecepticon{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/ok":
			_, _ = io.WriteString(w, `{"ok":true}`)
		case r.Method == http.MethodPost && r.URL.Path == "/threads":
			f.starts.Add(1)
			_, _ = io.WriteString(w, `{"thread_id":"t-1"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/threads/t-1/runs":
			_, _ = io.WriteString(w, `{"run_id":"r-1","status":"running"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/threads/t-1/runs":
			_, _ = io.WriteString(w, `[{"run_id":"r-1","status":"running"}]`)
		case r.Method == http.MethodGet && r.URL.Path == "/threads/t-1/state":
			_, _ = io.WriteString(w, `{"values":{"messages":[{"type":"human","content":"authorized engagement"},{"type":"ai","content":"scope accepted"}]}}`)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/cancel"):
			_, _ = io.WriteString(w, `{"ok":true}`)
		default:
			t.Errorf("unexpected engine %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func fmtErr(body map[string]any) string {
	if body == nil {
		return ""
	}
	raw, _ := json.Marshal(body["error"])
	return string(raw)
}
