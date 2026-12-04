-- +goose Up
-- scs handles remember-me, so remember_token goes. session_version is copied
-- into the session at login; bumping it logs out every other session.
ALTER TABLE users ADD COLUMN session_version int NOT NULL DEFAULT 0, DROP COLUMN remember_token;
ALTER TABLE users DROP CONSTRAINT users_email_key;
CREATE UNIQUE INDEX users_email_lower_key ON users (lower(email));

-- +goose Down
DROP INDEX users_email_lower_key;
ALTER TABLE users ADD CONSTRAINT users_email_key UNIQUE (email);
ALTER TABLE users ADD COLUMN remember_token TEXT, DROP COLUMN session_version;
