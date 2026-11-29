-- The logical export (docs/export-format.md) reads every revision written
-- at or below one watermark. Categories number the resource types in the
-- order an export lists them, each after the types it refers to: 1 areas,
-- 2 references, 3 records, 4 relations, 5 contributions, 6 decisions,
-- 7 assessments, 8 placements; 9 counts ChangeSets.

-- ListExportVersions pages through the revisions written at or below the
-- snapshot, by category, resource ID, and revision, after a position. Each
-- category reads its own primary key from the position on and stops at the
-- page's size, so a page costs the same wherever it falls; a category
-- before the position reads nothing.
-- name: ListExportVersions :many
SELECT category, id, revision FROM (
  (SELECT 1::int AS category, area_id AS id, revision FROM area_versions
    WHERE 1 >= sqlc.arg(after_category)::int AND valid_from <= sqlc.arg(snapshot)::bigint
      AND (area_id, revision) > (CASE WHEN 1 = sqlc.arg(after_category)::int THEN sqlc.arg(after_id)::text ELSE '' END,
                               CASE WHEN 1 = sqlc.arg(after_category)::int THEN sqlc.arg(after_revision)::bigint ELSE 0 END)
    ORDER BY area_id, revision
    LIMIT sqlc.arg(page_size)::bigint)
  UNION ALL
  (SELECT 2::int AS category, ref_id AS id, revision FROM ref_versions
    WHERE 2 >= sqlc.arg(after_category)::int AND valid_from <= sqlc.arg(snapshot)::bigint
      AND (ref_id, revision) > (CASE WHEN 2 = sqlc.arg(after_category)::int THEN sqlc.arg(after_id)::text ELSE '' END,
                               CASE WHEN 2 = sqlc.arg(after_category)::int THEN sqlc.arg(after_revision)::bigint ELSE 0 END)
    ORDER BY ref_id, revision
    LIMIT sqlc.arg(page_size)::bigint)
  UNION ALL
  (SELECT 3::int AS category, record_id AS id, revision FROM record_versions
    WHERE 3 >= sqlc.arg(after_category)::int AND valid_from <= sqlc.arg(snapshot)::bigint
      AND (record_id, revision) > (CASE WHEN 3 = sqlc.arg(after_category)::int THEN sqlc.arg(after_id)::text ELSE '' END,
                               CASE WHEN 3 = sqlc.arg(after_category)::int THEN sqlc.arg(after_revision)::bigint ELSE 0 END)
    ORDER BY record_id, revision
    LIMIT sqlc.arg(page_size)::bigint)
  UNION ALL
  (SELECT 4::int AS category, relation_id AS id, revision FROM relation_versions
    WHERE 4 >= sqlc.arg(after_category)::int AND valid_from <= sqlc.arg(snapshot)::bigint
      AND (relation_id, revision) > (CASE WHEN 4 = sqlc.arg(after_category)::int THEN sqlc.arg(after_id)::text ELSE '' END,
                               CASE WHEN 4 = sqlc.arg(after_category)::int THEN sqlc.arg(after_revision)::bigint ELSE 0 END)
    ORDER BY relation_id, revision
    LIMIT sqlc.arg(page_size)::bigint)
  UNION ALL
  (SELECT 5::int AS category, contribution_id AS id, revision FROM contribution_versions
    WHERE 5 >= sqlc.arg(after_category)::int AND valid_from <= sqlc.arg(snapshot)::bigint
      AND (contribution_id, revision) > (CASE WHEN 5 = sqlc.arg(after_category)::int THEN sqlc.arg(after_id)::text ELSE '' END,
                               CASE WHEN 5 = sqlc.arg(after_category)::int THEN sqlc.arg(after_revision)::bigint ELSE 0 END)
    ORDER BY contribution_id, revision
    LIMIT sqlc.arg(page_size)::bigint)
  UNION ALL
  (SELECT 6::int AS category, decision_id AS id, revision FROM decision_versions
    WHERE 6 >= sqlc.arg(after_category)::int AND valid_from <= sqlc.arg(snapshot)::bigint
      AND (decision_id, revision) > (CASE WHEN 6 = sqlc.arg(after_category)::int THEN sqlc.arg(after_id)::text ELSE '' END,
                               CASE WHEN 6 = sqlc.arg(after_category)::int THEN sqlc.arg(after_revision)::bigint ELSE 0 END)
    ORDER BY decision_id, revision
    LIMIT sqlc.arg(page_size)::bigint)
  UNION ALL
  (SELECT 7::int AS category, assessment_id AS id, revision FROM assessment_versions
    WHERE 7 >= sqlc.arg(after_category)::int AND valid_from <= sqlc.arg(snapshot)::bigint
      AND (assessment_id, revision) > (CASE WHEN 7 = sqlc.arg(after_category)::int THEN sqlc.arg(after_id)::text ELSE '' END,
                               CASE WHEN 7 = sqlc.arg(after_category)::int THEN sqlc.arg(after_revision)::bigint ELSE 0 END)
    ORDER BY assessment_id, revision
    LIMIT sqlc.arg(page_size)::bigint)
  UNION ALL
  (SELECT 8::int AS category, placement_id AS id, revision FROM placement_versions
    WHERE 8 >= sqlc.arg(after_category)::int AND valid_from <= sqlc.arg(snapshot)::bigint
      AND (placement_id, revision) > (CASE WHEN 8 = sqlc.arg(after_category)::int THEN sqlc.arg(after_id)::text ELSE '' END,
                               CASE WHEN 8 = sqlc.arg(after_category)::int THEN sqlc.arg(after_revision)::bigint ELSE 0 END)
    ORDER BY placement_id, revision
    LIMIT sqlc.arg(page_size)::bigint)
) v
ORDER BY category, id, revision
LIMIT sqlc.arg(page_size)::bigint;

-- CountExportVersions counts the revisions, and ChangeSets, written at or
-- below the snapshot, by category.
-- name: CountExportVersions :many
  SELECT 1::int AS category, count(*) AS n FROM area_versions WHERE valid_from <= sqlc.arg(snapshot)::bigint
  UNION ALL
  SELECT 2::int AS category, count(*) AS n FROM ref_versions WHERE valid_from <= sqlc.arg(snapshot)::bigint
  UNION ALL
  SELECT 3::int AS category, count(*) AS n FROM record_versions WHERE valid_from <= sqlc.arg(snapshot)::bigint
  UNION ALL
  SELECT 4::int AS category, count(*) AS n FROM relation_versions WHERE valid_from <= sqlc.arg(snapshot)::bigint
  UNION ALL
  SELECT 5::int AS category, count(*) AS n FROM contribution_versions WHERE valid_from <= sqlc.arg(snapshot)::bigint
  UNION ALL
  SELECT 6::int AS category, count(*) AS n FROM decision_versions WHERE valid_from <= sqlc.arg(snapshot)::bigint
  UNION ALL
  SELECT 7::int AS category, count(*) AS n FROM assessment_versions WHERE valid_from <= sqlc.arg(snapshot)::bigint
  UNION ALL
  SELECT 8::int AS category, count(*) AS n FROM placement_versions WHERE valid_from <= sqlc.arg(snapshot)::bigint
  UNION ALL
  SELECT 9::int, count(*) FROM changesets WHERE seq <= sqlc.arg(snapshot)::bigint;
