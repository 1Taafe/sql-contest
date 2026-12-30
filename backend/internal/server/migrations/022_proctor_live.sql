-- Third proctoring mode: live streaming with recording. Quality can be set per
-- contest; merged videos keep the wall-clock stops between segments; chunk
-- uploads are numbered for a reliable client queue; sessions report pending
-- uploads for the admin metrics.
ALTER TABLE contests DROP CONSTRAINT IF EXISTS contests_proctoring_mode_check;
ALTER TABLE contests
    ADD CONSTRAINT contests_proctoring_mode_check CHECK (proctoring_mode IN ('snapshots', 'video', 'live')),
    ADD COLUMN proctoring_quality TEXT NOT NULL DEFAULT '';

ALTER TABLE proctor_videos
    ADD COLUMN markers JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN chunk_count INT NOT NULL DEFAULT 0;

ALTER TABLE proctor_sessions
    ADD COLUMN pending_chunks INT NOT NULL DEFAULT 0;
