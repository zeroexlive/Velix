-- Velix: customer-facing 10-digit UID.
-- Customers see/share public_uid (exactly 10 digits, first non-zero).
-- The internal vx_ uid remains the ledger/custody principal key
-- (append-only records reference it) and is never accepted as
-- customer input. New public UIDs are crypto-random with insert-time
-- collision retry in the auth service.
-- Backfill for existing customers is deterministic and collision-free:
-- a legacy 8-digit uid maps to '10' || uid; any other existing row
-- (vx_ internal id) gets 1000000000 + row_number ordered by
-- (created_at, id), i.e. 1000000001, 1000000002, ... in signup order.
BEGIN;

ALTER TABLE customer_users ADD COLUMN IF NOT EXISTS public_uid text;

WITH numbered AS (
    SELECT id,
           row_number() OVER (ORDER BY created_at, id) AS rn
    FROM customer_users
    WHERE public_uid IS NULL
)
UPDATE customer_users c
SET public_uid = CASE
        WHEN c.uid ~ '^[0-9]{8}$' THEN '10' || c.uid
        ELSE (1000000000 + n.rn)::text
    END
FROM numbered n
WHERE c.id = n.id;

ALTER TABLE customer_users
    ALTER COLUMN public_uid SET NOT NULL,
    ADD CONSTRAINT customer_users_public_uid_key UNIQUE (public_uid),
    ADD CONSTRAINT customer_users_public_uid_format
        CHECK (public_uid ~ '^[1-9][0-9]{9}$');

COMMIT;
