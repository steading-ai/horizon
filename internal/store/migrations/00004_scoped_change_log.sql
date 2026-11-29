-- +goose Up
-- The change log of a scope: the ChangeSets that concern an area set, or
-- the records in no area, judged as of each; and the ChangeSets carrying
-- contribution tags. Both change-log queries share them, oldest first and
-- newest first, so they are functions rather than text repeated in each.
-- Each is one set the query joins, never a test run per ChangeSet, and
-- their parameters are named by their function, so none is read as a
-- column.

-- The record a resource is about: a record itself, the record a
-- contribution is of, or the outcome an assessment is of.
-- +goose StatementBegin
CREATE FUNCTION record_of(resource_type text, resource_id text) RETURNS text
    LANGUAGE sql STABLE
    AS $$
        SELECT CASE record_of.resource_type
            WHEN 'record' THEN record_of.resource_id
            WHEN 'contribution' THEN (SELECT k.record_id FROM contributions AS k WHERE k.id = record_of.resource_id)
            WHEN 'assessment' THEN (SELECT a.outcome_id FROM assessments AS a WHERE a.id = record_of.resource_id)
        END
    $$;
-- +goose StatementEnd

-- The records ever in a scope: those with any version that was a member
-- of one of its areas, or, for the records in no area, any version that
-- was a member of none. They bound the joins that decide which ChangeSets
-- concern the scope.
-- +goose StatementBegin
CREATE FUNCTION scope_record_ids(unassigned boolean, area_ids text[]) RETURNS SETOF text
    LANGUAGE sql STABLE
    AS $$
        SELECT m.record_id FROM record_memberships AS m
        WHERE NOT scope_record_ids.unassigned AND m.area_id = ANY (scope_record_ids.area_ids)
        UNION
        SELECT rv.record_id FROM record_versions AS rv
        WHERE scope_record_ids.unassigned
          AND NOT EXISTS (SELECT 1 FROM record_memberships AS m WHERE m.record_id = rv.record_id AND m.revision = rv.revision)
    $$;
-- +goose StatementEnd

-- The ChangeSets that concern a scope, judged as of each: those with an
-- entry about an area in it, or a placement on one; or about a record that
-- was in it just after the ChangeSet or just before, so a move out of the
-- scope is in its log too. An entry is about a record directly, or through
-- a contribution or assessment of it, a decision affecting it, a relation
-- with either end on it, or a placement of it.
-- +goose StatementBegin
CREATE FUNCTION changesets_concerning(unassigned boolean, area_ids text[]) RETURNS SETOF bigint
    LANGUAGE sql STABLE
    AS $$
        WITH ever AS (
            SELECT scope_record_ids(changesets_concerning.unassigned, changesets_concerning.area_ids) AS id
        ),
        touched AS (
            SELECT e.seq, e.resource_id AS record_id FROM changeset_entries AS e
            WHERE e.resource_type = 'record' AND e.resource_id IN (SELECT id FROM ever)
            UNION ALL
            SELECT e.seq, k.record_id FROM contributions AS k
            JOIN changeset_entries AS e ON e.resource_type = 'contribution' AND e.resource_id = k.id
            WHERE k.record_id IN (SELECT id FROM ever)
            UNION ALL
            SELECT e.seq, a.outcome_id FROM assessments AS a
            JOIN changeset_entries AS e ON e.resource_type = 'assessment' AND e.resource_id = a.id
            WHERE a.outcome_id IN (SELECT id FROM ever)
            UNION ALL
            SELECT e.seq, d.record_id FROM decision_affected_records AS d
            JOIN changeset_entries AS e ON e.resource_type = 'decision' AND e.resource_id = d.decision_id AND e.revision = d.revision
            WHERE d.record_id IN (SELECT id FROM ever)
            UNION ALL
            SELECT e.seq, x.id FROM relations AS rel
            CROSS JOIN LATERAL unnest(ARRAY[record_of(rel.source_type, rel.source_id), record_of(rel.target_type, rel.target_id)]) AS x(id)
            JOIN changeset_entries AS e ON e.resource_type = 'relation' AND e.resource_id = rel.id
            WHERE x.id IN (SELECT id FROM ever)
            UNION ALL
            SELECT e.seq, p.subject_id FROM placements AS p
            JOIN changeset_entries AS e ON e.resource_type = 'placement' AND e.resource_id = p.id
            WHERE p.subject_id IN (SELECT id FROM ever)
        )
        SELECT t.seq FROM touched AS t
        -- The versions in force just before the ChangeSet or just after: as
        -- a range overlap, so they are found by the record's key alone.
        JOIN record_versions AS rv ON rv.record_id = t.record_id
            AND int8range(rv.valid_from, rv.valid_to) && int8range(t.seq - 1, t.seq, '[]')
        WHERE CASE WHEN changesets_concerning.unassigned
            THEN NOT EXISTS (SELECT 1 FROM record_memberships AS m WHERE m.record_id = rv.record_id AND m.revision = rv.revision)
            ELSE EXISTS (SELECT 1 FROM record_memberships AS m WHERE m.record_id = rv.record_id AND m.revision = rv.revision AND m.area_id = ANY (changesets_concerning.area_ids))
        END
        UNION
        SELECT e.seq FROM changeset_entries AS e
        WHERE NOT changesets_concerning.unassigned AND e.resource_type = 'area' AND e.resource_id = ANY (changesets_concerning.area_ids)
        UNION
        SELECT e.seq FROM placements AS p
        JOIN changeset_entries AS e ON e.resource_type = 'placement' AND e.resource_id = p.id
        WHERE NOT changesets_concerning.unassigned AND p.scope_area_id = ANY (changesets_concerning.area_ids)
    $$;
-- +goose StatementEnd

-- The ChangeSets that wrote a contribution version carrying every one of
-- some tags.
-- +goose StatementBegin
CREATE FUNCTION changesets_with_tags(tags text[]) RETURNS SETOF bigint
    LANGUAGE sql STABLE
    AS $$
        SELECT e.seq FROM changeset_entries AS e
        JOIN contribution_versions AS cv ON cv.contribution_id = e.resource_id AND cv.revision = e.revision
        WHERE e.resource_type = 'contribution' AND cv.tags @> changesets_with_tags.tags
    $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION changesets_with_tags(text[]);
DROP FUNCTION changesets_concerning(boolean, text[]);
DROP FUNCTION scope_record_ids(boolean, text[]);
DROP FUNCTION record_of(text, text);
