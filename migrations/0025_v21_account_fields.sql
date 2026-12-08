-- V21: profile timezone + API-key expiry (account fields).
-- customer_users/staff_users are the auth account tables (see 0001).
ALTER TABLE customer_users ADD COLUMN IF NOT EXISTS timezone TEXT NOT NULL DEFAULT '';
ALTER TABLE staff_users ADD COLUMN IF NOT EXISTS timezone TEXT NOT NULL DEFAULT '';
ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ NULL;
