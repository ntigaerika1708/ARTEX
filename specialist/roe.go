package specialist

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
	"unicode"
)

var (
	// ErrEmptyScope is returned when no operator-approved network target remains.
	ErrEmptyScope = errors.New("specialist start refused: task has no operator-approved network scope")
	// ErrMissingAuthorization is returned when authorization_reference is blank.
	ErrMissingAuthorization = errors.New("specialist start refused: authorization reference is required")
	// ErrNonNetworkTarget is returned when a caller tries to treat icp/keyword as a network target.
	ErrNonNetworkTarget = errors.New("specialist start refused: icp and keyword targets are not network targets")
)

// ScopeEntry is one task_scope row used to build a RoE. The adapter does not
// read the database; the caller supplies the rows.
type ScopeEntry struct {
	Kind               string
	Domain             string
	Net                string
	Value              string
	CompanyID          int64
	ApprovedByOperator bool
	Expanded           bool
}

// CompanyGrant is one frozen task_scope_egress row for an approved company.
type CompanyGrant struct {
	CompanyID int64
	Kind      string // domain|cidr
	Value     string
}

// OutOfScopeEntry is one exclusion copied into the RoE denylist.
type OutOfScopeEntry struct {
	Target string
	Type   string
	Notes  string
}

// TaskRoEInput is the task snapshot the mapper needs. AuthorizationReference
// is supplied by the operator at start; ARTEX tasks do not store it today.
type TaskRoEInput struct {
	TaskID                 int64
	TaskName               string
	Client                 string
	AuthorizationReference string
	StartDate              time.Time
	EndDate                time.Time
	TestingWindow          string
	EngagementType         string
	Scope                  []ScopeEntry
	CompanyGrants          []CompanyGrant
	OutOfScope             []OutOfScopeEntry
}

// ScopeTarget is one in_scope / out_of_scope object in the engine RoE.
type ScopeTarget struct {
	Target string `json:"target"`
	Type   string `json:"type"`
	Notes  string `json:"notes,omitempty"`
}

// MachineEnforcement is the allow/deny block the engine sandbox reads.
type MachineEnforcement struct {
	InScope    []string `json:"in_scope"`
	OutOfScope []string `json:"out_of_scope,omitempty"`
}

// RoE is the Rules of Engagement document generated from task scope.
type RoE struct {
	EngagementName         string             `json:"engagement_name"`
	Client                 string             `json:"client"`
	StartDate              string             `json:"start_date"`
	EndDate                string             `json:"end_date"`
	EngagementType         string             `json:"engagement_type"`
	TestingWindow          string             `json:"testing_window"`
	InScope                []ScopeTarget      `json:"in_scope"`
	OutOfScope             []ScopeTarget      `json:"out_of_scope"`
	AuthorizationReference string             `json:"authorization_reference"`
	MachineEnforcement     MachineEnforcement `json:"machine_enforcement"`
}

// NetworkTargets returns the in-scope target strings, in RoE order.
func (r RoE) NetworkTargets() []string {
	out := make([]string, 0, len(r.InScope))
	for _, e := range r.InScope {
		out = append(out, e.Target)
	}
	return out
}

