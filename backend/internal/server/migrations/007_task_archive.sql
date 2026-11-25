-- The archive of tasks: a bank every task of every olympiad and control work
-- is kept in, to reuse the tasks in another contest. A record outlives the
-- contest and the task it came from; tasks.archive_id points to the record
-- with the current content of a task (null once the record is deleted).
-- Reference results are not kept: they are computed on the schema of the
-- contest a task is added to.
CREATE TABLE task_archive (
    id            BIGSERIAL PRIMARY KEY,
    title         TEXT NOT NULL,
    statement     TEXT NOT NULL DEFAULT '',
    points        INT NOT NULL CHECK (points >= 0),
    kind          TEXT NOT NULL CHECK (kind IN ('sql', 'script', 'text')),
    order_matters BOOLEAN NOT NULL DEFAULT FALSE,
    solutions     JSONB NOT NULL DEFAULT '{}',
    checks        JSONB NOT NULL DEFAULT '{}',
    contest_title TEXT NOT NULL DEFAULT '',
    contest_kind  TEXT NOT NULL DEFAULT 'olympiad' CHECK (contest_kind IN ('olympiad', 'exam')),
    schema_id     BIGINT REFERENCES db_schemas (id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE tasks
    ADD COLUMN archive_id BIGINT REFERENCES task_archive (id) ON DELETE SET NULL;
CREATE INDEX tasks_archive_idx ON tasks (archive_id);

-- The tasks that exist get their records; a record takes the id of its task.
INSERT INTO task_archive (id, title, statement, points, kind, order_matters, solutions, checks, contest_title, contest_kind, schema_id, created_at)
SELECT t.id, t.title, t.statement, t.points, t.kind, t.order_matters, t.solutions, t.checks, c.title, c.kind, c.schema_id, t.created_at
FROM tasks t JOIN contests c ON c.id = t.contest_id;
UPDATE tasks SET archive_id = id;
SELECT setval('task_archive_id_seq', (SELECT COALESCE(max(id), 0) FROM task_archive) + 1, false);
