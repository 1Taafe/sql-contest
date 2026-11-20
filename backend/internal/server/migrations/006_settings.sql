-- Settings that administrators change while the server runs; they take
-- precedence over the environment. Key 'limits': the limits of participant
-- requests (query and script timeouts, result rows, pauses between runs and
-- between submissions), see limits.go.
CREATE TABLE settings (
    key        TEXT PRIMARY KEY,
    value      JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by BIGINT REFERENCES users (id) ON DELETE SET NULL
);
