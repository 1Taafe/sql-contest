-- Accounts created before this release did not have e-mail confirmation
-- enabled. Mark them verified so enabling EMAIL_VERIFICATION does not lock
-- out existing participants, administrators and observers.
UPDATE users SET email_verified_at = now() WHERE email_verified_at IS NULL;
