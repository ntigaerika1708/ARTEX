package specialist

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestClient_Configured(t *testing.T) {
	if New(Config{}).Configured() {
		t.Fatal("empty URL must be unconfigured")
	}
	if !New(Config{URL: "http://decepticon:2024/"}).Configured() {
		t.Fatal("base URL must enable the client")
	}
	if got := New(Config{URL: "http://decepticon:2024/"}).BaseURL(); got != "http://decepticon:2024" {
		t.Fatalf("trailing slash kept: %q", got)
	}
}

func TestClient_CallWithoutURLReturnsErrNotConfigured(t *testing.T) {
	c := New(Config{})
	if _, err := c.Health(context.Background()); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("want ErrNotConfigured, got %v", err)
	}
}

func TestClient_RejectsInvalidURLAndEmbeddedCredentials(t *testing.T) {
	for _, raw := range []string{
		"file:///etc/passwd",
		"ftp://decepticon:2024",
		"gopher://127.0.0.1:2024",
		"http://user:pass@decepticon:2024",
		"http://",
		"://missing-scheme",
	} {
		c := New(Config{URL: raw, Token: "secret"})
		if _, err := c.Health(context.Background()); err == nil {
			t.Errorf("base URL %q was accepted", raw)
		}
		if _, err := c.StartEngagement(context.Background(), TaskRoEInput{
			AuthorizationReference: "AUTH-1",
			Scope:                  []ScopeEntry{{Kind: "ip", Net: "192.0.2.10/32", ApprovedByOperator: true}},
		}); err == nil {
			t.Errorf("start accepted base URL %q", raw)
		}
	}
}

func TestClient_SendsTokenAndDecodesJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ok" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("authorization = %q", got)
		}
		if got := r.Header.Get("x-api-key"); got != "secret" {
			t.Errorf("x-api-key = %q", got)
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()

	got, err := New(Config{URL: srv.URL, Token: "secret"}).Health(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"ok":true}` {
		t.Fatalf("body = %s", got)
	}
}

func TestStartEngagement_PostsMappedRoE(t *testing.T) {
	var sawThreads, sawRuns atomic.Bool
	var runBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/threads":
			sawThreads.Store(true)
			_, _ = io.WriteString(w, `{"thread_id":"t-1"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/threads/t-1/runs":
			sawRuns.Store(true)
			if err := json.NewDecoder(r.Body).Decode(&runBody); err != nil {
				t.Errorf("decode run: %v", err)
			}
			_, _ = io.WriteString(w, `{"run_id":"r-1","status":"pending"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	got, err := New(Config{URL: srv.URL, Token: "secret"}).StartEngagement(context.Background(), TaskRoEInput{
		TaskID:                 9,
		TaskName:               "Lab",
		Client:                 "Lab Client",
		AuthorizationReference: "AUTH-9",
		Scope: []ScopeEntry{
			{Kind: "root_domain", Domain: "app.example.test", ApprovedByOperator: true},
			{Kind: "icp", Value: "ICP-TEST-1", ApprovedByOperator: true},
			{Kind: "keyword", Value: "brand", ApprovedByOperator: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sawThreads.Load() || !sawRuns.Load() {
		t.Fatal("start did not create thread and run")
	}
	if got.ThreadID != "t-1" || got.RunID != "r-1" || got.EngagementName != "artex-9-lab" {
		t.Fatalf("result = %+v", got)
	}
	input, _ := runBody["input"].(map[string]any)
	roe, _ := input["roe"].(map[string]any)
	if roe["authorization_reference"] != "AUTH-9" {
		t.Fatalf("roe auth = %#v", roe["authorization_reference"])
	}
	raw, _ := json.Marshal(roe)
	if strings.Contains(string(raw), "ICP-TEST-1") || strings.Contains(string(raw), `"brand"`) {
		t.Fatalf("icp/keyword leaked into posted RoE: %s", raw)
	}
	if !strings.Contains(string(raw), "app.example.test") {
		t.Fatalf("network target missing from posted RoE: %s", raw)
	}
	me, _ := roe["machine_enforcement"].(map[string]any)
	if me == nil || me["in_scope"] == nil {
		t.Fatalf("machine_enforcement missing: %#v", roe)
	}
}

func TestStartEngagement_RefusesEmptyScopeWithoutCallingServer(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer srv.Close()

	_, err := New(Config{URL: srv.URL}).StartEngagement(context.Background(), TaskRoEInput{
		TaskID:                 1,
		AuthorizationReference: "AUTH-1",
	})
	if !errors.Is(err, ErrEmptyScope) {
		t.Fatalf("want ErrEmptyScope, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("empty scope reached the engine (%d requests)", hits.Load())
	}
}

func TestStartEngagement_RefusesICPKeywordOnlyWithoutCallingServer(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()

	_, err := New(Config{URL: srv.URL}).StartEngagement(context.Background(), TaskRoEInput{
		AuthorizationReference: "AUTH-1",
		Scope: []ScopeEntry{
			{Kind: "icp", Value: "ICP-TEST-1", ApprovedByOperator: true},
			{Kind: "keyword", Value: "brand", ApprovedByOperator: true},
		},
	})
	if !errors.Is(err, ErrEmptyScope) {
		t.Fatalf("want ErrEmptyScope, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatal("icp/keyword-only scope reached the engine")
	}
}

func TestStartEngagement_RefusesMissingAuthorizationWithoutCallingServer(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()

	_, err := New(Config{URL: srv.URL}).StartEngagement(context.Background(), TaskRoEInput{
		Scope: []ScopeEntry{{Kind: "ip", Net: "192.0.2.10/32", ApprovedByOperator: true}},
	})
	if !errors.Is(err, ErrMissingAuthorization) {
		t.Fatalf("want ErrMissingAuthorization, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatal("missing authorization reached the engine")
	}
}

func TestClient_RefusesRedirect(t *testing.T) {
	var otherAuth string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherAuth = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer other.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/ok", http.StatusFound)
	}))
	defer srv.Close()

	_, err := New(Config{URL: srv.URL, Token: "top-secret"}).Health(context.Background())
	if err == nil || !errors.Is(err, ErrRedirect) && !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("redirect was not refused: %v", err)
	}
	if otherAuth != "" {
		t.Fatalf("token leaked to redirect host: %q", otherAuth)
	}
}

func TestClient_RefusesSameHostRedirect(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/ok" {
			http.Redirect(w, r, "/ok-final", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()

	_, err := New(Config{URL: srv.URL, Token: "secret"}).Health(context.Background())
	if err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("same-host redirect was not refused: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("client followed redirect, hits=%d", hits.Load())
	}
}

func TestClient_DisablesEnvProxy(t *testing.T) {
	proxyCalled := false
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyCalled = true
		w.WriteHeader(http.StatusTeapot)
	}))
	defer proxy.Close()
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("HTTPS_PROXY", proxy.URL)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()

	c := New(Config{URL: srv.URL, Token: "secret"})
	if tr, ok := c.http.Transport.(*http.Transport); !ok || tr.Proxy != nil {
		t.Fatalf("expected *http.Transport with Proxy==nil, got %#v", c.http.Transport)
	}
	if _, err := c.Health(context.Background()); err != nil {
		t.Fatalf("health failed with env proxy set: %v", err)
	}
	if proxyCalled {
		t.Fatal("client dialed HTTP_PROXY despite Proxy: nil")
	}
}

func TestClient_TranscriptAndFindingsFromFakeEngine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/threads/t-1/state":
			_, _ = io.WriteString(w, `{"values":{"messages":[{"role":"assistant","content":"scope accepted"}],"findings":[{"title":"Missing security header","severity":"low","summary":"X-Frame-Options absent"}]}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/threads/t-1/runs":
			_, _ = io.WriteString(w, `[{"run_id":"r-1","status":"running"}]`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New(Config{URL: srv.URL})
	entries, err := c.Transcript(context.Background(), "t-1")
	if err != nil || len(entries) != 1 || entries[0].Content != "scope accepted" {
		t.Fatalf("transcript = %+v, %v", entries, err)
	}
	snap, err := c.LatestRunStatus(context.Background(), "t-1")
	if err != nil || snap.Status != "running" {
		t.Fatalf("status = %+v, %v", snap, err)
	}
	findings, err := c.EngineFindings(context.Background(), "t-1", "artex-1-lab")
	if err != nil || len(findings) != 1 || findings[0].Name != "Missing security header" {
		t.Fatalf("findings = %+v, %v", findings, err)
	}
}

func TestClient_ValidThreadIDRejectsPathShaping(t *testing.T) {
	c := New(Config{URL: "http://decepticon:2024"})
	for _, id := range []string{"", "  ", "../etc/passwd", "a/b", "t?x=1", strings.Repeat("a", 129)} {
		if _, err := c.ThreadState(context.Background(), id); err == nil {
			t.Errorf("thread id %q accepted", id)
		}
	}
}
