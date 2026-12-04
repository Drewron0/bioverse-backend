-- +goose Up
-- Mangrove and tree adoptions have no per-seedling row: the app shows one
-- "unit" per paid donation. Link milestone photos to that donation so field
-- media can reach the donor's timeline, the same way coral_fragment_id does
-- for corals. A photo belongs to at most one unit.
ALTER TABLE media_evidences
    ADD COLUMN IF NOT EXISTS donation_id UUID REFERENCES donations(id) ON DELETE SET NULL;

ALTER TABLE media_evidences
    ADD CONSTRAINT chk_media_evidence_single_unit
    CHECK (coral_fragment_id IS NULL OR donation_id IS NULL);

CREATE INDEX IF NOT EXISTS idx_media_evidences_fragment
    ON media_evidences (coral_fragment_id) WHERE coral_fragment_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_media_evidences_donation
    ON media_evidences (donation_id) WHERE donation_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_media_evidences_donation;
DROP INDEX IF EXISTS idx_media_evidences_fragment;
ALTER TABLE media_evidences DROP CONSTRAINT IF EXISTS chk_media_evidence_single_unit;
ALTER TABLE media_evidences DROP COLUMN IF EXISTS donation_id;
