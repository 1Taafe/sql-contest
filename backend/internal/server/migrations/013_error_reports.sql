-- Error reports sent by guests and signed-in users. The optional image is
-- stored in the row so deleting the report also removes its attachment.
CREATE TABLE error_reports (
    id           BIGSERIAL PRIMARY KEY,
    user_id      BIGINT REFERENCES users (id) ON DELETE SET NULL,
    message      TEXT NOT NULL,
    comment      TEXT NOT NULL DEFAULT '',
    page_url     TEXT NOT NULL DEFAULT '',
    image        BYTEA,
    image_mime   TEXT NOT NULL DEFAULT '',
    image_bytes  INT NOT NULL DEFAULT 0,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at  TIMESTAMPTZ
);
CREATE INDEX error_reports_created_idx ON error_reports (created_at DESC, id DESC);
CREATE INDEX error_reports_resolved_idx ON error_reports (resolved_at) WHERE resolved_at IS NULL;
