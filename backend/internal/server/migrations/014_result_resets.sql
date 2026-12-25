-- Staff can zero all results of a participant in a contest, ending their
-- participation there, and leave a message the participant sees on the
-- contest page. An existing row blocks the participant in that contest.
CREATE TABLE result_resets (
    id          BIGSERIAL PRIMARY KEY,
    contest_id  BIGINT NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
    user_id     BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    message     TEXT NOT NULL,
    created_by  BIGINT REFERENCES users (id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX result_resets_contest_user_idx ON result_resets (contest_id, user_id, id DESC);
