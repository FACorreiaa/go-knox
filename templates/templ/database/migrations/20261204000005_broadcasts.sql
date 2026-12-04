-- +goose Up
-- Broadcast messages. Rows are short-lived: broadcasts:prune deletes old ones.
CREATE TABLE broadcasts (
    id         bigserial PRIMARY KEY,
    channel    text NOT NULL,
    event      text NOT NULL,
    data       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX broadcasts_channel_id ON broadcasts (channel, id);

-- +goose Down
DROP TABLE broadcasts;
