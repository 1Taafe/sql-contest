-- Variant-based exams (control works): a contest may have several variants,
-- each with its own full set of tasks. A participant is assigned one variant
-- manually by an administrator or evenly at random on first opening the tasks.
ALTER TABLE contests
    ADD COLUMN variants_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CONSTRAINT contests_variants_exam_check CHECK (NOT variants_enabled OR kind = 'exam');

CREATE TABLE exam_variants (
    id         BIGSERIAL PRIMARY KEY,
    contest_id BIGINT NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
    title      TEXT NOT NULL,
    position   INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (contest_id, title)
);
CREATE INDEX exam_variants_contest_idx ON exam_variants (contest_id, position, id);

ALTER TABLE tasks
    ADD COLUMN variant_id BIGINT REFERENCES exam_variants (id) ON DELETE CASCADE;
CREATE INDEX tasks_variant_idx ON tasks (variant_id, position);

-- The variant assigned to a participant in an exam. An absent record means
-- the variant will be chosen at random (evenly across the variants) on the
-- first opening of the tasks page.
CREATE TABLE exam_assignments (
    contest_id  BIGINT NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
    user_id     BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    variant_id  BIGINT NOT NULL REFERENCES exam_variants (id) ON DELETE CASCADE,
    assigned_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (contest_id, user_id)
);
CREATE INDEX exam_assignments_variant_idx ON exam_assignments (variant_id);
