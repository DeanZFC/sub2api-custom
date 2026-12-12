-- Retired account flags must not block fixed IPv6 routes. Preserve the native
-- client, ownership and drain checks, and leave historical account data intact.
CREATE OR REPLACE FUNCTION guard_openai_ipv6_account() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE managed BIGINT; owner_id BIGINT; parent_proxy BIGINT; parent_fallback BIGINT;
BEGIN
    IF TG_OP='INSERT' AND NEW.parent_account_id IS NOT NULL THEN
        -- Serialize shadow creation with lifecycle changes on its parent. Read
        -- the current route after the lock, never a caller's stale snapshot.
        SELECT proxy_id,proxy_fallback_origin_id INTO parent_proxy,parent_fallback
        FROM accounts WHERE id=NEW.parent_account_id FOR UPDATE;
        NEW.proxy_id := parent_proxy;
        NEW.proxy_fallback_origin_id := parent_fallback;
        NEW.extra := COALESCE(NEW.extra,'{}'::jsonb)-'openai_ipv6_bound';
    END IF;
    owner_id := COALESCE(NEW.parent_account_id, NEW.id);
    IF EXISTS(SELECT 1 FROM openai_ipv6_bindings WHERE managed_proxy_id=NEW.proxy_id AND account_id<>owner_id) THEN
        RAISE EXCEPTION 'A managed IPv6 proxy belongs to one account family';
    END IF;
    SELECT managed_proxy_id INTO managed FROM openai_ipv6_bindings WHERE account_id=owner_id;
    IF managed IS NOT NULL THEN
        IF TG_OP='INSERT' THEN
            NEW.proxy_id := managed;
            NEW.extra := COALESCE(NEW.extra,'{}'::jsonb) || '{"openai_ipv6_bound":true}'::jsonb;
            IF NOT EXISTS(SELECT 1 FROM openai_ipv6_bindings WHERE account_id=owner_id AND status='ready') THEN NEW.status := 'inactive'; END IF;
        ELSIF NEW.proxy_id IS DISTINCT FROM managed
            OR NEW.deleted_at IS NOT NULL OR NEW.platform <> 'openai' OR NEW.type <> 'oauth'
            OR NEW.parent_account_id IS DISTINCT FROM OLD.parent_account_id
            OR NEW.proxy_fallback_origin_id IS NOT NULL
            OR NEW.extra->>'openai_ipv6_bound' IS DISTINCT FROM 'true'
            OR NEW.extra->>'openai_vm_bound'='true'
            OR (NEW.status='active' AND NOT EXISTS(SELECT 1 FROM openai_ipv6_bindings WHERE account_id=owner_id AND status='ready')) THEN
            RAISE EXCEPTION 'Detach the fixed IPv6 binding before changing or deleting its account route';
        END IF;
    ELSIF TG_OP='UPDATE' AND OLD.parent_account_id IS DISTINCT FROM NEW.parent_account_id
        AND EXISTS(SELECT 1 FROM openai_ipv6_bindings WHERE account_id=COALESCE(OLD.parent_account_id,OLD.id)) THEN
        RAISE EXCEPTION 'Detach the fixed IPv6 binding before changing account ownership';
    END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION ovh_ipv6_claim() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE lease ovh_ipv6_leases%ROWTYPE; previous ovh_ipv6_leases%ROWTYPE; owner BIGINT; route_changed BOOLEAN;
