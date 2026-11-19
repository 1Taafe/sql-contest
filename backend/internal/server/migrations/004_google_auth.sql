-- Sign-in with Google: accounts may have no password, and a Google subject
-- identifier is attached to the user it belongs to.
ALTER TABLE users
    ALTER COLUMN password_hash DROP NOT NULL,
    ADD COLUMN google_id TEXT UNIQUE;