// MapRoE builds a RoE from task scope. icp and keyword rows never become
// network targets. Unapproved or expanded rows are ignored. An empty network
// list or a blank authorization reference is refused.
func MapRoE(in TaskRoEInput) (RoE, error) {
	if strings.TrimSpace(in.AuthorizationReference) == "" {
		return RoE{}, ErrMissingAuthorization
	}

	seen := map[string]bool{}
	var inScope []ScopeTarget
	var machine []string
	add := func(target, typ string) {
		target = strings.TrimSpace(target)
		if target == "" {
			return
		}
		key := typ + "\x00" + strings.ToLower(target)
		if seen[key] {
			return
		}
		seen[key] = true
		inScope = append(inScope, ScopeTarget{Target: target, Type: typ})
		machine = append(machine, target)
	}

	grantsByCompany := map[int64][]CompanyGrant{}
	for _, g := range in.CompanyGrants {
		if g.CompanyID <= 0 {
			continue
		}
		grantsByCompany[g.CompanyID] = append(grantsByCompany[g.CompanyID], g)
	}

	for _, row := range in.Scope {
		kind := strings.ToLower(strings.TrimSpace(row.Kind))
		if kind == "icp" || kind == "keyword" {
			continue
		}
		if !row.ApprovedByOperator || row.Expanded {
			continue
		}
		switch kind {
		case "root_domain", "subdomain", "domain":
			host := strings.TrimSpace(row.Domain)
			if host == "" {
				host = strings.TrimSpace(row.Value)
			}
			host = strings.ToLower(strings.TrimPrefix(host, "*."))
			host = strings.TrimPrefix(host, ".")
			if host == "" {
				continue
			}
			typ := "domain"
			if kind == "subdomain" {
				typ = "hostname"
			}
			add(host, typ)
			if kind == "root_domain" {
				add("*."+host, "domain")
			}
		case "ip":
			target := hostCIDROrIP(row.Net, row.Value)
			if target == "" {
				continue
			}
			add(target, "ip")
		case "cidr", "ip_range":
			target := strings.TrimSpace(row.Net)
			if target == "" {
				target = strings.TrimSpace(row.Value)
			}
			if target == "" {
				continue
			}
			add(target, "ip-range")
		case "company":
			for _, g := range grantsByCompany[row.CompanyID] {
				switch strings.ToLower(strings.TrimSpace(g.Kind)) {
				case "domain":
					host := strings.ToLower(strings.TrimSpace(g.Value))
					host = strings.TrimPrefix(host, "*.")
					host = strings.TrimPrefix(host, ".")
					add(host, "domain")
				case "cidr", "ip":
					add(strings.TrimSpace(g.Value), "ip-range")
				}
			}
		}
	}

	if len(inScope) == 0 {
		return RoE{}, ErrEmptyScope
	}

	var outScope []ScopeTarget
	var machineOut []string
	outSeen := map[string]bool{}
	for _, ex := range in.OutOfScope {
		target := strings.TrimSpace(ex.Target)
		if target == "" {
			continue
		}
		typ := strings.TrimSpace(ex.Type)
		if typ == "" {
			typ = inferTargetType(target)
		}
		key := strings.ToLower(target)
		if outSeen[key] {
			continue
		}
		outSeen[key] = true
		outScope = append(outScope, ScopeTarget{Target: target, Type: typ, Notes: strings.TrimSpace(ex.Notes)})
		machineOut = append(machineOut, target)
	}
	if outScope == nil {
		outScope = []ScopeTarget{}
	}

	start, end := in.StartDate, in.EndDate
	if start.IsZero() {
		start = time.Now().UTC()
	}
	if end.IsZero() {
		end = start
	}
	window := strings.TrimSpace(in.TestingWindow)
	if window == "" {
		window = "00:00-23:59 UTC"
	}
	engType := strings.TrimSpace(in.EngagementType)
	if engType == "" {
		engType = "external"
	}
	client := strings.TrimSpace(in.Client)
	if client == "" {
		client = strings.TrimSpace(in.TaskName)
	}
	if client == "" {
		client = "AegisStrike operator"
	}

	return RoE{
		EngagementName:         engagementName(in.TaskID, in.TaskName),
		Client:                 client,
		StartDate:              start.UTC().Format("2006-01-02"),
		EndDate:                end.UTC().Format("2006-01-02"),
		EngagementType:         engType,
		TestingWindow:          window,
		InScope:                inScope,
		OutOfScope:             outScope,
		AuthorizationReference: strings.TrimSpace(in.AuthorizationReference),
		MachineEnforcement: MachineEnforcement{
			InScope:    machine,
			OutOfScope: machineOut,
		},
	}, nil
}

// RefuseNetworkTarget reports whether kind is a coverage-only label that must
// never be sent to the engine as a host, IP or CIDR.
func RefuseNetworkTarget(kind, value string) error {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "icp", "keyword":
		return fmt.Errorf("%w: %s %q", ErrNonNetworkTarget, kind, strings.TrimSpace(value))
	default:
		return nil
	}
}

func hostCIDROrIP(netStr, value string) string {
	raw := strings.TrimSpace(netStr)
	if raw == "" {
		raw = strings.TrimSpace(value)
	}
	if raw == "" {
		return ""
	}
	if ip, ipnet, err := net.ParseCIDR(raw); err == nil {
		ones, bits := ipnet.Mask.Size()
		if ones == bits {
			return ip.String()
		}
		return ipnet.String()
	}
	if ip := net.ParseIP(raw); ip != nil {
		return ip.String()
	}
	return raw
}

func inferTargetType(target string) string {
	if _, _, err := net.ParseCIDR(target); err == nil {
		return "ip-range"
	}
	if net.ParseIP(target) != nil {
		return "ip"
	}
	return "hostname"
}

func engagementName(taskID int64, taskName string) string {
	slug := slugify(taskName)
	if slug == "" {
		slug = "task"
	}
	if taskID > 0 {
		return fmt.Sprintf("artex-%d-%s", taskID, slug)
	}
	return "artex-" + slug
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || unicode.IsSpace(r):
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
		if b.Len() >= 48 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}
