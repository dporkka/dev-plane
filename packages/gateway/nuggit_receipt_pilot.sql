-- Disposable pilot only. No Goose migration number or production installation.
CREATE SCHEMA nuggit_pilot;
CREATE TABLE nuggit_pilot.bindings (
  instance text NOT NULL CHECK (instance <> ''),
  repository text NOT NULL CHECK (repository <> ''),
  tenant text NOT NULL CHECK (tenant <> ''),
  PRIMARY KEY (instance, repository),
  UNIQUE (instance, repository, tenant)
);
CREATE TABLE nuggit_pilot.receipts (
  instance text NOT NULL,
  repository text NOT NULL,
  tenant text NOT NULL,
  sequence numeric(20,0) NOT NULL CHECK (sequence BETWEEN 1 AND 18446744073709551615),
  ref text NOT NULL CHECK (ref <> ''),
  payload jsonb NOT NULL,
  received_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (instance, repository, sequence, ref),
  FOREIGN KEY (instance, repository, tenant)
    REFERENCES nuggit_pilot.bindings (instance, repository, tenant)
);
