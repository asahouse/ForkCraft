-- SPEC-02 Batch 1: add password hash for email/password authentication.
-- Existing users created without a password keep NULL and cannot log in by password.

ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash VARCHAR(255);
