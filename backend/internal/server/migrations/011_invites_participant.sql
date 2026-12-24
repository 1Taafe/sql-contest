-- Invite codes may also create participant accounts, so registration can be
-- closed to self-service while an administrator hands out one-time codes.
ALTER TABLE invites DROP CONSTRAINT IF EXISTS invites_role_check;
ALTER TABLE invites ADD CONSTRAINT invites_role_check CHECK (role IN ('participant', 'observer', 'admin'));
