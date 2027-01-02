-- +goose Up
-- +goose StatementBegin
ALTER TABLE matchups
    ADD COLUMN IF NOT EXISTS starters_points jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS players_points jsonb NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE rosters
    ADD COLUMN IF NOT EXISTS points numeric(12,2);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE rosters
    DROP COLUMN IF EXISTS points;

ALTER TABLE matchups
    DROP COLUMN IF EXISTS players_points,
    DROP COLUMN IF EXISTS starters_points;
-- +goose StatementEnd
