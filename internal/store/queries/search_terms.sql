-- name: SearchQueryTerms :one
-- The searchable part of a query: 'T' or empty when it has no positive
-- terms.
SELECT querytree(search_query(sqlc.arg(query)::text))::text AS terms;
