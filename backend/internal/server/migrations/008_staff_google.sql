-- Staff accounts may have no e-mail (the column is nullable and unique
-- constraints allow several NULLs). A Google identity can be linked to such
-- an account and used to sign in instead.
ALTER TABLE users
    ALTER COLUMN email DROP NOT NULL;
