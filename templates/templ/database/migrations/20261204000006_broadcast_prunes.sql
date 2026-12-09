-- +goose Up
-- Per-channel prune watermarks: max_id is the highest broadcast id
-- broadcasts:prune has deleted on channel. A replay cursor below it on a
-- requested channel missed messages and gets a reset.
CREATE TABLE broadcast_prunes (
    channel text PRIMARY KEY,
    max_id  bigint NOT NULL
);

-- +goose Down
DROP TABLE broadcast_prunes;
