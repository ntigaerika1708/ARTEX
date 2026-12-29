package specialist

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func approvedScope() []ScopeEntry {
	return []ScopeEntry{
		{Kind: "root_domain", Domain: "app.example.test", ApprovedByOperator: true},
		{Kind: "subdomain", Domain: "api.example.test", ApprovedByOperator: true},
		{Kind: "ip", Net: "192.0.2.10/32", ApprovedByOperator: true},
		{Kind: "cidr", Net: "198.51.100.0/24", ApprovedByOperator: true},
		{Kind: "company", CompanyID: 7, ApprovedByOperator: true},
		{Kind: "icp", Value: "ICP-TEST-1", ApprovedByOperator: true},
		{Kind: "keyword", Value: "Example Brand", ApprovedByOperator: true},
		{Kind: "root_domain", Domain: "unapproved.example.test", ApprovedByOperator: false},
		{Kind: "subdomain", Domain: "expanded.example.test", ApprovedByOperator: true, Expanded: true},
	}
}

func TestMapRoE_MapsNetworkScopeAndSkipsICPKeyword(t *testing.T) {
	roe, err := MapRoE(TaskRoEInput{
		TaskID:                 42,
		TaskName:               "Portal Review",
		Client:                 "Example Corp",
		AuthorizationReference: "AUTH-2026-42",
		StartDate:              time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:                time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
		TestingWindow:          "09:00-18:00 UTC",
		Scope:                  approvedScope(),
		CompanyGrants: []CompanyGrant{
			{CompanyID: 7, Kind: "domain", Value: "corp.example.test"},
			{CompanyID: 7, Kind: "cidr", Value: "203.0.113.0/24"},
			{CompanyID: 7, Kind: "icp", Value: "should-not-appear"},
		},
		OutOfScope: []OutOfScopeEntry{
			{Target: "status.example.test", Type: "hostname", Notes: "third party"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if roe.EngagementName != "artex-42-portal-review" {
		t.Fatalf("engagement_name = %q", roe.EngagementName)
	}
	if roe.Client != "Example Corp" || roe.AuthorizationReference != "AUTH-2026-42" {
		t.Fatalf("client/auth = %q / %q", roe.Client, roe.AuthorizationReference)
	}
	if roe.StartDate != "2026-12-01" || roe.EndDate != "2026-12-02" || roe.TestingWindow != "09:00-18:00 UTC" {
		t.Fatalf("window = %s %s %s", roe.StartDate, roe.EndDate, roe.TestingWindow)
	}
	got := strings.Join(roe.NetworkTargets(), ",")
	for _, want := range []string{"app.example.test", "*.app.example.test", "api.example.test", "192.0.2.10", "198.51.100.0/24", "corp.example.test", "203.0.113.0/24"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing network target %q in %q", want, got)
		}
	}
	for _, banned := range []string{"ICP-TEST-1", "Example Brand", "unapproved.example.test", "expanded.example.test", "should-not-appear"} {
		if strings.Contains(got, banned) {
			t.Errorf("non-network or unapproved target leaked: %q in %q", banned, got)
		}
	}
	if len(roe.MachineEnforcement.InScope) != len(roe.InScope) {
		t.Fatalf("machine_enforcement.in_scope = %v, in_scope = %v", roe.MachineEnforcement.InScope, roe.NetworkTargets())
	}
	if len(roe.OutOfScope) != 1 || roe.OutOfScope[0].Target != "status.example.test" {
		t.Fatalf("out_of_scope = %+v", roe.OutOfScope)
	}
}

func TestMapRoE_RefusesEmptyScope(t *testing.T) {
	_, err := MapRoE(TaskRoEInput{
		TaskID:                 1,
		AuthorizationReference: "AUTH-1",
	})
	if !errors.Is(err, ErrEmptyScope) {
		t.Fatalf("want ErrEmptyScope, got %v", err)
	}
}

func TestMapRoE_ICPKeywordOnlyIsEmptyNetworkScope(t *testing.T) {
	_, err := MapRoE(TaskRoEInput{
		TaskID:                 1,
		AuthorizationReference: "AUTH-1",
		Scope: []ScopeEntry{
			{Kind: "icp", Value: "ICP-TEST-1", ApprovedByOperator: true},
			{Kind: "keyword", Value: "brand", ApprovedByOperator: true},
		},
	})
	if !errors.Is(err, ErrEmptyScope) {
		t.Fatalf("want ErrEmptyScope, got %v", err)
	}
}

func TestMapRoE_RefusesMissingAuthorization(t *testing.T) {
	_, err := MapRoE(TaskRoEInput{
		TaskID: 1,
		Scope:  []ScopeEntry{{Kind: "ip", Net: "192.0.2.10/32", ApprovedByOperator: true}},
	})
	if !errors.Is(err, ErrMissingAuthorization) {
		t.Fatalf("want ErrMissingAuthorization, got %v", err)
	}
}

func TestRefuseNetworkTarget_ICPAndKeyword(t *testing.T) {
	if err := RefuseNetworkTarget("icp", "ICP-TEST-1"); !errors.Is(err, ErrNonNetworkTarget) {
		t.Fatalf("icp: %v", err)
	}
	if err := RefuseNetworkTarget("keyword", "brand"); !errors.Is(err, ErrNonNetworkTarget) {
		t.Fatalf("keyword: %v", err)
	}
	if err := RefuseNetworkTarget("root_domain", "app.example.test"); err != nil {
		t.Fatalf("domain refused: %v", err)
	}
}

func TestFromEnv_EmptyByDefault(t *testing.T) {
	t.Setenv(envURL, "")
	t.Setenv(envToken, "")
	t.Setenv(envWorkspace, "")
	cfg := FromEnv()
	if cfg.Configured() || cfg.URL != "" || cfg.Token != "" || cfg.Workspace != "" {
		t.Fatalf("expected empty config, got %+v", cfg)
	}
	if NewFromEnv().Configured() {
		t.Fatal("client from empty env must be unconfigured")
	}
}
