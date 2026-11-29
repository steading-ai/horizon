-- Search: full-text matches as of a snapshot across records, contributions,
-- decisions, assessments, and references, most relevant first. Relevance is
-- lexical and nothing else. A scope keeps records in it and what is
-- attached to them: a contribution's record, a decision's affected records,
-- an assessment's outcome, and a reference anything in the scope cites. A
-- page is chosen first, and only its hits get the fields that matched and
-- an excerpt of each. It is a file rather than a sqlc query because sqlc
-- cannot type its correlated field subqueries.
--
-- $1 query, $2 snapshot, $3 scoped, $4 scope areas (null with scoped:
-- unassigned), $5 types, $6 record kinds, $7 and $8 record states as kind
-- and state pairs, $9 archived, $10 limit, $11 offset.
WITH q AS (
    SELECT search_query($1::text) AS q, search_any_term(search_query($1::text)) AS anyq,
           'MaxFragments=2, MaxWords=24, MinWords=8, StartSel="", StopSel="", FragmentDelimiter=" … "'::text AS opts
),
current_records AS NOT MATERIALIZED (
    SELECT v.* FROM record_versions AS v WHERE is_valid_at(v.valid_from, v.valid_to, $2::bigint)
),
scoped AS NOT MATERIALIZED (
    SELECT r.record_id FROM current_records AS r
    WHERE ($4::text[] IS NOT NULL AND EXISTS (
            SELECT 1 FROM record_memberships AS m
            WHERE m.record_id = r.record_id AND m.revision = r.revision AND m.area_id = ANY ($4::text[])))
       OR ($4::text[] IS NULL AND NOT EXISTS (
            SELECT 1 FROM record_memberships AS m WHERE m.record_id = r.record_id AND m.revision = r.revision))
),
hits AS (
    SELECT 'record'::text AS resource_type, v.record_id AS id, v.title AS title, v.kind AS kind, v.state AS state,
           v.archived AS archived, ts_rank_cd(v.search, q.q)::float8 AS rank
    FROM current_records AS v, q
    WHERE v.search @@ q.q
      AND (NOT $3::boolean OR v.record_id IN (SELECT record_id FROM scoped))
      AND ($5::text[] IS NULL OR 'record' = ANY ($5::text[]))
      AND ($6::text[] IS NULL OR v.kind = ANY ($6::text[]))
      AND ($7::text[] IS NULL OR (v.kind, v.state) IN (SELECT * FROM unnest($7::text[], $8::text[])))
    UNION ALL
    SELECT 'contribution', c.id, r.title, '', '', false, ts_rank_cd(v.search, q.q)::float8
    FROM contribution_versions AS v
    JOIN contributions AS c ON c.id = v.contribution_id
    JOIN current_records AS r ON r.record_id = c.record_id, q
    WHERE is_valid_at(v.valid_from, v.valid_to, $2::bigint) AND v.search @@ q.q
      AND (NOT $3::boolean OR c.record_id IN (SELECT record_id FROM scoped))
      AND ($5::text[] IS NULL OR 'contribution' = ANY ($5::text[]))
    UNION ALL
    SELECT 'decision', v.decision_id, v.choice, '', '', false, ts_rank_cd(v.search, q.q)::float8
    FROM decision_versions AS v, q
    WHERE is_valid_at(v.valid_from, v.valid_to, $2::bigint) AND v.search @@ q.q
      AND (NOT $3::boolean OR EXISTS (
            SELECT 1 FROM decision_affected_records AS a
            WHERE a.decision_id = v.decision_id AND a.revision = v.revision AND a.record_id IN (SELECT record_id FROM scoped)))
      AND ($5::text[] IS NULL OR 'decision' = ANY ($5::text[]))
    UNION ALL
    SELECT 'assessment', v.assessment_id, r.title, '', '', false, ts_rank_cd(v.search, q.q)::float8
    FROM assessment_versions AS v
    JOIN current_records AS r ON r.record_id = v.outcome_id, q
    WHERE is_valid_at(v.valid_from, v.valid_to, $2::bigint) AND v.search @@ q.q
      AND (NOT $3::boolean OR v.outcome_id IN (SELECT record_id FROM scoped))
      AND ($5::text[] IS NULL OR 'assessment' = ANY ($5::text[]))
    UNION ALL
    SELECT 'reference', v.ref_id, CASE WHEN v.label <> '' THEN v.label ELSE v.uri END, '', '', v.archived, ts_rank_cd(v.search, q.q)::float8
    FROM ref_versions AS v, q
    WHERE is_valid_at(v.valid_from, v.valid_to, $2::bigint) AND v.search @@ q.q
      AND (NOT $3::boolean OR EXISTS (
            SELECT 1 FROM source_links AS s
            WHERE s.ref_id = v.ref_id AND (
                EXISTS (SELECT 1 FROM current_records AS r
                        WHERE s.owner_type = 'record' AND r.record_id = s.owner_id AND r.revision = s.owner_revision
                          AND r.record_id IN (SELECT record_id FROM scoped))
                OR EXISTS (SELECT 1 FROM contributions AS c
                           WHERE s.owner_type = 'contribution' AND c.id = s.owner_id AND c.created_seq <= $2::bigint
                             AND c.record_id IN (SELECT record_id FROM scoped))
                OR EXISTS (SELECT 1 FROM assessments AS a
                           WHERE s.owner_type = 'assessment' AND a.id = s.owner_id AND a.created_seq <= $2::bigint
                             AND a.outcome_id IN (SELECT record_id FROM scoped))
                OR EXISTS (SELECT 1 FROM decision_affected_records AS d
                           WHERE s.owner_type = 'decision' AND d.decision_id = s.owner_id AND d.revision = s.owner_revision
                             AND d.record_id IN (SELECT record_id FROM scoped)))))
      AND ($5::text[] IS NULL OR 'reference' = ANY ($5::text[]))
),
page AS (
    SELECT * FROM hits
    WHERE $9::boolean IS NULL OR archived = $9::boolean
    ORDER BY rank DESC, resource_type, id
    LIMIT $10::bigint OFFSET $11::bigint
)
SELECT p.resource_type, p.id, p.title, p.kind, p.state, p.archived, p.rank,
       coalesce((
           SELECT jsonb_agg(jsonb_build_object('field', f.field, 'excerpt', ts_headline('english', f.value, q.anyq, q.opts)) ORDER BY f.ord, f.field)
           FROM (
               SELECT 'title' AS field, v.title AS value, 0::bigint AS ord FROM current_records AS v WHERE p.resource_type = 'record' AND v.record_id = p.id
               UNION ALL SELECT 'body', v.body, 1 FROM current_records AS v WHERE p.resource_type = 'record' AND v.record_id = p.id
               UNION ALL SELECT rf.field, rf.value, 1000 + rf.ord FROM current_records AS v, record_search_fields(v.kind, v.payload) AS rf
                   WHERE p.resource_type = 'record' AND v.record_id = p.id
               UNION ALL SELECT 'tags', tags_search_text(v.tags), 9000 FROM current_records AS v WHERE p.resource_type = 'record' AND v.record_id = p.id
               UNION ALL SELECT 'body', v.body, 0 FROM contribution_versions AS v
                   WHERE p.resource_type = 'contribution' AND v.contribution_id = p.id AND is_valid_at(v.valid_from, v.valid_to, $2::bigint)
               UNION ALL SELECT 'tags', tags_search_text(v.tags), 1 FROM contribution_versions AS v
                   WHERE p.resource_type = 'contribution' AND v.contribution_id = p.id AND is_valid_at(v.valid_from, v.valid_to, $2::bigint)
               UNION ALL SELECT 'choice', v.choice, 0 FROM decision_versions AS v
                   WHERE p.resource_type = 'decision' AND v.decision_id = p.id AND is_valid_at(v.valid_from, v.valid_to, $2::bigint)
               UNION ALL SELECT 'rationale', v.rationale, 1 FROM decision_versions AS v
                   WHERE p.resource_type = 'decision' AND v.decision_id = p.id AND is_valid_at(v.valid_from, v.valid_to, $2::bigint)
               UNION ALL SELECT of.field, of.value, of.ord FROM assessment_versions AS v, observation_search_fields(v.observations) AS of
                   WHERE p.resource_type = 'assessment' AND v.assessment_id = p.id AND is_valid_at(v.valid_from, v.valid_to, $2::bigint)
               UNION ALL SELECT 'label', v.label, 0 FROM ref_versions AS v
                   WHERE p.resource_type = 'reference' AND v.ref_id = p.id AND is_valid_at(v.valid_from, v.valid_to, $2::bigint)
               UNION ALL SELECT 'excerpt', v.excerpt, 1 FROM ref_versions AS v
                   WHERE p.resource_type = 'reference' AND v.ref_id = p.id AND is_valid_at(v.valid_from, v.valid_to, $2::bigint)
               UNION ALL SELECT 'uri', v.uri, 2 FROM ref_versions AS v
                   WHERE p.resource_type = 'reference' AND v.ref_id = p.id AND is_valid_at(v.valid_from, v.valid_to, $2::bigint)
           ) AS f
           WHERE f.value <> '' AND to_tsvector('english', f.value) @@ q.anyq
       ), '[]'::jsonb) AS matches
FROM page AS p, q
ORDER BY p.rank DESC, p.resource_type, p.id;
