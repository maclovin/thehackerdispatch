-- +goose Up
CREATE INDEX raw_items_story ON raw_items (story_id);
CREATE INDEX story_links_url ON story_links (url);

-- +goose Down
DROP INDEX story_links_url;
DROP INDEX raw_items_story;
