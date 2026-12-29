-- Specialist engine runs: one row per external engagement (Decepticon) started
-- from an ARTEX task. ARTEX stays the console: scope, evidence and approvals
-- live here; the engine only executes in its own stack and is polled over its
-- published API. The adapter lands separately; this migration only stores runs.
--
-- status values: pending / starting / running / completed / failed / cancelled.
-- No CHECK on the values: like findings.status, a server-side whitelist
-- validates uniformly so a new state never needs a schema change.
CREATE TABLE IF NOT EXISTS specialist_runs (
    id              BIGSERIAL PRIMARY KEY,
    task_id         BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    -- Which external engine ran the engagement ('decepticon' today); kept
    -- explicit so a second engine never needs a backfill.
    engine          TEXT NOT NULL DEFAULT 'decepticon' CHECK (length(btrim(engine)) > 0),
    -- RoE engagement_name sent to the engine, and the engine's thread/run id;
    -- thread_id is '' until the engine accepts the start.
    engagement_name TEXT NOT NULL DEFAULT '',
    thread_id       TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'pending',
    -- Sync cursors: count of transcript entries already stored and of engine
    -- findings already imported. The sync loop resumes from them, so a retry
    -- never duplicates a transcript line or an imported finding.
    transcript_cursor BIGINT NOT NULL DEFAULT 0,
    findings_cursor   BIGINT NOT NULL DEFAULT 0,
    -- Last sync/start error, '' when healthy; kept on the run so the task card
    -- can show why a run stalled without digging through logs.
    error           TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- NULL until the engine accepts the start / until the run reaches a
    -- terminal status.
    started_at      TIMESTAMPTZ,
    finished_at     TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_specialist_runs_task ON specialist_runs(task_id, id DESC);
-- The server sync loop scans for non-terminal runs by status.
CREATE INDEX IF NOT EXISTS idx_specialist_runs_status ON specialist_runs(status, id);
DROP TRIGGER IF EXISTS trg_specialist_runs_upd ON specialist_runs;
CREATE TRIGGER trg_specialist_runs_upd BEFORE UPDATE ON specialist_runs
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Where a finding came from: 'artex' (native workers, the default so existing
-- rows keep their meaning) or the specialist engine (e.g. 'decepticon').
-- Imported findings stay status 'pending' until ARTEX's own evidence rules
-- verify them; source only marks provenance for the origin badge and filters.
ALTER TABLE findings ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'artex';
