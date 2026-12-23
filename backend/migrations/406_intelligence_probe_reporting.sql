-- One probe may be projected to several groups. Only observations with a
-- channel snapshot get an ID. Historical rows have no reliable attribution.
ALTER TABLE intelligence_probe_results
    ADD COLUMN IF NOT EXISTS probe_id uuid,
    ADD COLUMN IF NOT EXISTS channel_tag_id bigint,
    ADD COLUMN IF NOT EXISTS request_count integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS failed_request_count integer NOT NULL DEFAULT 0;
