package db

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

const (
	SpecialistEngineDecepticon = "decepticon"
	FindingSourceARTEX         = "artex"
	FindingSourceDecepticon    = "decepticon"

	SpecialistStatusPending   = "pending"
	SpecialistStatusStarting  = "starting"
	SpecialistStatusRunning   = "running"
	SpecialistStatusCompleted = "completed"
	SpecialistStatusFailed    = "failed"
	SpecialistStatusCancelled = "cancelled"
)

// SpecialistRun is one external engagement started from an ARTEX task.
type SpecialistRun struct {
	ID               int64
	TaskID           int64
	Engine           string
	EngagementName   string
	ThreadID         string
	Status           string
	TranscriptCursor int64
	FindingsCursor   int64
	Error            string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	StartedAt        *time.Time
	FinishedAt       *time.Time
}

// ValidSpecialistStatus reports whether s is a known specialist run state.
func ValidSpecialistStatus(s string) bool {
	switch s {
	case SpecialistStatusPending, SpecialistStatusStarting, SpecialistStatusRunning,
		SpecialistStatusCompleted, SpecialistStatusFailed, SpecialistStatusCancelled:
		return true
	}
	return false
}

// ActiveSpecialistStatus reports whether the sync loop should still poll s.
func ActiveSpecialistStatus(s string) bool {
	switch s {
	case SpecialistStatusPending, SpecialistStatusStarting, SpecialistStatusRunning:
		return true
	}
	return false
}

const specialistRunCols = `id, task_id, engine, engagement_name, thread_id, status,
	transcript_cursor, findings_cursor, error, created_at, updated_at, started_at, finished_at`

func scanSpecialistRun(scanner interface{ Scan(...any) error }) (*SpecialistRun, error) {
	var r SpecialistRun
	var started, finished sql.NullTime
	if err := scanner.Scan(&r.ID, &r.TaskID, &r.Engine, &r.EngagementName, &r.ThreadID, &r.Status,
		&r.TranscriptCursor, &r.FindingsCursor, &r.Error, &r.CreatedAt, &r.UpdatedAt, &started, &finished); err != nil {
		return nil, err
	}
	if started.Valid {
		t := started.Time
		r.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time
		r.FinishedAt = &t
	}
	return &r, nil
}

// CreateSpecialistRun inserts a starting row for one task. The caller must
// refuse a second active run; this insert does not enforce that uniqueness.
func (d *DB) CreateSpecialistRun(taskID int64, engine, engagementName string) (*SpecialistRun, error) {
	if taskID <= 0 {
		return nil, fmt.Errorf("task id is required")
	}
	engine = strings.TrimSpace(engine)
	if engine == "" {
		engine = SpecialistEngineDecepticon
	}
	return scanSpecialistRun(d.QueryRow(`
INSERT INTO specialist_runs (task_id, engine, engagement_name, status)
VALUES ($1, $2, $3, $4)
RETURNING `+specialistRunCols, taskID, engine, strings.TrimSpace(engagementName), SpecialistStatusStarting))
}

// LatestSpecialistRun returns the newest run for a task, or nil.
func (d *DB) LatestSpecialistRun(taskID int64) (*SpecialistRun, error) {
	r, err := scanSpecialistRun(d.QueryRow(`
SELECT `+specialistRunCols+` FROM specialist_runs WHERE task_id=$1 ORDER BY id DESC LIMIT 1`, taskID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return r, err
}

// ActiveSpecialistRun returns the newest non-terminal run for a task, or nil.
func (d *DB) ActiveSpecialistRun(taskID int64) (*SpecialistRun, error) {
	r, err := scanSpecialistRun(d.QueryRow(`
SELECT `+specialistRunCols+` FROM specialist_runs
WHERE task_id=$1 AND status IN ('pending','starting','running')
ORDER BY id DESC LIMIT 1`, taskID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return r, err
}

// ListActiveSpecialistRuns returns every run the sync loop should poll.
func (d *DB) ListActiveSpecialistRuns() ([]*SpecialistRun, error) {
	rows, err := d.Query(`
SELECT ` + specialistRunCols + ` FROM specialist_runs
WHERE status IN ('pending','starting','running')
ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*SpecialistRun
	for rows.Next() {
		r, err := scanSpecialistRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpdateSpecialistRun writes the mutable sync fields of one run.
func (d *DB) UpdateSpecialistRun(r *SpecialistRun) error {
	if r == nil || r.ID <= 0 {
		return fmt.Errorf("specialist run id is required")
	}
	if !ValidSpecialistStatus(r.Status) {
		return fmt.Errorf("invalid specialist status %q", r.Status)
	}
	_, err := d.Exec(`
UPDATE specialist_runs SET
	engagement_name=$2, thread_id=$3, status=$4,
	transcript_cursor=$5, findings_cursor=$6, error=$7,
	started_at=$8, finished_at=$9
WHERE id=$1`,
		r.ID, r.EngagementName, r.ThreadID, r.Status,
		r.TranscriptCursor, r.FindingsCursor, clipSpecialistError(r.Error),
		r.StartedAt, r.FinishedAt)
	return err
}

// AddImportedFinding stores a specialist finding as pending with the given source.
// Native AddFinding keeps the default source 'artex'.
func (d *DB) AddImportedFinding(taskID int64, vulnclass, name, severity, summary, evidence, worker, source string) (int64, error) {
	if taskID <= 0 {
		return 0, fmt.Errorf("task id is required")
	}
	source = strings.TrimSpace(source)
	if source == "" {
		return 0, fmt.Errorf("finding source is required")
	}
	if !ValidSeverity(severity) {
		severity = SeverityMedium
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Imported specialist finding"
	}
	if strings.TrimSpace(worker) == "" {
		worker = source
	}
	var id int64
	err := d.QueryRow(`
INSERT INTO findings (task_id, vulnclass, name, severity, summary, evidence, worker, asset_ids, status, source)
VALUES ($1, $2, $3, $4, $5, $6, $7, '[]', $8, $9)
RETURNING id`,
		taskID, vulnclass, name, severity, summary, evidence, worker, FindingPending, source,
	).Scan(&id)
	return id, err
}

// ImportedFindingExists reports whether this task already stored the same
// specialist finding, so a retried sync stays idempotent.
func (d *DB) ImportedFindingExists(taskID int64, source, name, summary string) (bool, error) {
	var n int
	err := d.QueryRow(`
SELECT COUNT(*) FROM findings
WHERE task_id=$1 AND source=$2 AND name=$3 AND summary=$4`,
		taskID, source, name, summary).Scan(&n)
	return n > 0, err
}

// FindingSource returns findings.source for one row.
func (d *DB) FindingSource(id int64) (string, error) {
	var source string
	err := d.QueryRow(`SELECT COALESCE(source, 'artex') FROM findings WHERE id=$1`, id).Scan(&source)
	return source, err
}

func clipSpecialistError(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 1000 {
		return s[:1000]
	}
	return s
}
