-- Velix V19: announcement category.
--
-- Announcements had no category field (neither list nor detail served
-- one), so the public list showed a dash and the V18 detail view could
-- not show one without inventing data. This migration adds the column
-- with the pack vocabulary (PAGE-SPEC.md announcement-detail:
-- "listing, delisting, maintenance and policy updates"; announcements
-- list: "listings, maintenance and policy notices"). "general" is the
-- V19 default for rows created without a category and for all pre-V19
-- rows, which had no category; it is the uncategorized fallback, not
-- a pack label. No rows are seeded or moved here.
BEGIN;

ALTER TABLE announcements ADD COLUMN category text NOT NULL DEFAULT 'general'
    CHECK (category IN ('listing', 'delisting', 'maintenance', 'policy', 'general'));

COMMIT;
