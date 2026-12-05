-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS factory_specification_reviews (
    id UUID PRIMARY KEY,
    draft_id UUID NOT NULL REFERENCES factory_specification_drafts(id),
    actor_id UUID NOT NULL REFERENCES users(id),
    specification_sha256 TEXT NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approve','revoke')),
    approval_id UUID REFERENCES factory_specification_reviews(id),
    max_spend_microusd BIGINT NOT NULL DEFAULT 0 CHECK (max_spend_microusd = 0),
    created_at TEXT NOT NULL,
    UNIQUE (draft_id, decision),
    CHECK ((decision = 'approve' AND approval_id IS NULL) OR (decision = 'revoke' AND approval_id IS NOT NULL))
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS factory_specification_reviews;
-- +goose StatementEnd
