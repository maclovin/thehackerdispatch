-- +goose Up
ALTER TABLE users DROP COLUMN preferred_sections;

-- +goose Down
ALTER TABLE users ADD COLUMN preferred_sections text[] NOT NULL DEFAULT '{}';
