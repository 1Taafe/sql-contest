-- Proctoring: optional screen capture during a contest. A contest switches it
-- on and sets how often a compressed screenshot is taken. One proctor session
-- exists per participant and contest; it is stopped while screen sharing is
-- off and resumed when the participant shares the screen again.
ALTER TABLE contests
    ADD COLUMN proctoring_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN proctoring_interval_sec INT NOT NULL DEFAULT 25,
    ADD CONSTRAINT contests_proctoring_interval_check CHECK (proctoring_interval_sec BETWEEN 5 AND 300);

CREATE TABLE proctor_sessions (
    id           BIGSERIAL PRIMARY KEY,
    contest_id   BIGINT NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
    user_id      BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    started_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_at     TIMESTAMPTZ,
    stop_count   INT NOT NULL DEFAULT 0,
    UNIQUE (contest_id, user_id)
);
CREATE INDEX proctor_sessions_contest_idx ON proctor_sessions (contest_id, last_seen_at DESC);

CREATE TABLE proctor_snapshots (
    id         BIGSERIAL PRIMARY KEY,
    session_id BIGINT NOT NULL REFERENCES proctor_sessions (id) ON DELETE CASCADE,
    contest_id BIGINT NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
    user_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    width      INT NOT NULL,
    height     INT NOT NULL,
    bytes      INT NOT NULL,
    sha256     BYTEA NOT NULL,
    path       TEXT NOT NULL
);
CREATE INDEX proctor_snapshots_session_idx ON proctor_snapshots (session_id, id DESC);
CREATE INDEX proctor_snapshots_contest_idx ON proctor_snapshots (contest_id, created_at DESC);

CREATE TABLE proctor_events (
    id              BIGSERIAL PRIMARY KEY,
    session_id      BIGINT NOT NULL REFERENCES proctor_sessions (id) ON DELETE CASCADE,
    contest_id      BIGINT NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
    user_id         BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind            TEXT NOT NULL,
    detail          TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    acknowledged_at TIMESTAMPTZ
);
CREATE INDEX proctor_events_session_idx ON proctor_events (session_id, id DESC);
CREATE INDEX proctor_events_alerts_idx ON proctor_events (created_at DESC) WHERE kind = 'screen_stopped' AND acknowledged_at IS NULL;
