-- +goose Up
-- One live token per email (lowercased). Only the sha256 of the token is kept.
CREATE TABLE password_reset_tokens (
    email      text PRIMARY KEY,
    token_hash bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE password_reset_tokens;
