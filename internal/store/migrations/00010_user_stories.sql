-- +goose Up
ALTER TABLE users ADD COLUMN can_post boolean NOT NULL DEFAULT false;
ALTER TABLE stories ADD COLUMN submitted_by bigint REFERENCES users (id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE stories DROP COLUMN submitted_by;
ALTER TABLE users DROP COLUMN can_post;
