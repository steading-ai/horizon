--
-- PostgreSQL database dump
--



SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET transaction_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: btree_gist; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA public;


--
-- Name: EXTENSION btree_gist; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION btree_gist IS 'support for indexing common datatypes in GiST';


--
-- Name: is_valid_at(bigint, bigint, bigint); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.is_valid_at(valid_from bigint, valid_to bigint, s bigint) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN ((valid_from <= s) AND ((valid_to IS NULL) OR (valid_to > s)));


SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: area_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.area_versions (
    area_id text NOT NULL,
    revision bigint NOT NULL,
    valid_from bigint NOT NULL,
    valid_to bigint,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    parent_id text,
    rank text NOT NULL COLLATE pg_catalog."C",
    archived boolean DEFAULT false NOT NULL,
    CONSTRAINT area_versions_name_nonempty CHECK ((name <> ''::text)),
    CONSTRAINT area_versions_not_own_parent CHECK ((parent_id IS DISTINCT FROM area_id)),
    CONSTRAINT area_versions_revision CHECK ((revision > 0)),
    CONSTRAINT area_versions_validity CHECK (((valid_to IS NULL) OR (valid_to > valid_from)))
);


--
-- Name: area_versions_at(bigint); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.area_versions_at(s bigint) RETURNS SETOF public.area_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
 SELECT area_versions.area_id,
     area_versions.revision,
     area_versions.valid_from,
     area_versions.valid_to,
     area_versions.name,
     area_versions.description,
     area_versions.parent_id,
     area_versions.rank,
     area_versions.archived
    FROM public.area_versions
   WHERE public.is_valid_at(area_versions.valid_from, area_versions.valid_to, area_versions_at.s);
END;


--
-- Name: observation_search_fields(jsonb); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.observation_search_fields(observations jsonb) RETURNS TABLE(field text, value text, ord bigint)
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    BEGIN ATOMIC
 SELECT (('observations['::text || ((e.n - 1))::text) || '].text'::text),
     (e.item ->> 'text'::text),
     e.n
    FROM jsonb_array_elements(
         CASE
             WHEN (jsonb_typeof(observation_search_fields.observations) = 'array'::text) THEN observation_search_fields.observations
             ELSE '[]'::jsonb
         END) WITH ORDINALITY e(item, n)
   WHERE (COALESCE((e.item ->> 'text'::text), ''::text) <> ''::text);
END;


--
-- Name: observation_search_text(jsonb); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.observation_search_text(observations jsonb) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN COALESCE((SELECT string_agg(observation_search_fields.value, ' '::text ORDER BY observation_search_fields.ord) AS string_agg FROM public.observation_search_fields(observation_search_text.observations) observation_search_fields(field, value, ord)), ''::text);


--
-- Name: assessment_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.assessment_versions (
    assessment_id text NOT NULL,
    revision bigint NOT NULL,
    valid_from bigint NOT NULL,
    valid_to bigint,
    outcome_id text NOT NULL,
    outcome_revision bigint NOT NULL,
    as_of timestamp with time zone NOT NULL,
    judgment text NOT NULL,
    observations jsonb DEFAULT '[]'::jsonb NOT NULL,
    provenance jsonb DEFAULT '{}'::jsonb NOT NULL,
    search tsvector GENERATED ALWAYS AS (to_tsvector('english'::regconfig, public.observation_search_text(observations))) STORED,
    CONSTRAINT assessment_versions_judgment CHECK ((judgment = ANY (ARRAY['unknown'::text, 'not_met'::text, 'partly_met'::text, 'met'::text]))),
    CONSTRAINT assessment_versions_revision CHECK ((revision > 0)),
    CONSTRAINT assessment_versions_validity CHECK (((valid_to IS NULL) OR (valid_to > valid_from)))
);


--
-- Name: assessment_versions_at(bigint); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.assessment_versions_at(s bigint) RETURNS SETOF public.assessment_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
 SELECT assessment_versions.assessment_id,
     assessment_versions.revision,
     assessment_versions.valid_from,
     assessment_versions.valid_to,
     assessment_versions.outcome_id,
     assessment_versions.outcome_revision,
     assessment_versions.as_of,
     assessment_versions.judgment,
     assessment_versions.observations,
     assessment_versions.provenance,
     assessment_versions.search
    FROM public.assessment_versions
   WHERE public.is_valid_at(assessment_versions.valid_from, assessment_versions.valid_to, assessment_versions_at.s);
END;


--
-- Name: changesets_concerning(boolean, text[]); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.changesets_concerning(unassigned boolean, area_ids text[]) RETURNS SETOF bigint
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


--
-- Name: changesets_with_tags(text[]); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.changesets_with_tags(tags text[]) RETURNS SETOF bigint
    LANGUAGE sql STABLE
    AS $$
        SELECT e.seq FROM changeset_entries AS e
        JOIN contribution_versions AS cv ON cv.contribution_id = e.resource_id AND cv.revision = e.revision
        WHERE e.resource_type = 'contribution' AND cv.tags @> changesets_with_tags.tags
    $$;


--
-- Name: tags_search_text(text[]); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.tags_search_text(tags text[]) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN COALESCE((SELECT string_agg(u.t, ' '::text ORDER BY u.n) AS string_agg FROM unnest(tags_search_text.tags) WITH ORDINALITY u(t, n)), ''::text);


--
-- Name: contribution_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.contribution_versions (
    contribution_id text NOT NULL,
    revision bigint NOT NULL,
    valid_from bigint NOT NULL,
    valid_to bigint,
    kind text NOT NULL,
    body text NOT NULL,
    provenance jsonb DEFAULT '{}'::jsonb NOT NULL,
    tags text[] DEFAULT '{}'::text[] NOT NULL,
    search tsvector GENERATED ALWAYS AS ((setweight(to_tsvector('english'::regconfig, body), 'B'::"char") || setweight(to_tsvector('english'::regconfig, public.tags_search_text(tags)), 'D'::"char"))) STORED,
    CONSTRAINT contribution_versions_body_nonempty CHECK ((body <> ''::text)),
    CONSTRAINT contribution_versions_kind CHECK ((kind = ANY (ARRAY['finding'::text, 'observation'::text, 'question'::text, 'reflection'::text, 'synthesis'::text]))),
    CONSTRAINT contribution_versions_revision CHECK ((revision > 0)),
    CONSTRAINT contribution_versions_validity CHECK (((valid_to IS NULL) OR (valid_to > valid_from)))
);


--
-- Name: contribution_versions_at(bigint); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.contribution_versions_at(s bigint) RETURNS SETOF public.contribution_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
 SELECT contribution_versions.contribution_id,
     contribution_versions.revision,
     contribution_versions.valid_from,
     contribution_versions.valid_to,
     contribution_versions.kind,
     contribution_versions.body,
     contribution_versions.provenance,
     contribution_versions.tags,
     contribution_versions.search
    FROM public.contribution_versions
   WHERE public.is_valid_at(contribution_versions.valid_from, contribution_versions.valid_to, contribution_versions_at.s);
END;


--
-- Name: decision_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.decision_versions (
    decision_id text NOT NULL,
    revision bigint NOT NULL,
    valid_from bigint NOT NULL,
    valid_to bigint,
    choice text NOT NULL,
    rationale text DEFAULT ''::text NOT NULL,
    decision_maker jsonb DEFAULT '{}'::jsonb NOT NULL,
    decision_maker_name text GENERATED ALWAYS AS ((decision_maker ->> 'name'::text)) STORED,
    provenance jsonb DEFAULT '{}'::jsonb NOT NULL,
    decided_at timestamp with time zone,
    search tsvector GENERATED ALWAYS AS ((setweight(to_tsvector('english'::regconfig, choice), 'A'::"char") || setweight(to_tsvector('english'::regconfig, rationale), 'B'::"char"))) STORED,
    CONSTRAINT decision_versions_choice_nonempty CHECK ((choice <> ''::text)),
    CONSTRAINT decision_versions_revision CHECK ((revision > 0)),
    CONSTRAINT decision_versions_validity CHECK (((valid_to IS NULL) OR (valid_to > valid_from)))
);