BEGIN
 owner:=COALESCE(NEW.parent_account_id,NEW.id);
 route_changed:=TG_OP='UPDATE' AND (NEW.proxy_id IS DISTINCT FROM OLD.proxy_id OR NEW.deleted_at IS DISTINCT FROM OLD.deleted_at OR NEW.parent_account_id IS DISTINCT FROM OLD.parent_account_id);
 IF TG_OP='UPDATE' THEN
  SELECT * INTO previous FROM ovh_ipv6_leases WHERE proxy_id=OLD.proxy_id;
  IF previous.proxy_id IS NOT NULL AND route_changed THEN
   IF OLD.status NOT IN ('disabled','inactive') OR NEW.status NOT IN ('disabled','inactive') OR
    EXISTS(SELECT 1 FROM accounts WHERE (id=COALESCE(OLD.parent_account_id,OLD.id) OR parent_account_id=COALESCE(OLD.parent_account_id,OLD.id)) AND deleted_at IS NULL AND status NOT IN ('disabled','inactive')) THEN
    RAISE EXCEPTION 'Disable the whole account family and drain requests before changing fixed IPv6';
   END IF;
   IF NEW.parent_account_id IS DISTINCT FROM OLD.parent_account_id THEN RAISE EXCEPTION 'Managed IPv6 account ownership cannot change'; END IF;
   -- Release the uniqueness slot in the same transaction before claiming a replacement.
   IF OLD.parent_account_id IS NULL THEN
    UPDATE ovh_ipv6_leases SET state='retiring',confirmed=FALSE,next_attempt_at=NOW() WHERE proxy_id=OLD.proxy_id AND owner_account_id=OLD.id;
   END IF;
  END IF;
 END IF;
 -- Markers are derived from leases, never trusted from API JSON or stale snapshots.
 IF jsonb_typeof(NEW.extra)='object' THEN NEW.extra:=NEW.extra-'ovh_ipv6_bound'; END IF;
 IF NEW.deleted_at IS NOT NULL OR NEW.proxy_id IS NULL THEN RETURN NEW; END IF;
 SELECT * INTO lease FROM ovh_ipv6_leases WHERE proxy_id=NEW.proxy_id FOR UPDATE;
 IF NOT FOUND THEN
  IF EXISTS(SELECT 1 FROM proxies WHERE id=NEW.proxy_id AND username LIKE 'ovh6\_%' ESCAPE '\') THEN RAISE EXCEPTION 'Managed IPv6 credentials require an authoritative lease'; END IF;
  RETURN NEW;
 END IF;
 IF NEW.platform<>'openai' OR NEW.type<>'oauth' OR
  lower(trim(NEW.credentials->>'auth_mode'))='agentidentity' OR NEW.credentials->>'client_id'='app_fnr0pYvVwwFDocDumLG3H2Bp' OR
  NEW.extra->>'openai_vm_bound'='true' OR NEW.extra->>'openai_vm_retired'='true' OR
  EXISTS(SELECT 1 FROM openai_ipv6_bindings WHERE account_id=owner) THEN
  RAISE EXCEPTION 'OVH IPv6 requires a native OpenAI OAuth family without another managed route';
 END IF;
 IF lease.owner_moderation_key IS NOT NULL OR lease.state NOT IN ('reserved','bound') OR
   (lease.owner_account_id IS NOT NULL AND lease.owner_account_id<>owner) OR
   NOT EXISTS(SELECT 1 FROM proxies WHERE id=NEW.proxy_id AND deleted_at IS NULL AND status='active') THEN
  RAISE EXCEPTION 'OVH IPv6 is owned by another account/key or permanently retired';
 END IF;
 IF TG_OP='UPDATE' AND route_changed AND (OLD.status NOT IN ('disabled','inactive') OR NEW.status NOT IN ('disabled','inactive') OR
  EXISTS(SELECT 1 FROM accounts WHERE parent_account_id=owner AND deleted_at IS NULL AND status NOT IN ('disabled','inactive'))) THEN
  RAISE EXCEPTION 'Disable the whole account family before binding fixed IPv6';
 END IF;
 IF NEW.parent_account_id IS NOT NULL AND (lease.owner_account_id IS NULL OR NOT EXISTS(SELECT 1 FROM accounts WHERE id=owner AND proxy_id=NEW.proxy_id AND deleted_at IS NULL)) THEN
  RAISE EXCEPTION 'OVH IPv6 must first be assigned to the parent account';
 END IF;
 IF NEW.proxy_fallback_origin_id IS NOT NULL THEN RAISE EXCEPTION 'Managed IPv6 cannot use fallback routes'; END IF;
 UPDATE ovh_ipv6_leases SET owner_account_id=owner,state='bound' WHERE proxy_id=NEW.proxy_id;
 IF jsonb_typeof(NEW.extra) IS DISTINCT FROM 'object' THEN NEW.extra:='{}'::jsonb; END IF;
 NEW.extra:=NEW.extra||'{"ovh_ipv6_bound":true}'::jsonb;
 RETURN NEW;
END $$;
