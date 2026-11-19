-- Control works (exams): contests whose tasks may also be scripts, which
-- change data and create functions, procedures, triggers and the like.
-- max_attempts limits the submissions of a participant per task.
ALTER TABLE contests
    ADD COLUMN kind TEXT NOT NULL DEFAULT 'olympiad' CHECK (kind IN ('olympiad', 'exam')),
    ADD COLUMN max_attempts INT CHECK (max_attempts BETWEEN 1 AND 1000);

-- A script task runs the answer on a clean copy of the schema, then the check
-- script of the DBMS (checks); expected holds the results of the check after
-- the reference script (solutions). Without a check script the task is graded
-- by hand.
ALTER TABLE tasks DROP CONSTRAINT IF EXISTS tasks_kind_check;
ALTER TABLE tasks
    ADD CONSTRAINT tasks_kind_check CHECK (kind IN ('sql', 'script', 'text')),
    ADD COLUMN checks JSONB NOT NULL DEFAULT '{}';
