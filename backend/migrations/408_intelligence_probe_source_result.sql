-- Link workflow diagnostics to the exact result selected for public artwork.
-- Independent and historical observations have no reliable result identity.
-- Probe history can outlive the source result's retention window.
ALTER TABLE intelligence_probe_results
    ADD COLUMN IF NOT EXISTS source_result_id bigint;
