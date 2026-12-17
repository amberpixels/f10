-- +goose Up
-- The address the tracker's API takes for a task, beside the url a person
-- opens; empty where the driver gives none.
ALTER TABLE task_refs ADD COLUMN api_url TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE task_refs DROP COLUMN api_url;