--
-- Name: decision_versions_at(bigint); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.decision_versions_at(s bigint) RETURNS SETOF public.decision_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
 SELECT decision_versions.decision_id,
     decision_versions.revision,
     decision_versions.valid_from,
     decision_versions.valid_to,
     decision_versions.choice,
     decision_versions.rationale,
     decision_versions.decision_maker,
     decision_versions.decision_maker_name,
     decision_versions.provenance,
     decision_versions.decided_at,
     decision_versions.search
    FROM public.decision_versions
   WHERE public.is_valid_at(decision_versions.valid_from, decision_versions.valid_to, decision_versions_at.s);
END;


--
-- Name: is_ulid(text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.is_ulid(candidate text) RETURNS boolean
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
    RETURN (candidate ~ '^[0-7][0-9A-HJKMNP-TV-Z]{25}$'::text);


--
-- Name: changesets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.changesets (
    seq bigint NOT NULL,
    id text NOT NULL,
    committed_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
    principal_id text NOT NULL,
    identity_scheme text NOT NULL,
    client_kind text DEFAULT ''::text NOT NULL,
    client_label text DEFAULT ''::text NOT NULL,
    rationale text DEFAULT ''::text NOT NULL,
    procedure text NOT NULL,
    CONSTRAINT changesets_client_kind CHECK ((client_kind = ANY (ARRAY[''::text, 'ui'::text, 'cli'::text, 'mcp'::text, 'seed'::text]))),
    CONSTRAINT changesets_id_ulid CHECK (public.is_ulid(id)),
    CONSTRAINT changesets_identity_scheme CHECK ((identity_scheme = ANY (ARRAY['unix'::text, 'loopback'::text, 'tailscale'::text])))
);


--
-- Name: head_seq(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.head_seq() RETURNS bigint
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
 SELECT COALESCE(max(changesets.seq), (0)::bigint) AS "coalesce"
    FROM public.changesets;
END;


--
-- Name: placement_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.placement_versions (
    placement_id text NOT NULL,
    revision bigint NOT NULL,
    valid_from bigint NOT NULL,
    valid_to bigint,
    subject_id text NOT NULL,
    scope_area_id text,
    scope_key text GENERATED ALWAYS AS (COALESCE(scope_area_id, ''::text)) STORED,
    horizon text,
    rank text NOT NULL COLLATE pg_catalog."C",
    pinned boolean DEFAULT false NOT NULL,
    removed boolean DEFAULT false NOT NULL,
    CONSTRAINT placement_versions_horizon_nonempty CHECK (((horizon IS NULL) OR (horizon <> ''::text))),
    CONSTRAINT placement_versions_revision CHECK ((revision > 0)),
    CONSTRAINT placement_versions_scope_nonempty CHECK ((scope_area_id <> ''::text)),
    CONSTRAINT placement_versions_validity CHECK (((valid_to IS NULL) OR (valid_to > valid_from)))
);


--
-- Name: placement_versions_at(bigint); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.placement_versions_at(s bigint) RETURNS SETOF public.placement_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
 SELECT placement_versions.placement_id,
     placement_versions.revision,
     placement_versions.valid_from,
     placement_versions.valid_to,
     placement_versions.subject_id,
     placement_versions.scope_area_id,
     placement_versions.scope_key,
     placement_versions.horizon,
     placement_versions.rank,
     placement_versions.pinned,
     placement_versions.removed
    FROM public.placement_versions
   WHERE public.is_valid_at(placement_versions.valid_from, placement_versions.valid_to, placement_versions_at.s);
END;


--
-- Name: record_of(text, text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.record_of(resource_type text, resource_id text) RETURNS text
    LANGUAGE sql STABLE
    AS $$
        SELECT CASE record_of.resource_type
            WHEN 'record' THEN record_of.resource_id
            WHEN 'contribution' THEN (SELECT k.record_id FROM contributions AS k WHERE k.id = record_of.resource_id)
            WHEN 'assessment' THEN (SELECT a.outcome_id FROM assessments AS a WHERE a.id = record_of.resource_id)
        END
    $$;


--
-- Name: record_search_fields(text, jsonb); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.record_search_fields(kind text, payload jsonb) RETURNS TABLE(field text, value text, ord bigint)
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    BEGIN ATOMIC
 SELECT ((record_search_fields.kind || '.'::text) || f.name),
     (record_search_fields.payload ->> f.name),
     f.n
    FROM unnest(ARRAY['focus'::text, 'question'::text, 'desired_condition'::text, 'approach'::text, 'scope'::text, 'review_condition'::text]) WITH ORDINALITY f(name, n)
   WHERE (COALESCE((record_search_fields.payload ->> f.name), ''::text) <> ''::text)
 UNION ALL
  SELECT (record_search_fields.kind || '.authority_basis.explanation'::text),
     ((record_search_fields.payload -> 'authority_basis'::text) ->> 'explanation'::text),
     10
   WHERE (COALESCE(((record_search_fields.payload -> 'authority_basis'::text) ->> 'explanation'::text), ''::text) <> ''::text)
 UNION ALL
  SELECT ((((((record_search_fields.kind || '.'::text) || a.list) || '['::text) || ((e.n - 1))::text) || '].'::text) || a.key),
     (e.item ->> a.key),
     ((100 * a.n) + e.n)
    FROM (( VALUES ('criteria'::text,'description'::text,1), ('assumptions'::text,'statement'::text,2), ('open_questions'::text,'question'::text,3)) a(list, key, n)
      CROSS JOIN LATERAL jsonb_array_elements(
         CASE
             WHEN (jsonb_typeof((record_search_fields.payload -> a.list)) = 'array'::text) THEN (record_search_fields.payload -> a.list)
             ELSE '[]'::jsonb
         END) WITH ORDINALITY e(item, n))
   WHERE (COALESCE((e.item ->> a.key), ''::text) <> ''::text)
 UNION ALL
  SELECT (((record_search_fields.kind || '.review_conditions['::text) || ((e.n - 1))::text) || ']'::text),
     (e.item #>> '{}'::text[]),
     (400 + e.n)
    FROM jsonb_array_elements(
         CASE
             WHEN (jsonb_typeof((record_search_fields.payload -> 'review_conditions'::text)) = 'array'::text) THEN (record_search_fields.payload -> 'review_conditions'::text)
             ELSE '[]'::jsonb
         END) WITH ORDINALITY e(item, n)
   WHERE (COALESCE((e.item #>> '{}'::text[]), ''::text) <> ''::text);
END;


--
-- Name: record_search_text(text, jsonb); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.record_search_text(kind text, payload jsonb) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN COALESCE((SELECT string_agg(record_search_fields.value, ' '::text ORDER BY record_search_fields.ord) AS string_agg FROM public.record_search_fields(record_search_text.kind, record_search_text.payload) record_search_fields(field, value, ord)), ''::text);


--
-- Name: record_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.record_versions (
    record_id text NOT NULL,
    revision bigint NOT NULL,
    valid_from bigint NOT NULL,
    valid_to bigint,
    kind text NOT NULL,
    title text NOT NULL,
    body text DEFAULT ''::text NOT NULL,
    state text NOT NULL,
    archived boolean DEFAULT false NOT NULL,
    tags text[] DEFAULT '{}'::text[] NOT NULL,
    provenance jsonb DEFAULT '{}'::jsonb NOT NULL,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    outcome_mode text,
    outcome_scale text,
    target_date date,
    commitment_target_id text,
    period_start timestamp with time zone,
    period_end timestamp with time zone,
    search tsvector GENERATED ALWAYS AS ((((setweight(to_tsvector('english'::regconfig, title), 'A'::"char") || setweight(to_tsvector('english'::regconfig, body), 'B'::"char")) || setweight(to_tsvector('english'::regconfig, public.record_search_text(kind, payload)), 'C'::"char")) || setweight(to_tsvector('english'::regconfig, public.tags_search_text(tags)), 'D'::"char"))) STORED,
    CONSTRAINT record_versions_commitment_target CHECK (((kind = 'commitment'::text) = (commitment_target_id IS NOT NULL))),
    CONSTRAINT record_versions_maintain_never_achieved CHECK ((NOT ((outcome_mode = 'maintain'::text) AND (state = 'achieved'::text)))),
    CONSTRAINT record_versions_outcome_has_mode CHECK (((kind = 'outcome'::text) = (outcome_mode IS NOT NULL))),
    CONSTRAINT record_versions_outcome_mode CHECK ((outcome_mode = ANY (ARRAY['achieve'::text, 'maintain'::text]))),
    CONSTRAINT record_versions_outcome_scale CHECK (((outcome_scale IS NULL) OR ((kind = 'outcome'::text) AND (outcome_scale = ANY (ARRAY['ambition'::text, 'goal'::text, 'objective'::text]))))),
    CONSTRAINT record_versions_period CHECK ((((period_start IS NULL) AND (period_end IS NULL)) OR (kind = 'commitment'::text))),
    CONSTRAINT record_versions_period_order CHECK (((period_start IS NULL) OR (period_end IS NULL) OR (period_end > period_start))),
    CONSTRAINT record_versions_revision CHECK ((revision > 0)),
    CONSTRAINT record_versions_state CHECK ((((kind = 'interest'::text) AND (state = ANY (ARRAY['active'::text, 'dormant'::text, 'retired'::text]))) OR ((kind = 'inquiry'::text) AND (state = ANY (ARRAY['open'::text, 'paused'::text, 'answered'::text, 'closed'::text]))) OR ((kind = 'possibility'::text) AND (state = ANY (ARRAY['open'::text, 'set_aside'::text, 'adopted'::text, 'rejected'::text]))) OR ((kind = 'outcome'::text) AND (state = ANY (ARRAY['proposed'::text, 'pursuing'::text, 'paused'::text, 'achieved'::text, 'retired'::text]))) OR ((kind = 'strategy'::text) AND (state = ANY (ARRAY['proposed'::text, 'selected'::text, 'superseded'::text, 'retired'::text]))) OR ((kind = 'commitment'::text) AND (state = ANY (ARRAY['proposed'::text, 'active'::text, 'paused'::text, 'fulfilled'::text, 'withdrawn'::text]))))),
    CONSTRAINT record_versions_target_date CHECK (((target_date IS NULL) OR (kind = 'outcome'::text))),
    CONSTRAINT record_versions_title_nonempty CHECK ((title <> ''::text)),
    CONSTRAINT record_versions_validity CHECK (((valid_to IS NULL) OR (valid_to > valid_from)))
);


--
-- Name: record_versions_at(bigint); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.record_versions_at(s bigint) RETURNS SETOF public.record_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
 SELECT record_versions.record_id,
     record_versions.revision,
     record_versions.valid_from,
     record_versions.valid_to,
     record_versions.kind,
     record_versions.title,
     record_versions.body,
     record_versions.state,
     record_versions.archived,
     record_versions.tags,
     record_versions.provenance,
     record_versions.payload,
     record_versions.outcome_mode,
     record_versions.outcome_scale,
     record_versions.target_date,
     record_versions.commitment_target_id,
     record_versions.period_start,
     record_versions.period_end,
     record_versions.search
    FROM public.record_versions
   WHERE public.is_valid_at(record_versions.valid_from, record_versions.valid_to, record_versions_at.s);
END;


--
-- Name: ref_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ref_versions (
    ref_id text NOT NULL,
    revision bigint NOT NULL,
    valid_from bigint NOT NULL,
    valid_to bigint,
    uri text NOT NULL,
    label text DEFAULT ''::text NOT NULL,
    type_hint text DEFAULT ''::text NOT NULL,
    excerpt text DEFAULT ''::text NOT NULL,
    source_time timestamp with time zone,
    pinned_version text DEFAULT ''::text NOT NULL,
    archived boolean DEFAULT false NOT NULL,
    provenance jsonb DEFAULT '{}'::jsonb NOT NULL,
    search tsvector GENERATED ALWAYS AS (((setweight(to_tsvector('english'::regconfig, label), 'A'::"char") || setweight(to_tsvector('english'::regconfig, excerpt), 'B'::"char")) || setweight(to_tsvector('simple'::regconfig, uri), 'C'::"char"))) STORED,
    CONSTRAINT ref_versions_revision CHECK ((revision > 0)),
    CONSTRAINT ref_versions_validity CHECK (((valid_to IS NULL) OR (valid_to > valid_from)))
);


--
-- Name: ref_versions_at(bigint); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.ref_versions_at(s bigint) RETURNS SETOF public.ref_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
 SELECT ref_versions.ref_id,
     ref_versions.revision,
     ref_versions.valid_from,
     ref_versions.valid_to,
     ref_versions.uri,
     ref_versions.label,
     ref_versions.type_hint,
     ref_versions.excerpt,
     ref_versions.source_time,
     ref_versions.pinned_version,
     ref_versions.archived,
     ref_versions.provenance,
     ref_versions.search
    FROM public.ref_versions
   WHERE public.is_valid_at(ref_versions.valid_from, ref_versions.valid_to, ref_versions_at.s);
END;


--
-- Name: relation_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.relation_versions (
    relation_id text NOT NULL,
    revision bigint NOT NULL,
    valid_from bigint NOT NULL,
    valid_to bigint,
    kind text NOT NULL,
    source_type text NOT NULL,
    source_id text NOT NULL,
    target_type text NOT NULL,
    target_id text NOT NULL,
    rationale text DEFAULT ''::text NOT NULL,
    provenance jsonb DEFAULT '{}'::jsonb NOT NULL,
    removed boolean DEFAULT false NOT NULL,
    CONSTRAINT relation_versions_revision CHECK ((revision > 0)),
    CONSTRAINT relation_versions_validity CHECK (((valid_to IS NULL) OR (valid_to > valid_from)))
);


--
-- Name: relation_versions_at(bigint); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.relation_versions_at(s bigint) RETURNS SETOF public.relation_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
 SELECT relation_versions.relation_id,
     relation_versions.revision,
     relation_versions.valid_from,
     relation_versions.valid_to,
     relation_versions.kind,
     relation_versions.source_type,
     relation_versions.source_id,
     relation_versions.target_type,
     relation_versions.target_id,
     relation_versions.rationale,
     relation_versions.provenance,
     relation_versions.removed
    FROM public.relation_versions
   WHERE public.is_valid_at(relation_versions.valid_from, relation_versions.valid_to, relation_versions_at.s);
END;


--
-- Name: scope_record_ids(boolean, text[]); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.scope_record_ids(unassigned boolean, area_ids text[]) RETURNS SETOF text
    LANGUAGE sql STABLE
    AS $$
        SELECT m.record_id FROM record_memberships AS m
        WHERE NOT scope_record_ids.unassigned AND m.area_id = ANY (scope_record_ids.area_ids)
        UNION
        SELECT rv.record_id FROM record_versions AS rv
        WHERE scope_record_ids.unassigned
          AND NOT EXISTS (SELECT 1 FROM record_memberships AS m WHERE m.record_id = rv.record_id AND m.revision = rv.revision)
    $$;


--
-- Name: search_any_term(tsquery); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.search_any_term(q tsquery) RETURNS tsquery
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN CASE WHEN (querytree(q) = ANY (ARRAY['T'::text, ''::text])) THEN q ELSE to_tsquery('simple'::regconfig, regexp_replace(querytree(q), '&|<[0-9-]+>'::text, '|'::text, 'g'::text)) END;


--
-- Name: search_query(text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.search_query(query text) RETURNS tsquery
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN CASE WHEN (query ~ '^\s*[A-Za-z][A-Za-z0-9+.-]*:\S+\s*$'::text) THEN plainto_tsquery('english'::regconfig, query) ELSE websearch_to_tsquery('english'::regconfig, query) END;


--
-- Name: ulid_from_uuid(uuid); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.ulid_from_uuid(u uuid) RETURNS text
    LANGUAGE plpgsql IMMUTABLE STRICT PARALLEL SAFE
    AS $$
DECLARE
    alphabet constant text := '0123456789ABCDEFGHJKMNPQRSTVWXYZ';
    bits bit(130) := B'00' || ('x' || encode(uuid_send(u), 'hex'))::bit(128);
    out text := '';
BEGIN
    FOR i IN 0..25 LOOP
        out := out || substr(alphabet, substring(bits FROM i * 5 + 1 FOR 5)::int + 1, 1);
    END LOOP;
    RETURN out;
END
$$;


--
-- Name: allocations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.allocations (
    id text NOT NULL,
    commitment_id text NOT NULL,
    commitment_kind text DEFAULT 'commitment'::text NOT NULL,
    created_seq bigint NOT NULL,
    CONSTRAINT allocations_id_ulid CHECK (public.is_ulid(id)),
    CONSTRAINT allocations_is_commitment CHECK ((commitment_kind = 'commitment'::text))
);


--
-- Name: areas; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.areas (
    id text NOT NULL,
    created_seq bigint NOT NULL,
    CONSTRAINT areas_id_ulid CHECK (public.is_ulid(id))
);


--
-- Name: assessments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.assessments (
    id text NOT NULL,
    outcome_id text NOT NULL,
    outcome_kind text DEFAULT 'outcome'::text NOT NULL,
    supersedes_id text,
    created_seq bigint NOT NULL,
    CONSTRAINT assessments_id_ulid CHECK (public.is_ulid(id)),
    CONSTRAINT assessments_not_own_replacement CHECK ((supersedes_id <> id)),
    CONSTRAINT assessments_outcome_is_outcome CHECK ((outcome_kind = 'outcome'::text))
);


--
-- Name: changeset_entries; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.changeset_entries (
    seq bigint NOT NULL,
    ordinal bigint NOT NULL,
    mutation_index bigint NOT NULL,
    mutation text NOT NULL,
    resource_type text NOT NULL,
    resource_id text NOT NULL,
    revision bigint NOT NULL,
    reason text DEFAULT ''::text NOT NULL
);


--
-- Name: changeset_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.changeset_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: commitment_allocations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.commitment_allocations (
    record_id text NOT NULL,
    revision bigint NOT NULL,
    allocation_id text NOT NULL,
    ordinal bigint NOT NULL,
    resource text NOT NULL,
    amount numeric,
    unit text NOT NULL,
    intent text NOT NULL,
    period_start timestamp with time zone,
    period_end timestamp with time zone,
    CONSTRAINT commitment_allocations_amount CHECK (((amount >= (0)::numeric) AND (amount <> 'NaN'::numeric) AND (amount < 'Infinity'::numeric))),
    CONSTRAINT commitment_allocations_intent CHECK ((intent = ANY (ARRAY['target'::text, 'limit'::text]))),
    CONSTRAINT commitment_allocations_period_order CHECK (((period_start IS NULL) OR (period_end IS NULL) OR (period_end > period_start))),
    CONSTRAINT commitment_allocations_resource_nonempty CHECK ((resource <> ''::text)),
    CONSTRAINT commitment_allocations_unit_nonempty CHECK ((unit <> ''::text))
);


--
-- Name: commitment_authority_decisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.commitment_authority_decisions (
    record_id text NOT NULL,
    revision bigint NOT NULL,
    ordinal bigint NOT NULL,
    decision_id text NOT NULL
);


--
-- Name: contributions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.contributions (
    id text NOT NULL,
    record_id text NOT NULL,
    supersedes_id text,
    created_seq bigint NOT NULL,
    CONSTRAINT contributions_id_ulid CHECK (public.is_ulid(id)),
    CONSTRAINT contributions_not_own_replacement CHECK ((supersedes_id <> id))
);


--
-- Name: decision_affected_records; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.decision_affected_records (
    decision_id text NOT NULL,
    revision bigint NOT NULL,
    ordinal bigint NOT NULL,
    record_id text NOT NULL
);


--
-- Name: decisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.decisions (
    id text NOT NULL,
    supersedes_id text,
    created_seq bigint NOT NULL,
    CONSTRAINT decisions_id_ulid CHECK (public.is_ulid(id)),
    CONSTRAINT decisions_not_own_replacement CHECK ((supersedes_id <> id))
);


--
-- Name: external_keys; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.external_keys (
    resource_type text NOT NULL,
    namespace text NOT NULL,
    key text NOT NULL,
    resource_id text NOT NULL,
    created_seq bigint NOT NULL,
    CONSTRAINT external_keys_key_nonempty CHECK ((key <> ''::text)),
    CONSTRAINT external_keys_namespace_nonempty CHECK ((namespace <> ''::text)),
    CONSTRAINT external_keys_resource_type CHECK ((resource_type = ANY (ARRAY['area'::text, 'record'::text, 'reference'::text, 'contribution'::text, 'decision'::text, 'assessment'::text, 'relation'::text, 'placement'::text, 'allocation'::text])))
);


--
-- Name: goose_db_version; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.goose_db_version (
    id integer NOT NULL,
    version_id bigint NOT NULL,
    is_applied boolean NOT NULL,
    tstamp timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: goose_db_version_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

ALTER TABLE public.goose_db_version ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.goose_db_version_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: idempotency_receipts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.idempotency_receipts (
    principal_id text NOT NULL,
    procedure text NOT NULL,
    key text NOT NULL,
    request_hash bytea NOT NULL,
    response bytea NOT NULL,
    seq bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT idempotency_receipts_key_nonempty CHECK ((key <> ''::text))
);


--
-- Name: identities; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identities (
    scheme text NOT NULL,
    value text NOT NULL,
    principal_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT identities_scheme CHECK ((scheme = ANY (ARRAY['unix'::text, 'tailscale'::text])))
);


--
-- Name: instance; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.instance (
    singleton boolean DEFAULT true NOT NULL,
    id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT instance_id_ulid CHECK (public.is_ulid(id)),
    CONSTRAINT instance_singleton CHECK (singleton)
);


--
-- Name: placements; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.placements (
    id text NOT NULL,
    subject_id text NOT NULL,
    scope_area_id text,
    scope_key text GENERATED ALWAYS AS (COALESCE(scope_area_id, ''::text)) STORED,
    created_seq bigint NOT NULL,
    CONSTRAINT placements_id_ulid CHECK (public.is_ulid(id)),
    CONSTRAINT placements_scope_nonempty CHECK ((scope_area_id <> ''::text))
);


--
-- Name: principals; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.principals (
    id text NOT NULL,
    kind text NOT NULL,
    display_name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT principals_display_name_nonempty CHECK ((display_name <> ''::text)),
    CONSTRAINT principals_id_ulid CHECK (public.is_ulid(id)),
    CONSTRAINT principals_kind CHECK ((kind = ANY (ARRAY['user'::text, 'agent'::text, 'service'::text])))
);


--
-- Name: record_adoption_targets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.record_adoption_targets (
    record_id text NOT NULL,
    revision bigint NOT NULL,
    ordinal bigint NOT NULL,
    target_id text NOT NULL
);


--
-- Name: record_memberships; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.record_memberships (
    record_id text NOT NULL,
    revision bigint NOT NULL,
    area_id text NOT NULL
);


--
-- Name: records; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.records (
    id text NOT NULL,
    kind text NOT NULL,
    created_seq bigint NOT NULL,
    CONSTRAINT records_id_ulid CHECK (public.is_ulid(id)),
    CONSTRAINT records_kind CHECK ((kind = ANY (ARRAY['interest'::text, 'inquiry'::text, 'possibility'::text, 'outcome'::text, 'strategy'::text, 'commitment'::text])))
);


--
-- Name: refs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.refs (
    id text NOT NULL,
    uri text NOT NULL,
    locator text DEFAULT ''::text NOT NULL,
    created_seq bigint NOT NULL,
    CONSTRAINT refs_id_ulid CHECK (public.is_ulid(id)),
    CONSTRAINT refs_uri_nonempty CHECK ((uri <> ''::text))
);


--
-- Name: relations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.relations (
    id text NOT NULL,
    kind text NOT NULL,
    source_type text NOT NULL,
    source_id text NOT NULL,
    target_type text NOT NULL,
    target_id text NOT NULL,
    created_seq bigint NOT NULL,
    CONSTRAINT relations_endpoint_types CHECK (((source_type = ANY (ARRAY['record'::text, 'contribution'::text, 'assessment'::text, 'reference'::text])) AND (target_type = ANY (ARRAY['record'::text, 'contribution'::text])))),
    CONSTRAINT relations_id_ulid CHECK (public.is_ulid(id)),
    CONSTRAINT relations_kind CHECK ((kind = ANY (ARRAY['relates_to'::text, 'informs'::text, 'inspires'::text, 'supports'::text, 'challenges'::text, 'advances'::text, 'supersedes'::text, 'precedes'::text]))),
    CONSTRAINT relations_no_self_link CHECK ((NOT ((source_type = target_type) AND (source_id = target_id)))),
    CONSTRAINT relations_relates_to_canonical CHECK (((kind <> 'relates_to'::text) OR (ROW(source_type, source_id) < ROW(target_type, target_id))))
);


--
-- Name: schema_floor; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.schema_floor (
    singleton boolean DEFAULT true NOT NULL,
    version bigint NOT NULL,
    CONSTRAINT schema_floor_singleton CHECK (singleton)
);


--
-- Name: source_links; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.source_links (
    owner_type text NOT NULL,
    owner_id text NOT NULL,
    owner_revision bigint NOT NULL,
    role text NOT NULL,
    ordinal bigint NOT NULL,
    ref_id text NOT NULL,
    ref_revision bigint NOT NULL,
    locator text DEFAULT ''::text NOT NULL,
    source_time timestamp with time zone,
    CONSTRAINT source_links_owner_type CHECK ((owner_type = ANY (ARRAY['area'::text, 'record'::text, 'reference'::text, 'contribution'::text, 'decision'::text, 'assessment'::text, 'relation'::text, 'placement'::text, 'changeset'::text]))),
    CONSTRAINT source_links_role CHECK ((role = ANY (ARRAY['provenance'::text, 'authority'::text])))
);


--
-- Name: allocations allocations_identity_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.allocations
    ADD CONSTRAINT allocations_identity_key UNIQUE (id, commitment_id);


--
-- Name: allocations allocations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.allocations
    ADD CONSTRAINT allocations_pkey PRIMARY KEY (id);


--
-- Name: area_versions area_versions_no_overlap; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.area_versions
    ADD CONSTRAINT area_versions_no_overlap EXCLUDE USING gist (area_id WITH =, int8range(valid_from, valid_to) WITH &&);


--
-- Name: area_versions area_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.area_versions
    ADD CONSTRAINT area_versions_pkey PRIMARY KEY (area_id, revision);


--
-- Name: areas areas_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.areas
    ADD CONSTRAINT areas_pkey PRIMARY KEY (id);


--
-- Name: assessment_versions assessment_versions_no_overlap; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessment_versions
    ADD CONSTRAINT assessment_versions_no_overlap EXCLUDE USING gist (assessment_id WITH =, int8range(valid_from, valid_to) WITH &&);


--
-- Name: assessment_versions assessment_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessment_versions
    ADD CONSTRAINT assessment_versions_pkey PRIMARY KEY (assessment_id, revision);


--
-- Name: assessments assessments_identity_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessments
    ADD CONSTRAINT assessments_identity_key UNIQUE (id, outcome_id);


--
-- Name: assessments assessments_one_replacement; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessments
    ADD CONSTRAINT assessments_one_replacement UNIQUE (supersedes_id);


--
-- Name: assessments assessments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessments
    ADD CONSTRAINT assessments_pkey PRIMARY KEY (id);


--
-- Name: changeset_entries changeset_entries_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.changeset_entries
    ADD CONSTRAINT changeset_entries_pkey PRIMARY KEY (seq, ordinal);


--
-- Name: changeset_entries changeset_entries_resource_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.changeset_entries
    ADD CONSTRAINT changeset_entries_resource_key UNIQUE (seq, resource_type, resource_id);


--
-- Name: changesets changesets_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.changesets
    ADD CONSTRAINT changesets_id_key UNIQUE (id);


--
-- Name: changesets changesets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.changesets
    ADD CONSTRAINT changesets_pkey PRIMARY KEY (seq);


--
-- Name: commitment_allocations commitment_allocations_ordinal; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.commitment_allocations
    ADD CONSTRAINT commitment_allocations_ordinal UNIQUE (record_id, revision, ordinal);


--
-- Name: commitment_allocations commitment_allocations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.commitment_allocations
    ADD CONSTRAINT commitment_allocations_pkey PRIMARY KEY (record_id, revision, allocation_id);


--
-- Name: commitment_authority_decisions commitment_authority_decisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.commitment_authority_decisions
    ADD CONSTRAINT commitment_authority_decisions_pkey PRIMARY KEY (record_id, revision, ordinal);


--
-- Name: commitment_authority_decisions commitment_authority_decisions_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.commitment_authority_decisions
    ADD CONSTRAINT commitment_authority_decisions_unique UNIQUE (record_id, revision, decision_id);


--
-- Name: contribution_versions contribution_versions_no_overlap; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contribution_versions
    ADD CONSTRAINT contribution_versions_no_overlap EXCLUDE USING gist (contribution_id WITH =, int8range(valid_from, valid_to) WITH &&);


--
-- Name: contribution_versions contribution_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contribution_versions
    ADD CONSTRAINT contribution_versions_pkey PRIMARY KEY (contribution_id, revision);


--
-- Name: contributions contributions_identity_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contributions
    ADD CONSTRAINT contributions_identity_key UNIQUE (id, record_id);


--
-- Name: contributions contributions_one_replacement; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contributions
    ADD CONSTRAINT contributions_one_replacement UNIQUE (supersedes_id);


--
-- Name: contributions contributions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contributions
    ADD CONSTRAINT contributions_pkey PRIMARY KEY (id);


--
-- Name: decision_affected_records decision_affected_records_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decision_affected_records
    ADD CONSTRAINT decision_affected_records_pkey PRIMARY KEY (decision_id, revision, ordinal);


--
-- Name: decision_affected_records decision_affected_records_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decision_affected_records
    ADD CONSTRAINT decision_affected_records_unique UNIQUE (decision_id, revision, record_id);


--
-- Name: decision_versions decision_versions_no_overlap; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decision_versions
    ADD CONSTRAINT decision_versions_no_overlap EXCLUDE USING gist (decision_id WITH =, int8range(valid_from, valid_to) WITH &&);


--
-- Name: decision_versions decision_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decision_versions
    ADD CONSTRAINT decision_versions_pkey PRIMARY KEY (decision_id, revision);


--
-- Name: decisions decisions_one_replacement; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decisions
    ADD CONSTRAINT decisions_one_replacement UNIQUE (supersedes_id);


--
-- Name: decisions decisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decisions
    ADD CONSTRAINT decisions_pkey PRIMARY KEY (id);


--
-- Name: external_keys external_keys_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.external_keys
    ADD CONSTRAINT external_keys_pkey PRIMARY KEY (resource_type, namespace, key);


--
-- Name: goose_db_version goose_db_version_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.goose_db_version
    ADD CONSTRAINT goose_db_version_pkey PRIMARY KEY (id);


--
-- Name: idempotency_receipts idempotency_receipts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.idempotency_receipts
    ADD CONSTRAINT idempotency_receipts_pkey PRIMARY KEY (principal_id, procedure, key);


--
-- Name: identities identities_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identities
    ADD CONSTRAINT identities_pkey PRIMARY KEY (scheme, value);


--
-- Name: instance instance_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.instance
    ADD CONSTRAINT instance_pkey PRIMARY KEY (singleton);


--
-- Name: placement_versions placement_versions_no_overlap; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.placement_versions
    ADD CONSTRAINT placement_versions_no_overlap EXCLUDE USING gist (placement_id WITH =, int8range(valid_from, valid_to) WITH &&);


--
-- Name: placement_versions placement_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.placement_versions
    ADD CONSTRAINT placement_versions_pkey PRIMARY KEY (placement_id, revision);


--
-- Name: placements placements_identity_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.placements
    ADD CONSTRAINT placements_identity_key UNIQUE (id, subject_id, scope_key);


--
-- Name: placements placements_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.placements
    ADD CONSTRAINT placements_pkey PRIMARY KEY (id);


--
-- Name: principals principals_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.principals
    ADD CONSTRAINT principals_pkey PRIMARY KEY (id);


--
-- Name: record_adoption_targets record_adoption_targets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_adoption_targets
    ADD CONSTRAINT record_adoption_targets_pkey PRIMARY KEY (record_id, revision, ordinal);


--
-- Name: record_adoption_targets record_adoption_targets_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_adoption_targets
    ADD CONSTRAINT record_adoption_targets_unique UNIQUE (record_id, revision, target_id);


--
-- Name: record_memberships record_memberships_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_memberships
    ADD CONSTRAINT record_memberships_pkey PRIMARY KEY (record_id, revision, area_id);


--
-- Name: record_versions record_versions_no_overlap; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_versions
    ADD CONSTRAINT record_versions_no_overlap EXCLUDE USING gist (record_id WITH =, int8range(valid_from, valid_to) WITH &&);


--
-- Name: record_versions record_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_versions
    ADD CONSTRAINT record_versions_pkey PRIMARY KEY (record_id, revision);


--
-- Name: records records_id_kind_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.records
    ADD CONSTRAINT records_id_kind_key UNIQUE (id, kind);


--
-- Name: records records_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.records
    ADD CONSTRAINT records_pkey PRIMARY KEY (id);


--
-- Name: ref_versions ref_versions_no_overlap; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ref_versions
    ADD CONSTRAINT ref_versions_no_overlap EXCLUDE USING gist (ref_id WITH =, int8range(valid_from, valid_to) WITH &&);


--
-- Name: ref_versions ref_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ref_versions
    ADD CONSTRAINT ref_versions_pkey PRIMARY KEY (ref_id, revision);


--
-- Name: refs refs_identity_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.refs
    ADD CONSTRAINT refs_identity_key UNIQUE (id, uri);


--
-- Name: refs refs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.refs
    ADD CONSTRAINT refs_pkey PRIMARY KEY (id);


--
-- Name: relation_versions relation_versions_no_overlap; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.relation_versions
    ADD CONSTRAINT relation_versions_no_overlap EXCLUDE USING gist (relation_id WITH =, int8range(valid_from, valid_to) WITH &&);


--
-- Name: relation_versions relation_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.relation_versions
    ADD CONSTRAINT relation_versions_pkey PRIMARY KEY (relation_id, revision);


--
-- Name: relations relations_identity_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.relations
    ADD CONSTRAINT relations_identity_key UNIQUE (id, kind, source_type, source_id, target_type, target_id);


--
-- Name: relations relations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.relations
    ADD CONSTRAINT relations_pkey PRIMARY KEY (id);


--
-- Name: schema_floor schema_floor_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.schema_floor
    ADD CONSTRAINT schema_floor_pkey PRIMARY KEY (singleton);


--
-- Name: source_links source_links_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.source_links
    ADD CONSTRAINT source_links_pkey PRIMARY KEY (owner_type, owner_id, owner_revision, role, ordinal);


--
-- Name: allocations_commitment; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX allocations_commitment ON public.allocations USING btree (commitment_id);


--
-- Name: area_versions_current; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX area_versions_current ON public.area_versions USING btree (area_id) WHERE (valid_to IS NULL);


--
-- Name: area_versions_current_parent; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX area_versions_current_parent ON public.area_versions USING btree (parent_id, rank) WHERE (valid_to IS NULL);


--
-- Name: area_versions_validity; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX area_versions_validity ON public.area_versions USING btree (valid_from, valid_to);


--
-- Name: assessment_versions_current; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX assessment_versions_current ON public.assessment_versions USING btree (assessment_id) WHERE (valid_to IS NULL);


--
-- Name: assessment_versions_outcome; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assessment_versions_outcome ON public.assessment_versions USING btree (outcome_id, as_of);


--
-- Name: assessment_versions_search; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assessment_versions_search ON public.assessment_versions USING gin (search);


--
-- Name: assessment_versions_validity; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assessment_versions_validity ON public.assessment_versions USING btree (valid_from, valid_to);


--
-- Name: assessments_outcome; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assessments_outcome ON public.assessments USING btree (outcome_id);


--
-- Name: changeset_entries_resource; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX changeset_entries_resource ON public.changeset_entries USING btree (resource_type, resource_id, seq);


--
-- Name: commitment_allocations_allocation; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX commitment_allocations_allocation ON public.commitment_allocations USING btree (allocation_id);


--
-- Name: commitment_authority_decisions_decision; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX commitment_authority_decisions_decision ON public.commitment_authority_decisions USING btree (decision_id);


--
-- Name: contribution_versions_current; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX contribution_versions_current ON public.contribution_versions USING btree (contribution_id) WHERE (valid_to IS NULL);


--
-- Name: contribution_versions_search; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX contribution_versions_search ON public.contribution_versions USING gin (search);


--
-- Name: contribution_versions_tags; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX contribution_versions_tags ON public.contribution_versions USING gin (tags);


--
-- Name: contribution_versions_validity; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX contribution_versions_validity ON public.contribution_versions USING btree (valid_from, valid_to);


--
-- Name: contributions_record; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX contributions_record ON public.contributions USING btree (record_id, created_seq);


--
-- Name: decision_affected_records_record; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX decision_affected_records_record ON public.decision_affected_records USING btree (record_id);


--
-- Name: decision_versions_current; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX decision_versions_current ON public.decision_versions USING btree (decision_id) WHERE (valid_to IS NULL);


--
-- Name: decision_versions_decision_maker_name; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX decision_versions_decision_maker_name ON public.decision_versions USING btree (decision_maker_name);


--
-- Name: decision_versions_search; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX decision_versions_search ON public.decision_versions USING gin (search);


--
-- Name: decision_versions_validity; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX decision_versions_validity ON public.decision_versions USING btree (valid_from, valid_to);


--
-- Name: external_keys_resource; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX external_keys_resource ON public.external_keys USING btree (resource_type, resource_id);


--
-- Name: identities_principal_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX identities_principal_id ON public.identities USING btree (principal_id);


--
-- Name: placement_versions_current; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX placement_versions_current ON public.placement_versions USING btree (placement_id) WHERE (valid_to IS NULL);


--
-- Name: placement_versions_one_per_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX placement_versions_one_per_scope ON public.placement_versions USING btree (subject_id, scope_key) WHERE ((valid_to IS NULL) AND (NOT removed));


--
-- Name: placement_versions_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX placement_versions_scope ON public.placement_versions USING btree (scope_key, rank, valid_from);


--
-- Name: placement_versions_validity; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX placement_versions_validity ON public.placement_versions USING btree (valid_from, valid_to);


--
-- Name: placements_subject; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX placements_subject ON public.placements USING btree (subject_id);


--
-- Name: record_adoption_targets_target; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX record_adoption_targets_target ON public.record_adoption_targets USING btree (target_id);


--
-- Name: record_memberships_area; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX record_memberships_area ON public.record_memberships USING btree (area_id, record_id, revision);


--
-- Name: record_versions_current; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX record_versions_current ON public.record_versions USING btree (record_id) WHERE (valid_to IS NULL);


--
-- Name: record_versions_kind_state; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX record_versions_kind_state ON public.record_versions USING btree (kind, state, valid_from, valid_to);


--
-- Name: record_versions_search; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX record_versions_search ON public.record_versions USING gin (search);


--
-- Name: record_versions_tags; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX record_versions_tags ON public.record_versions USING gin (tags);


--
-- Name: record_versions_target; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX record_versions_target ON public.record_versions USING btree (commitment_target_id, valid_from, valid_to);


--
-- Name: record_versions_validity; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX record_versions_validity ON public.record_versions USING btree (valid_from, valid_to);


--
-- Name: ref_versions_current; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ref_versions_current ON public.ref_versions USING btree (ref_id) WHERE (valid_to IS NULL);


--
-- Name: ref_versions_search; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ref_versions_search ON public.ref_versions USING gin (search);


--
-- Name: ref_versions_validity; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ref_versions_validity ON public.ref_versions USING btree (valid_from, valid_to);


--
-- Name: refs_uri; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX refs_uri ON public.refs USING btree (uri text_pattern_ops, locator);


--
-- Name: relation_versions_current; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX relation_versions_current ON public.relation_versions USING btree (relation_id) WHERE (valid_to IS NULL);


--
-- Name: relation_versions_one_active; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX relation_versions_one_active ON public.relation_versions USING btree (kind, source_type, source_id, target_type, target_id) WHERE ((valid_to IS NULL) AND (NOT removed));


--
-- Name: relation_versions_validity; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX relation_versions_validity ON public.relation_versions USING btree (valid_from, valid_to);


--
-- Name: relations_source; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX relations_source ON public.relations USING btree (source_type, source_id);


--
-- Name: relations_target; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX relations_target ON public.relations USING btree (target_type, target_id);


--
-- Name: source_links_ref; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX source_links_ref ON public.source_links USING btree (ref_id);


--
-- Name: source_links_source_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX source_links_source_time ON public.source_links USING btree (owner_type, source_time) WHERE (source_time IS NOT NULL);


--
-- Name: allocations allocations_changeset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.allocations
    ADD CONSTRAINT allocations_changeset FOREIGN KEY (created_seq) REFERENCES public.changesets(seq);


--
-- Name: allocations allocations_commitment; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.allocations
    ADD CONSTRAINT allocations_commitment FOREIGN KEY (commitment_id, commitment_kind) REFERENCES public.records(id, kind);


--
-- Name: area_versions area_versions_area; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.area_versions
    ADD CONSTRAINT area_versions_area FOREIGN KEY (area_id) REFERENCES public.areas(id);


--
-- Name: area_versions area_versions_parent; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.area_versions
    ADD CONSTRAINT area_versions_parent FOREIGN KEY (parent_id) REFERENCES public.areas(id);


--
-- Name: area_versions area_versions_valid_from; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.area_versions
    ADD CONSTRAINT area_versions_valid_from FOREIGN KEY (valid_from) REFERENCES public.changesets(seq);


--
-- Name: area_versions area_versions_valid_to; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.area_versions
    ADD CONSTRAINT area_versions_valid_to FOREIGN KEY (valid_to) REFERENCES public.changesets(seq);


--
-- Name: areas areas_changeset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.areas
    ADD CONSTRAINT areas_changeset FOREIGN KEY (created_seq) REFERENCES public.changesets(seq);


--
-- Name: assessment_versions assessment_versions_assessment; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessment_versions
    ADD CONSTRAINT assessment_versions_assessment FOREIGN KEY (assessment_id, outcome_id) REFERENCES public.assessments(id, outcome_id);


--
-- Name: assessment_versions assessment_versions_outcome; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessment_versions
    ADD CONSTRAINT assessment_versions_outcome FOREIGN KEY (outcome_id, outcome_revision) REFERENCES public.record_versions(record_id, revision);


--
-- Name: assessment_versions assessment_versions_valid_from; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessment_versions
    ADD CONSTRAINT assessment_versions_valid_from FOREIGN KEY (valid_from) REFERENCES public.changesets(seq);


--
-- Name: assessment_versions assessment_versions_valid_to; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessment_versions
    ADD CONSTRAINT assessment_versions_valid_to FOREIGN KEY (valid_to) REFERENCES public.changesets(seq);


--
-- Name: assessments assessments_changeset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessments
    ADD CONSTRAINT assessments_changeset FOREIGN KEY (created_seq) REFERENCES public.changesets(seq);


--
-- Name: assessments assessments_outcome; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessments
    ADD CONSTRAINT assessments_outcome FOREIGN KEY (outcome_id) REFERENCES public.records(id);


--
-- Name: assessments assessments_outcome_kind; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessments
    ADD CONSTRAINT assessments_outcome_kind FOREIGN KEY (outcome_id, outcome_kind) REFERENCES public.records(id, kind);


--
-- Name: assessments assessments_same_outcome; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessments
    ADD CONSTRAINT assessments_same_outcome FOREIGN KEY (supersedes_id, outcome_id) REFERENCES public.assessments(id, outcome_id);


--
-- Name: assessments assessments_supersedes; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assessments
    ADD CONSTRAINT assessments_supersedes FOREIGN KEY (supersedes_id) REFERENCES public.assessments(id);


--
-- Name: changeset_entries changeset_entries_changeset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.changeset_entries
    ADD CONSTRAINT changeset_entries_changeset FOREIGN KEY (seq) REFERENCES public.changesets(seq);


--
-- Name: changesets changesets_principal; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.changesets
    ADD CONSTRAINT changesets_principal FOREIGN KEY (principal_id) REFERENCES public.principals(id);


--
-- Name: commitment_allocations commitment_allocations_allocation; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.commitment_allocations
    ADD CONSTRAINT commitment_allocations_allocation FOREIGN KEY (allocation_id, record_id) REFERENCES public.allocations(id, commitment_id);


--
-- Name: commitment_allocations commitment_allocations_version; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.commitment_allocations
    ADD CONSTRAINT commitment_allocations_version FOREIGN KEY (record_id, revision) REFERENCES public.record_versions(record_id, revision);


--
-- Name: commitment_authority_decisions commitment_authority_decisions_decision; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.commitment_authority_decisions
    ADD CONSTRAINT commitment_authority_decisions_decision FOREIGN KEY (decision_id) REFERENCES public.decisions(id);


--
-- Name: commitment_authority_decisions commitment_authority_decisions_version; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.commitment_authority_decisions
    ADD CONSTRAINT commitment_authority_decisions_version FOREIGN KEY (record_id, revision) REFERENCES public.record_versions(record_id, revision);


--
-- Name: contribution_versions contribution_versions_contribution; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contribution_versions
    ADD CONSTRAINT contribution_versions_contribution FOREIGN KEY (contribution_id) REFERENCES public.contributions(id);


--
-- Name: contribution_versions contribution_versions_valid_from; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contribution_versions
    ADD CONSTRAINT contribution_versions_valid_from FOREIGN KEY (valid_from) REFERENCES public.changesets(seq);


--
-- Name: contribution_versions contribution_versions_valid_to; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contribution_versions
    ADD CONSTRAINT contribution_versions_valid_to FOREIGN KEY (valid_to) REFERENCES public.changesets(seq);


--
-- Name: contributions contributions_changeset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contributions
    ADD CONSTRAINT contributions_changeset FOREIGN KEY (created_seq) REFERENCES public.changesets(seq);


--
-- Name: contributions contributions_record; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contributions
    ADD CONSTRAINT contributions_record FOREIGN KEY (record_id) REFERENCES public.records(id);


--
-- Name: contributions contributions_same_record; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contributions
    ADD CONSTRAINT contributions_same_record FOREIGN KEY (supersedes_id, record_id) REFERENCES public.contributions(id, record_id);


--
-- Name: contributions contributions_supersedes; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.contributions
    ADD CONSTRAINT contributions_supersedes FOREIGN KEY (supersedes_id) REFERENCES public.contributions(id);


--
-- Name: decision_affected_records decision_affected_records_record; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decision_affected_records
    ADD CONSTRAINT decision_affected_records_record FOREIGN KEY (record_id) REFERENCES public.records(id);


--
-- Name: decision_affected_records decision_affected_records_version; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decision_affected_records
    ADD CONSTRAINT decision_affected_records_version FOREIGN KEY (decision_id, revision) REFERENCES public.decision_versions(decision_id, revision);


--
-- Name: decision_versions decision_versions_decision; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decision_versions
    ADD CONSTRAINT decision_versions_decision FOREIGN KEY (decision_id) REFERENCES public.decisions(id);


--
-- Name: decision_versions decision_versions_valid_from; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decision_versions
    ADD CONSTRAINT decision_versions_valid_from FOREIGN KEY (valid_from) REFERENCES public.changesets(seq);


--
-- Name: decision_versions decision_versions_valid_to; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decision_versions
    ADD CONSTRAINT decision_versions_valid_to FOREIGN KEY (valid_to) REFERENCES public.changesets(seq);


--
-- Name: decisions decisions_changeset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decisions
    ADD CONSTRAINT decisions_changeset FOREIGN KEY (created_seq) REFERENCES public.changesets(seq);


--
-- Name: decisions decisions_supersedes; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.decisions
    ADD CONSTRAINT decisions_supersedes FOREIGN KEY (supersedes_id) REFERENCES public.decisions(id);


--
-- Name: external_keys external_keys_changeset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.external_keys
    ADD CONSTRAINT external_keys_changeset FOREIGN KEY (created_seq) REFERENCES public.changesets(seq);


--
-- Name: idempotency_receipts idempotency_receipts_changeset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.idempotency_receipts
    ADD CONSTRAINT idempotency_receipts_changeset FOREIGN KEY (seq) REFERENCES public.changesets(seq);


--
-- Name: idempotency_receipts idempotency_receipts_principal; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.idempotency_receipts
    ADD CONSTRAINT idempotency_receipts_principal FOREIGN KEY (principal_id) REFERENCES public.principals(id);


--
-- Name: identities identities_principal; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identities
    ADD CONSTRAINT identities_principal FOREIGN KEY (principal_id) REFERENCES public.principals(id);


--
-- Name: placement_versions placement_versions_placement; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.placement_versions
    ADD CONSTRAINT placement_versions_placement FOREIGN KEY (placement_id, subject_id, scope_key) REFERENCES public.placements(id, subject_id, scope_key);


--
-- Name: placement_versions placement_versions_valid_from; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.placement_versions
    ADD CONSTRAINT placement_versions_valid_from FOREIGN KEY (valid_from) REFERENCES public.changesets(seq);


--
-- Name: placement_versions placement_versions_valid_to; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.placement_versions
    ADD CONSTRAINT placement_versions_valid_to FOREIGN KEY (valid_to) REFERENCES public.changesets(seq);


--
-- Name: placements placements_changeset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.placements
    ADD CONSTRAINT placements_changeset FOREIGN KEY (created_seq) REFERENCES public.changesets(seq);


--
-- Name: placements placements_scope; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.placements
    ADD CONSTRAINT placements_scope FOREIGN KEY (scope_area_id) REFERENCES public.areas(id);


--
-- Name: placements placements_subject; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.placements
    ADD CONSTRAINT placements_subject FOREIGN KEY (subject_id) REFERENCES public.records(id);


--
-- Name: record_adoption_targets record_adoption_targets_target; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_adoption_targets
    ADD CONSTRAINT record_adoption_targets_target FOREIGN KEY (target_id) REFERENCES public.records(id);


--
-- Name: record_adoption_targets record_adoption_targets_version; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_adoption_targets
    ADD CONSTRAINT record_adoption_targets_version FOREIGN KEY (record_id, revision) REFERENCES public.record_versions(record_id, revision);


--
-- Name: record_memberships record_memberships_area; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_memberships
    ADD CONSTRAINT record_memberships_area FOREIGN KEY (area_id) REFERENCES public.areas(id);


--
-- Name: record_memberships record_memberships_version; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_memberships
    ADD CONSTRAINT record_memberships_version FOREIGN KEY (record_id, revision) REFERENCES public.record_versions(record_id, revision);


--
-- Name: record_versions record_versions_record; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_versions
    ADD CONSTRAINT record_versions_record FOREIGN KEY (record_id, kind) REFERENCES public.records(id, kind);


--
-- Name: record_versions record_versions_target; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_versions
    ADD CONSTRAINT record_versions_target FOREIGN KEY (commitment_target_id) REFERENCES public.records(id);


--
-- Name: record_versions record_versions_valid_from; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_versions
    ADD CONSTRAINT record_versions_valid_from FOREIGN KEY (valid_from) REFERENCES public.changesets(seq);


--
-- Name: record_versions record_versions_valid_to; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.record_versions
    ADD CONSTRAINT record_versions_valid_to FOREIGN KEY (valid_to) REFERENCES public.changesets(seq);


--
-- Name: records records_changeset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.records
    ADD CONSTRAINT records_changeset FOREIGN KEY (created_seq) REFERENCES public.changesets(seq);


--
-- Name: ref_versions ref_versions_ref; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ref_versions
    ADD CONSTRAINT ref_versions_ref FOREIGN KEY (ref_id, uri) REFERENCES public.refs(id, uri);


--
-- Name: ref_versions ref_versions_valid_from; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ref_versions
    ADD CONSTRAINT ref_versions_valid_from FOREIGN KEY (valid_from) REFERENCES public.changesets(seq);


--
-- Name: ref_versions ref_versions_valid_to; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ref_versions
    ADD CONSTRAINT ref_versions_valid_to FOREIGN KEY (valid_to) REFERENCES public.changesets(seq);


--
-- Name: refs refs_changeset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.refs
    ADD CONSTRAINT refs_changeset FOREIGN KEY (created_seq) REFERENCES public.changesets(seq);


--
-- Name: relation_versions relation_versions_relation; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.relation_versions
    ADD CONSTRAINT relation_versions_relation FOREIGN KEY (relation_id, kind, source_type, source_id, target_type, target_id) REFERENCES public.relations(id, kind, source_type, source_id, target_type, target_id);


--
-- Name: relation_versions relation_versions_valid_from; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.relation_versions
    ADD CONSTRAINT relation_versions_valid_from FOREIGN KEY (valid_from) REFERENCES public.changesets(seq);


--
-- Name: relation_versions relation_versions_valid_to; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.relation_versions
    ADD CONSTRAINT relation_versions_valid_to FOREIGN KEY (valid_to) REFERENCES public.changesets(seq);


--
-- Name: relations relations_changeset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.relations
    ADD CONSTRAINT relations_changeset FOREIGN KEY (created_seq) REFERENCES public.changesets(seq);


--
-- Name: source_links source_links_ref; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.source_links
    ADD CONSTRAINT source_links_ref FOREIGN KEY (ref_id, ref_revision) REFERENCES public.ref_versions(ref_id, revision);


--
-- PostgreSQL database dump complete
--


