-- Passkeys (WebAuthn): resident credentials for passwordless sign-in.
-- Existing accounts are not prompted automatically; newly created accounts get
-- the one-time passkey offer after their first sign-in.
ALTER TABLE users
    ADD COLUMN passkey_prompted BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN passkey_user_handle BYTEA UNIQUE;

UPDATE users SET passkey_prompted = TRUE;

CREATE TABLE passkeys (
    id            BIGSERIAL PRIMARY KEY,
    user_id       BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    credential_id BYTEA NOT NULL UNIQUE,
    credential    JSONB NOT NULL,
    name          TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at  TIMESTAMPTZ
);
CREATE INDEX passkeys_user_idx ON passkeys (user_id);
