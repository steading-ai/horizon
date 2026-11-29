-- +goose Up
-- A mutation may say why it was made, as a record transition's reason does.
-- The reason belongs to the revision the mutation wrote, so it is kept on
-- the ChangeSet's entry for that revision.
ALTER TABLE changeset_entries ADD COLUMN reason text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE changeset_entries DROP COLUMN reason;
