-- A participant can finish a contest early: tasks and the schema close
-- immediately, screen sharing stops quietly without a proctor alert, and the
-- decision is irreversible for the rest of the contest.
CREATE TABLE contest_finishes (
    contest_id  BIGINT NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
    user_id     BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    finished_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (contest_id, user_id)
);
CREATE INDEX contest_finishes_user_idx ON contest_finishes (user_id, finished_at DESC);
