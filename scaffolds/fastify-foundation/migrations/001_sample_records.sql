-- Generic demonstration only. Run via an authorized migration role, never the
-- application runtime role. Runtime grants are explicitly provisioned separately.
CREATE TABLE sample_records (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tenant_id uuid NOT NULL,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 200)
);
CREATE INDEX sample_records_tenant_id_idx ON sample_records (tenant_id, id);
ALTER TABLE sample_records ENABLE ROW LEVEL SECURITY;
ALTER TABLE sample_records FORCE ROW LEVEL SECURITY;
CREATE POLICY sample_records_tenant ON sample_records
  USING (tenant_id = NULLIF(current_setting('foundation.tenant_id', true), '')::uuid)
  WITH CHECK (tenant_id = NULLIF(current_setting('foundation.tenant_id', true), '')::uuid);
