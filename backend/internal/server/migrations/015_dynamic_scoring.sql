-- Dynamic scoring: correct auto-checked solutions cost more when solved first.
-- dynamic_rates holds percentages for the 1st, 2nd, 3rd and all later solvers.
ALTER TABLE contests
    ADD COLUMN dynamic_scoring BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN dynamic_rates JSONB NOT NULL DEFAULT '[100, 80, 60, 50]'::jsonb,
    ADD CONSTRAINT contests_dynamic_rates_check CHECK (jsonb_typeof(dynamic_rates) = 'array');
