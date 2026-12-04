-- Disposable evidence pilot. Not a production migration or a cursor writer.
CREATE TABLE nuggit_pilot.snapshot_candidates (
  instance text NOT NULL,
  repository text NOT NULL,
  tenant text NOT NULL,
  prior_cursor numeric(20,0) NOT NULL CHECK (prior_cursor BETWEEN 0 AND 18446744073709551615),
  retained_from numeric(20,0) NOT NULL CHECK (retained_from BETWEEN 2 AND 18446744073709551615),
  sequence numeric(20,0) NOT NULL CHECK (sequence BETWEEN 1 AND 18446744073709551615),
  digest text NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
  payload jsonb NOT NULL,
  recorded_at timestamptz NOT NULL DEFAULT now(),
  CHECK (prior_cursor < retained_from - 1 AND sequence >= retained_from - 1),
  PRIMARY KEY (instance, repository, tenant, digest),
  UNIQUE (instance, repository, tenant, prior_cursor, sequence),
  FOREIGN KEY (instance,repository,tenant) REFERENCES nuggit_pilot.bindings(instance,repository,tenant)
);
CREATE TABLE nuggit_pilot.baseline_approvals (
  instance text NOT NULL,
  repository text NOT NULL,
  tenant text NOT NULL,
  digest text NOT NULL,
  reason text NOT NULL CHECK (length(btrim(reason)) BETWEEN 1 AND 2048),
  approved_by name NOT NULL DEFAULT current_user,
  approved_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (instance,repository,tenant,digest),
  FOREIGN KEY (instance,repository,tenant,digest)
    REFERENCES nuggit_pilot.snapshot_candidates(instance,repository,tenant,digest)
);
