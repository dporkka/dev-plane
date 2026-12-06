-- Optional module; install PostGIS via a reviewed privileged migration role.
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE TABLE foundation_points (
 tenant_id uuid NOT NULL,
 id uuid NOT NULL,
 revision integer NOT NULL DEFAULT 1 CHECK(revision BETWEEN 1 AND 2147483646),
 label text NOT NULL CHECK(length(label)<=256),
 point geometry(Point,4326) NOT NULL,
 PRIMARY KEY(tenant_id,id),
 CHECK(NOT ST_IsEmpty(point) AND ST_X(point) BETWEEN -180 AND 180 AND ST_Y(point) BETWEEN -90 AND 90)
);
CREATE INDEX foundation_points_geometry_idx ON foundation_points USING gist(point);
ALTER TABLE foundation_points ENABLE ROW LEVEL SECURITY;
ALTER TABLE foundation_points FORCE ROW LEVEL SECURITY;
CREATE POLICY foundation_points_tenant ON foundation_points
 USING(tenant_id=NULLIF(current_setting('foundation.tenant_id',true),'')::uuid)
 WITH CHECK(tenant_id=NULLIF(current_setting('foundation.tenant_id',true),'')::uuid);
