-- Generic reference store; real domain-specific relational models may replace it.
-- Migration and runtime roles must remain separate.
CREATE TABLE foundation_records (
  tenant_id uuid NOT NULL,
  resource_id text NOT NULL CHECK (resource_id ~ '^[a-z][a-z0-9_-]{0,63}$'),
  id uuid NOT NULL,
  revision integer NOT NULL DEFAULT 1 CHECK (revision BETWEEN 1 AND 2147483646),
  data jsonb NOT NULL CHECK (jsonb_typeof(data) = 'object'),
  PRIMARY KEY (tenant_id, resource_id, id)
);
ALTER TABLE foundation_records ENABLE ROW LEVEL SECURITY;
ALTER TABLE foundation_records FORCE ROW LEVEL SECURITY;
CREATE POLICY foundation_records_tenant ON foundation_records
 USING (tenant_id = NULLIF(current_setting('foundation.tenant_id', true), '')::uuid)
 WITH CHECK (tenant_id = NULLIF(current_setting('foundation.tenant_id', true), '')::uuid);
