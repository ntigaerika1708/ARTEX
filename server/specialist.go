package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/specialist"
)

const specialistSyncInterval = 5 * time.Second

const (
	settingDecepticonURL   = "decepticon_url"
	settingDecepticonToken = "decepticon_token"
)

// specialistConfig prefers stored System Settings and falls back to
// ARTEX_DECEPTICON_* when a setting is empty. The token is never logged.
func (s *Server) specialistConfig() specialist.Config {
	cfg := specialist.FromEnv()
	if s == nil || s.m == nil || s.m.PG() == nil {
		return cfg
	}
	if url, ok, err := s.m.PG().GetSetting(settingDecepticonURL); err == nil && ok && strings.TrimSpace(url) != "" {
		cfg.URL = strings.TrimSpace(url)
	}
	if token, ok, err := s.m.PG().GetSetting(settingDecepticonToken); err == nil && ok && strings.TrimSpace(token) != "" {
		cfg.Token = strings.TrimSpace(token)
	}
	return cfg
}

func (s *Server) specialistTokenSet() bool {
	return strings.TrimSpace(s.specialistConfig().Token) != ""
}

// GET /api/specialist/status reports whether the optional engine is configured
// and reachable. The token is never returned.
func (s *Server) specialistStatus(w http.ResponseWriter, r *http.Request) {
	client := s.specialistClient()
	out := map[string]any{
		"engine":     db.SpecialistEngineDecepticon,
		"configured": client.Configured(),
		"reachable":  false,
		"url":        client.BaseURL(),
	}
	if !client.Configured() {
		out["error"] = specialist.ErrNotConfigured.Error()
		writeJSON(w, 200, out)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if _, err := client.Health(ctx); err != nil {
		out["error"] = err.Error()
		writeJSON(w, 200, out)
		return
	}
	out["reachable"] = true
	writeJSON(w, 200, out)
}

// POST /api/tasks/{id}/specialist/start begins one operator-confirmed engagement.
// Turbo never starts this engine and never approves the start: the route is an
// authenticated operator action, independent of intercept auto-accept.
func (s *Server) startTaskSpecialist(w http.ResponseWriter, r *http.Request) {
	task, taskID, ok := s.specialistTask(w, r)
	if !ok {
		return
	}
	if s.m.PG() == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	client := s.specialistClient()
	if !client.Configured() {
		writeErr(w, 503, specialist.ErrNotConfigured.Error())
		return
	}
	var body struct {
		AuthorizationReference string `json:"authorization_reference"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	in, err := s.taskRoEInput(task, taskID, body.AuthorizationReference)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if _, err := specialist.MapRoE(in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if active, err := s.m.PG().ActiveSpecialistRun(taskID); err != nil {
		writeErr(w, 500, err.Error())
		return
	} else if active != nil {
		writeErr(w, 409, "a specialist run is already active for this task")
		return
	}

	run, err := s.m.PG().CreateSpecialistRun(taskID, db.SpecialistEngineDecepticon, "")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	started, err := client.StartEngagement(ctx, in)
	if err != nil {
		run.Status = db.SpecialistStatusFailed
		run.Error = err.Error()
		now := time.Now().UTC()
		run.FinishedAt = &now
		_ = s.m.PG().UpdateSpecialistRun(run)
		s.recordSpecialistActivity(task, "specialist start refused or failed: "+err.Error(), true)
		code := 502
		if errors.Is(err, specialist.ErrEmptyScope) || errors.Is(err, specialist.ErrMissingAuthorization) || errors.Is(err, specialist.ErrNotConfigured) {
			code = 400
			if errors.Is(err, specialist.ErrNotConfigured) {
				code = 503
			}
		}
		writeErr(w, code, err.Error())
		return
	}
	now := time.Now().UTC()
	run.EngagementName = started.EngagementName
	run.ThreadID = started.ThreadID
	run.Status = specialist.NormalizeRunStatus(started.Status)
	if run.Status == "" || !specialist.ActiveRunStatus(run.Status) {
		run.Status = db.SpecialistStatusRunning
	}
	run.StartedAt = &now
	run.Error = ""
	if err := s.m.PG().UpdateSpecialistRun(run); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.recordSpecialistActivity(task, "specialist engine started ("+started.EngagementName+")", false)
	writeJSON(w, 200, s.specialistDTO(task, run, nil))
}

// GET /api/tasks/{id}/specialist returns the latest run and stored transcript.
func (s *Server) getTaskSpecialist(w http.ResponseWriter, r *http.Request) {
	task, taskID, ok := s.specialistTask(w, r)
	if !ok {
		return
	}
	if s.m.PG() == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	run, err := s.m.PG().LatestSpecialistRun(taskID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	transcript, _ := s.specialistTranscript(task)
	writeJSON(w, 200, s.specialistDTO(task, run, transcript))
}

// POST /api/tasks/{id}/specialist/message queues an operator follow-up.
func (s *Server) messageTaskSpecialist(w http.ResponseWriter, r *http.Request) {
	task, taskID, ok := s.specialistTask(w, r)
	if !ok {
		return
	}
	client := s.specialistClient()
	if !client.Configured() {
		writeErr(w, 503, specialist.ErrNotConfigured.Error())
		return
	}
	run, err := s.m.PG().ActiveSpecialistRun(taskID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if run == nil || strings.TrimSpace(run.ThreadID) == "" {
		writeErr(w, 409, "no active specialist run")
		return
	}
	var body struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "bad json: "+err.Error())
		return
	}
	if strings.TrimSpace(body.Message) == "" {
		writeErr(w, 400, "message is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if _, err := client.SendMessage(ctx, run.ThreadID, body.Message); err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	s.recordSpecialistActivity(task, "operator message sent to specialist engine", false)
	writeJSON(w, 200, s.specialistDTO(task, run, nil))
}

// POST /api/tasks/{id}/specialist/cancel stops the active engagement.
// Cancel stays an operator action; turbo and MCP cannot issue it.
func (s *Server) cancelTaskSpecialist(w http.ResponseWriter, r *http.Request) {
	task, taskID, ok := s.specialistTask(w, r)
	if !ok {
		return
	}
	run, err := s.m.PG().ActiveSpecialistRun(taskID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if run == nil {
		writeErr(w, 409, "no active specialist run")
		return
	}
	client := s.specialistClient()
	if client.Configured() && strings.TrimSpace(run.ThreadID) != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		if _, err := client.CancelEngagement(ctx, run.ThreadID); err != nil {
			run.Error = err.Error()
			_ = s.m.PG().UpdateSpecialistRun(run)
			writeErr(w, 502, err.Error())
			return
		}
	}
	now := time.Now().UTC()
	run.Status = db.SpecialistStatusCancelled
	run.FinishedAt = &now
	run.Error = ""
	if err := s.m.PG().UpdateSpecialistRun(run); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.recordSpecialistActivity(task, "specialist engine cancelled", false)
	writeJSON(w, 200, s.specialistDTO(task, run, nil))
}

// POST /api/tasks/{id}/specialist/sync pulls status, transcript and findings now.
func (s *Server) syncTaskSpecialist(w http.ResponseWriter, r *http.Request) {
	task, taskID, ok := s.specialistTask(w, r)
	if !ok {
		return
	}
	run, err := s.m.PG().LatestSpecialistRun(taskID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if run == nil {
		writeErr(w, 404, "no specialist run")
		return
	}
	if err := s.syncSpecialistRun(r.Context(), run); err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	fresh, _ := s.m.PG().LatestSpecialistRun(taskID)
	transcript, _ := s.specialistTranscript(task)
	writeJSON(w, 200, s.specialistDTO(task, fresh, transcript))
}

func (s *Server) startSpecialistSync() {
	if s.m == nil || s.m.PG() == nil {
		return
	}
	s.specialistWG.Add(1)
	go func() {
		defer s.specialistWG.Done()
		ticker := time.NewTicker(specialistSyncInterval)
		defer ticker.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-ticker.C:
				s.pollActiveSpecialistRuns()
			}
		}
	}()
}

func (s *Server) pollActiveSpecialistRuns() {
	if s.m == nil || s.m.PG() == nil {
		return
	}
	runs, err := s.m.PG().ListActiveSpecialistRuns()
	if err != nil {
		log.Printf("[specialist] list active runs: %v", err)
		return
	}
	for _, run := range runs {
		if s.ctx.Err() != nil {
			return
		}
		if err := s.syncSpecialistRun(s.ctx, run); err != nil {
			log.Printf("[specialist] sync task %d run %d: %v", run.TaskID, run.ID, err)
		}
	}
}

func (s *Server) syncSpecialistRun(ctx context.Context, run *db.SpecialistRun) error {
	if run == nil || s.m.PG() == nil {
		return nil
	}
	client := s.specialistClient()
	if !client.Configured() {
		return specialist.ErrNotConfigured
	}
	if strings.TrimSpace(run.ThreadID) == "" {
		return nil
	}
	task := s.taskByNumericID(run.TaskID)
	pollCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	snap, err := client.LatestRunStatus(pollCtx, run.ThreadID)
	if err != nil {
		run.Error = err.Error()
		_ = s.m.PG().UpdateSpecialistRun(run)
		return err
	}
	if snap.Status != "" && snap.Status != run.Status {
		run.Status = snap.Status
		if task != nil {
			s.recordSpecialistActivity(task, "specialist status "+snap.Status, snap.Status == db.SpecialistStatusFailed)
		}
	}

	entries, err := client.Transcript(pollCtx, run.ThreadID)
	if err != nil {
		run.Error = err.Error()
		_ = s.m.PG().UpdateSpecialistRun(run)
		return err
	}
	if int64(len(entries)) > run.TranscriptCursor {
		for _, entry := range entries[run.TranscriptCursor:] {
			if task != nil {
				s.recordSpecialistTranscript(task, entry)
			}
		}
		run.TranscriptCursor = int64(len(entries))
	}

	findings, err := client.EngineFindings(pollCtx, run.ThreadID, run.EngagementName)
	if err != nil {
		run.Error = err.Error()
		_ = s.m.PG().UpdateSpecialistRun(run)
		return err
	}
	imported := 0
	for i, f := range findings {
		if int64(i) < run.FindingsCursor {
			continue
		}
		exists, err := s.m.PG().ImportedFindingExists(run.TaskID, db.FindingSourceDecepticon, f.Name, f.Summary)
		if err != nil {
			return err
		}
		if !exists {
			if _, err := s.m.PG().AddImportedFinding(run.TaskID, f.VulnClass, f.Name, f.Severity, f.Summary, f.Evidence, db.FindingSourceDecepticon, db.FindingSourceDecepticon); err != nil {
				return err
			}
			imported++
		}
		run.FindingsCursor = int64(i + 1)
	}
	if imported > 0 && task != nil {
		s.recordSpecialistActivity(task, "imported "+strconv.Itoa(imported)+" pending specialist finding(s)", false)
	}

	if !specialist.ActiveRunStatus(run.Status) {
		now := time.Now().UTC()
		run.FinishedAt = &now
	}
	run.Error = ""
	return s.m.PG().UpdateSpecialistRun(run)
}

func (s *Server) specialistClient() *specialist.Client {
	return specialist.New(s.specialistConfig())
}

func (s *Server) specialistTask(w http.ResponseWriter, r *http.Request) (*Task, int64, bool) {
	t, ok := s.m.Task(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "task not found")
		return nil, 0, false
	}
	id, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 500, "task id is not numeric")
		return nil, 0, false
	}
	return t, id, true
}

func (s *Server) taskByNumericID(id int64) *Task {
	if s.m == nil {
		return nil
	}
	t, ok := s.m.Task(strconv.FormatInt(id, 10))
	if !ok {
		return nil
	}
	return t
}

func (s *Server) taskRoEInput(task *Task, taskID int64, authorization string) (specialist.TaskRoEInput, error) {
	pg := s.m.PG()
	rows, err := pg.Assets().ListTaskScope(taskID)
	if err != nil {
		return specialist.TaskRoEInput{}, err
	}
	in := specialist.TaskRoEInput{
		TaskID:                 taskID,
		TaskName:               task.Name,
		Client:                 task.Name,
		AuthorizationReference: authorization,
		Scope:                  make([]specialist.ScopeEntry, 0, len(rows)),
	}
	if stored, err := pg.GetTask(taskID); err == nil && stored != nil {
		if in.TaskName == "" {
			in.TaskName = stored.Name
		}
		if len(stored.CompanyIDs) > 0 {
			if co, err := pg.Companies().GetCompany(stored.CompanyIDs[0]); err == nil && co != nil && co.Name != "" {
				in.Client = co.Name
			}
		}
	}
	seenCompany := map[int64]bool{}
	for _, row := range rows {
		entry := specialist.ScopeEntry{
			Kind:               row.Kind,
			Domain:             row.Domain,
			Net:                row.Net,
			Value:              row.Value,
			ApprovedByOperator: row.ApprovedByOperator,
			Expanded:           row.Expanded,
		}
		if row.CompanyID != nil {
			entry.CompanyID = *row.CompanyID
		}
		in.Scope = append(in.Scope, entry)
		if row.Kind == "company" && row.CompanyID != nil && row.ApprovedByOperator && !row.Expanded && !seenCompany[*row.CompanyID] {
			seenCompany[*row.CompanyID] = true
			grants, err := pg.CompanyEgressForTask(taskID, *row.CompanyID)
			if err != nil {
				return specialist.TaskRoEInput{}, err
			}
			for _, g := range grants {
				in.CompanyGrants = append(in.CompanyGrants, specialist.CompanyGrant{
					CompanyID: *row.CompanyID,
					Kind:      g.Kind,
					Value:     g.Value,
				})
			}
		}
	}
	if task.Store != nil {
		if constraints, err := task.Store.ListConstraints(); err == nil {
			for _, c := range constraints {
				if c.Kind != "deny" {
					continue
				}
				in.OutOfScope = append(in.OutOfScope, specialist.OutOfScopeEntry{Target: c.Text, Notes: "task constraint"})
			}
		}
	}
	return in, nil
}

func (s *Server) specialistDTO(task *Task, run *db.SpecialistRun, transcript []map[string]any) map[string]any {
	client := s.specialistClient()
	out := map[string]any{
		"engine":     db.SpecialistEngineDecepticon,
		"configured": client.Configured(),
		"run":        nil,
		"transcript": transcript,
	}
	if transcript == nil {
		out["transcript"] = []map[string]any{}
	}
	if task != nil {
		out["task_id"] = task.ID
		out["turbo"] = task.turbo.Load()
	}
	if run != nil {
		item := map[string]any{
			"id":                run.ID,
			"task_id":           run.TaskID,
			"engine":            run.Engine,
			"engagement_name":   run.EngagementName,
			"thread_id":         run.ThreadID,
			"status":            run.Status,
			"transcript_cursor": run.TranscriptCursor,
			"findings_cursor":   run.FindingsCursor,
			"error":             run.Error,
			"created_at":        run.CreatedAt,
			"updated_at":        run.UpdatedAt,
		}
		if run.StartedAt != nil {
			item["started_at"] = run.StartedAt
		}
		if run.FinishedAt != nil {
			item["finished_at"] = run.FinishedAt
		}
		out["run"] = item
	}
	return out
}

func (s *Server) specialistTranscript(task *Task) ([]map[string]any, error) {
	if task == nil || task.Store == nil {
		return []map[string]any{}, nil
	}
	rows, _, err := task.Store.ActivityList(nil, 0, 500)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0)
	for _, a := range rows {
		if a.Worker != db.FindingSourceDecepticon || a.Kind != "specialist_transcript" {
			continue
		}
		item := map[string]any{"id": a.ID, "summary": a.Summary, "created_at": a.CreatedAt}
		if len(a.Metadata) > 0 {
			var meta map[string]any
			if json.Unmarshal(a.Metadata, &meta) == nil {
				item["role"] = meta["role"]
				item["content"] = meta["content"]
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Server) recordSpecialistActivity(task *Task, summary string, isError bool) {
	if task == nil || task.Store == nil {
		return
	}
	_, _ = task.Store.AppendActivity(db.Activity{
		Worker:  db.FindingSourceDecepticon,
		Kind:    "specialist",
		Summary: summary,
		IsError: isError,
	})
}

func (s *Server) recordSpecialistTranscript(task *Task, entry specialist.TranscriptEntry) {
	if task == nil || task.Store == nil {
		return
	}
	meta, _ := json.Marshal(map[string]any{"role": entry.Role, "content": entry.Content})
	_, _ = task.Store.AppendActivity(db.Activity{
		Worker:   db.FindingSourceDecepticon,
		Kind:     "specialist_transcript",
		Summary:  entry.Role + ": " + clipActivitySummary(entry.Content),
		Detail:   entry.Content,
		Metadata: meta,
	})
}

func clipActivitySummary(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 180 {
		return s[:180] + "..."
	}
	return s
}
