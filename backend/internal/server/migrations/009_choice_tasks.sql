-- Choice questions: a statement with answer options, one or several of which
-- are correct. options is a JSON array of {"text": ..., "correct": bool};
-- multiple tells whether a participant may pick several options.
ALTER TABLE tasks DROP CONSTRAINT IF EXISTS tasks_kind_check;
ALTER TABLE tasks
    ADD CONSTRAINT tasks_kind_check CHECK (kind IN ('sql', 'script', 'text', 'choice')),
    ADD COLUMN options JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN multiple BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE task_archive DROP CONSTRAINT IF EXISTS task_archive_kind_check;
ALTER TABLE task_archive
    ADD CONSTRAINT task_archive_kind_check CHECK (kind IN ('sql', 'script', 'text', 'choice')),
    ADD COLUMN options JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN multiple BOOLEAN NOT NULL DEFAULT FALSE;
