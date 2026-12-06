\set ON_ERROR_STOP on
DO $$ BEGIN
 IF current_database() <> 'factory_repair_test' THEN RAISE EXCEPTION 'not disposable repair fixture'; END IF;
END $$;
CREATE SCHEMA repair_qualification;
CREATE TABLE repair_qualification.claims (
 tenant text NOT NULL, repository text NOT NULL, work_item text NOT NULL,
 head_sha text NOT NULL, generation bigint NOT NULL, holder text NOT NULL,
 deadline timestamptz NOT NULL, active boolean NOT NULL,
 PRIMARY KEY (tenant, repository, work_item)
);
INSERT INTO repair_qualification.claims VALUES
 ('tenant-a','fixture/repo','work-1',repeat('a',40),1,'holder-a',clock_timestamp()+interval '30 minutes',true),
 ('tenant-b','fixture/repo','work-1',repeat('a',40),1,'holder-b',clock_timestamp()+interval '30 minutes',true),
 ('tenant-a','fixture/repo','work-expired',repeat('a',40),1,'holder-a',clock_timestamp()-interval '1 second',true),
 ('tenant-a','fixture/repo','work-inactive',repeat('a',40),1,'holder-a',clock_timestamp()+interval '30 minutes',false);
