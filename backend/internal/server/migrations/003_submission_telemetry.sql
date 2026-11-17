-- Editing telemetry reported by the participant's SQL editor together with a
-- submission, and the suspicion flags derived from it (see suspicion.go).
ALTER TABLE submissions
    ADD COLUMN telemetry JSONB,
    ADD COLUMN suspicion JSONB;
