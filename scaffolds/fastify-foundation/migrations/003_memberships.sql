-- Role administration belongs to a separate privileged application or migration
-- authority. The request runtime receives SELECT only, never membership writes.
CREATE TABLE foundation_roles (
 tenant_id uuid NOT NULL,
 role_id text NOT NULL CHECK (role_id ~ '^[a-z][a-z0-9_-]{0,63}$'),
 PRIMARY KEY(tenant_id,role_id)
);
CREATE TABLE foundation_role_permissions (
 tenant_id uuid NOT NULL,
 role_id text NOT NULL,
 permission text NOT NULL CHECK (permission ~ '^[a-z][a-z0-9_-]{0,63}:[a-z][a-z0-9_-]{0,63}$'),
 PRIMARY KEY(tenant_id,role_id,permission),
 FOREIGN KEY(tenant_id,role_id) REFERENCES foundation_roles(tenant_id,role_id)
);
CREATE TABLE foundation_memberships (
 tenant_id uuid NOT NULL,
 issuer text NOT NULL CHECK(length(issuer) BETWEEN 1 AND 512),
 subject text NOT NULL CHECK(length(subject) BETWEEN 1 AND 512),
 role_id text NOT NULL,
 active boolean NOT NULL DEFAULT false,
 PRIMARY KEY(tenant_id,issuer,subject),
 FOREIGN KEY(tenant_id,role_id) REFERENCES foundation_roles(tenant_id,role_id)
);
ALTER TABLE foundation_roles ENABLE ROW LEVEL SECURITY;
ALTER TABLE foundation_roles FORCE ROW LEVEL SECURITY;
ALTER TABLE foundation_role_permissions ENABLE ROW LEVEL SECURITY;
ALTER TABLE foundation_role_permissions FORCE ROW LEVEL SECURITY;
ALTER TABLE foundation_memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE foundation_memberships FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_roles ON foundation_roles USING (tenant_id=NULLIF(current_setting('foundation.tenant_id',true),'')::uuid);
CREATE POLICY tenant_role_permissions ON foundation_role_permissions USING (tenant_id=NULLIF(current_setting('foundation.tenant_id',true),'')::uuid);
CREATE POLICY tenant_memberships ON foundation_memberships USING (tenant_id=NULLIF(current_setting('foundation.tenant_id',true),'')::uuid);
