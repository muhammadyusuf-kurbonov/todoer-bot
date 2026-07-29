-- +goose Up
ALTER TABLE tasks ADD COLUMN delay_count INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE tasks DROP COLUMN delay_count;
