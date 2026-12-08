-- V21 (Worker B): event-join participation records and leader
-- earnings-claim records. No fixtures are seeded; claims stay
-- pending_review (no payout path) and joins record participation
-- only (no rewards granted).
BEGIN;

ALTER TABLE coverage_records DROP CONSTRAINT IF EXISTS coverage_records_kind_check;
ALTER TABLE coverage_records ADD CONSTRAINT coverage_records_kind_check
  CHECK (kind IN
    ('kb_article','incident','blacklist','verification_case',
     'closure_request','sla_policy','ticket_attachment','risk_policy',
     'internal_transfer','public_inquiry','product_feedback',
     'listing_application','event','event_join','job','verified_channel',
     'download_release'));

ALTER TABLE strategy_records DROP CONSTRAINT IF EXISTS strategy_records_kind_check;
ALTER TABLE strategy_records ADD CONSTRAINT strategy_records_kind_check
  CHECK (kind IN
    ('mm_program','copy_leader','copy_subscription','copy_execution',
     'dca_plan','dca_run','strategy_halt','leader_earnings_claim'));

COMMIT;
