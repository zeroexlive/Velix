-- Public-site tranche: intake (inquiry/feedback/listing) and CMS records
-- (events/jobs/verified channels/download releases) in coverage_records.
-- Nothing seeded; channels/downloads publish only after maker-checker
-- review; launch gates remain BLOCKED, production refused in code.
BEGIN;
ALTER TABLE coverage_records DROP CONSTRAINT IF EXISTS coverage_records_kind_check;
ALTER TABLE coverage_records ADD CONSTRAINT coverage_records_kind_check
  CHECK (kind IN
    ('kb_article','incident','blacklist','verification_case',
     'closure_request','sla_policy','ticket_attachment','risk_policy',
     'internal_transfer','public_inquiry','product_feedback',
     'listing_application','event','job','verified_channel',
     'download_release'));
COMMIT;
