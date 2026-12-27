-- Second proctoring mode: low-fps screen video. Per contest mode, video
-- recordings metadata and a live frame on the session itself.
ALTER TABLE contests
    ADD COLUMN proctoring_mode TEXT NOT NULL DEFAULT 'snapshots'
    CHECK (proctoring_mode IN ('snapshots', 'video'));

ALTER TABLE proctor_sessions
    ADD COLUMN thumbnail BYTEA,
    ADD COLUMN thumbnail_at TIMESTAMPTZ;

CREATE TABLE proctor_videos (
    id          BIGSERIAL PRIMARY KEY,
    session_id  BIGINT NOT NULL REFERENCES proctor_sessions (id) ON DELETE CASCADE,
    contest_id  BIGINT NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
    user_id     BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    started_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_at    TIMESTAMPTZ,
    duration_ms BIGINT NOT NULL DEFAULT 0,
    bytes       BIGINT NOT NULL DEFAULT 0,
    width       INT NOT NULL DEFAULT 0,
    height      INT NOT NULL DEFAULT 0,
    mime        TEXT NOT NULL DEFAULT '',
    path        TEXT NOT NULL DEFAULT '',
    processed   BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE INDEX proctor_videos_session_idx ON proctor_videos (session_id, id DESC);
CREATE INDEX proctor_videos_contest_idx ON proctor_videos (contest_id, id DESC);
