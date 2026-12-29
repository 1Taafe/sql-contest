-- Indexes for faster filtered admin lists and result lookups.
CREATE INDEX submissions_contest_task_idx ON submissions (contest_id, task_id, id DESC);
CREATE INDEX submissions_contest_user_idx ON submissions (contest_id, user_id, id DESC);
CREATE INDEX results_task_user_idx ON results (task_id, user_id);
CREATE INDEX proctor_sessions_contest_started_idx ON proctor_sessions (contest_id, started_at DESC, id DESC);
CREATE INDEX users_role_name_idx ON users (role, last_name, first_name, id);
