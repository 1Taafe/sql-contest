-- History of changes made by administrators to user accounts. One row is one
-- save; changes holds [{"field", "old", "new"}] for every field that changed.
CREATE TABLE user_changes (
    id         BIGSERIAL PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    changed_by BIGINT REFERENCES users (id) ON DELETE SET NULL,
    changed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    changes    JSONB NOT NULL,
    comment    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX user_changes_user_idx ON user_changes (user_id, id DESC);
