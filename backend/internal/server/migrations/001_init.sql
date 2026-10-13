CREATE TABLE users (
    id                BIGSERIAL PRIMARY KEY,
    email             TEXT NOT NULL UNIQUE,
    password_hash     TEXT NOT NULL,
    role              TEXT NOT NULL CHECK (role IN ('participant', 'observer', 'admin')),
    last_name         TEXT NOT NULL DEFAULT '',
    first_name        TEXT NOT NULL DEFAULT '',
    middle_name       TEXT NOT NULL DEFAULT '',
    course            INT,
    study_group       TEXT NOT NULL DEFAULT '',
    is_active         BOOLEAN NOT NULL DEFAULT TRUE,
    email_verified_at TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    token_hash BYTEA PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

CREATE TABLE invites (
    id         BIGSERIAL PRIMARY KEY,
    code       TEXT NOT NULL UNIQUE,
    role       TEXT NOT NULL CHECK (role IN ('observer', 'admin')),
    created_by BIGINT REFERENCES users (id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    used_by    BIGINT REFERENCES users (id) ON DELETE SET NULL,
    used_at    TIMESTAMPTZ
);

-- One-time tokens sent by e-mail (registration / login confirmation).
CREATE TABLE email_tokens (
    token_hash BYTEA PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    purpose    TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ
);

CREATE TABLE db_schemas (
    id              BIGSERIAL PRIMARY KEY,
    name            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    diagram_type    TEXT NOT NULL DEFAULT 'none' CHECK (diagram_type IN ('none', 'image', 'mermaid')),
    diagram_mermaid TEXT NOT NULL DEFAULT '',
    diagram_image   BYTEA,
    diagram_mime    TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE db_schema_deployments (
    schema_id   BIGINT NOT NULL REFERENCES db_schemas (id) ON DELETE CASCADE,
    dbms        TEXT NOT NULL,
    script      TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'pending',
    error       TEXT NOT NULL DEFAULT '',
    deployed_at TIMESTAMPTZ,
    PRIMARY KEY (schema_id, dbms)
);

CREATE TABLE contests (
    id           BIGSERIAL PRIMARY KEY,
    title        TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    schema_id    BIGINT REFERENCES db_schemas (id) ON DELETE RESTRICT,
    starts_at    TIMESTAMPTZ NOT NULL,
    ends_at      TIMESTAMPTZ NOT NULL,
    is_published BOOLEAN NOT NULL DEFAULT FALSE,
    created_by   BIGINT REFERENCES users (id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at)
);

CREATE TABLE tasks (
    id            BIGSERIAL PRIMARY KEY,
    contest_id    BIGINT NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
    position      INT NOT NULL DEFAULT 0,
    title         TEXT NOT NULL,
    statement     TEXT NOT NULL DEFAULT '',
    points        INT NOT NULL CHECK (points >= 0),
    kind          TEXT NOT NULL CHECK (kind IN ('sql', 'text')),
    order_matters BOOLEAN NOT NULL DEFAULT FALSE,
    solutions     JSONB NOT NULL DEFAULT '{}',
    expected      JSONB NOT NULL DEFAULT '{}',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX tasks_contest_idx ON tasks (contest_id, position);

CREATE TABLE submissions (
    id          BIGSERIAL PRIMARY KEY,
    contest_id  BIGINT NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
    task_id     BIGINT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    user_id     BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    dbms        TEXT NOT NULL DEFAULT '',
    answer      TEXT NOT NULL,
    status      TEXT NOT NULL CHECK (status IN ('accepted', 'wrong', 'error', 'pending')),
    score       INT NOT NULL DEFAULT 0,
    error       TEXT NOT NULL DEFAULT '',
    result      JSONB,
    duration_ms INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX submissions_contest_idx ON submissions (contest_id, id DESC);
CREATE INDEX submissions_task_user_idx ON submissions (task_id, user_id, id DESC);

-- Best automatic score of a participant for a task plus an optional manual
-- override set by an administrator or observer.
CREATE TABLE results (
    contest_id   BIGINT NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
    user_id      BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    task_id      BIGINT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    auto_score   INT NOT NULL DEFAULT 0,
    manual_score INT,
    comment      TEXT NOT NULL DEFAULT '',
    graded_by    BIGINT REFERENCES users (id) ON DELETE SET NULL,
    graded_at    TIMESTAMPTZ,
    achieved_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (contest_id, user_id, task_id)
);
