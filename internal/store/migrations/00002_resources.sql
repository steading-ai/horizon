-- Every authorable resource as an identity table, holding what never
-- changes, and a version table, holding one row per revision valid over a
-- range of changeset sequences: from valid_from, the changeset that wrote
-- it, until valid_to, the changeset that replaced it, or while null
-- (docs/adrs/001-versioned-tables-for-snapshot-reads.md). A version row is
-- never changed except to set valid_to once. Child data that belongs to a
-- revision, such as a record's memberships and a commitment's allocations,
-- is keyed by the owning version.
--
-- "Valid at sequence S" is written once per version table, as the
-- <table>_at(S) functions at the end. Uniqueness that applies to current
-- state is a partial unique index over rows whose valid_to is null. The
-- domain checks every rule first; these constraints are the backstop.

-- +goose Up

-- btree_gist lets one exclusion constraint per version table forbid two
-- versions of a resource being valid at the same sequence. It is a trusted
-- extension, so the database owner can create it.
CREATE EXTENSION IF NOT EXISTS btree_gist;

-- The one rule: a version is valid at sequence s when the changeset that
-- wrote it is at or below s and the one that replaced it, if any, is above.
-- Every as-of read uses it, through the <table>_at functions below or
-- directly in a query's WHERE clause.
-- +goose StatementBegin
CREATE FUNCTION is_valid_at(valid_from bigint, valid_to bigint, s bigint) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN valid_from <= s AND (valid_to IS NULL OR valid_to > s);
-- +goose StatementEnd

-- Areas.

CREATE TABLE areas (
    id          text   NOT NULL,
    created_seq bigint NOT NULL,

    CONSTRAINT areas_pkey      PRIMARY KEY (id),
    CONSTRAINT areas_id_ulid   CHECK (is_ulid(id)),
    CONSTRAINT areas_changeset FOREIGN KEY (created_seq) REFERENCES changesets (seq)
);

CREATE TABLE area_versions (
    area_id     text    NOT NULL,
    revision    bigint     NOT NULL,
    valid_from  bigint  NOT NULL,
    valid_to    bigint,
    name        text    NOT NULL,
    description text    NOT NULL DEFAULT '',
    parent_id   text,
    rank        text    COLLATE "C" NOT NULL,
    archived    boolean NOT NULL DEFAULT false,

    CONSTRAINT area_versions_pkey       PRIMARY KEY (area_id, revision),
    CONSTRAINT area_versions_area       FOREIGN KEY (area_id) REFERENCES areas (id),
    CONSTRAINT area_versions_parent     FOREIGN KEY (parent_id) REFERENCES areas (id),
    CONSTRAINT area_versions_valid_from FOREIGN KEY (valid_from) REFERENCES changesets (seq),
    CONSTRAINT area_versions_valid_to   FOREIGN KEY (valid_to) REFERENCES changesets (seq),
    CONSTRAINT area_versions_revision   CHECK (revision > 0),
    CONSTRAINT area_versions_validity   CHECK (valid_to IS NULL OR valid_to > valid_from),
    CONSTRAINT area_versions_no_overlap EXCLUDE USING gist (area_id WITH =, int8range(valid_from, valid_to) WITH &&),
    CONSTRAINT area_versions_name_nonempty CHECK (name <> ''),
    CONSTRAINT area_versions_not_own_parent CHECK (parent_id IS DISTINCT FROM area_id)
);

CREATE UNIQUE INDEX area_versions_current ON area_versions (area_id) WHERE valid_to IS NULL;
CREATE INDEX area_versions_current_parent ON area_versions (parent_id, rank) WHERE valid_to IS NULL;
CREATE INDEX area_versions_validity ON area_versions (valid_from, valid_to);

-- Records.

-- Full-text search covers the fields a person writes and nothing else
-- (docs/api.md §3): a record's title, body, typed descriptive fields, and
-- tags, never its IDs, enum values, or units. The fields are named once, in
-- record_search_fields, which both the stored vectors and the search query's
-- match reporting read.
-- +goose StatementBegin
CREATE FUNCTION record_search_fields(kind text, payload jsonb)
    RETURNS TABLE (field text, value text, ord bigint)
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    BEGIN ATOMIC
        SELECT kind || '.' || f.name, payload ->> f.name, f.n
        FROM unnest(ARRAY['focus', 'question', 'desired_condition', 'approach', 'scope', 'review_condition']) WITH ORDINALITY AS f(name, n)
        WHERE coalesce(payload ->> f.name, '') <> ''
        UNION ALL
        SELECT kind || '.authority_basis.explanation', payload -> 'authority_basis' ->> 'explanation', 10
        WHERE coalesce(payload -> 'authority_basis' ->> 'explanation', '') <> ''
        UNION ALL
        SELECT kind || '.' || a.list || '[' || (e.n - 1)::text || '].' || a.key, e.item ->> a.key, 100 * a.n + e.n
        FROM (VALUES ('criteria', 'description', 1), ('assumptions', 'statement', 2), ('open_questions', 'question', 3)) AS a(list, key, n)
        CROSS JOIN LATERAL jsonb_array_elements(
            CASE WHEN jsonb_typeof(payload -> a.list) = 'array' THEN payload -> a.list ELSE '[]'::jsonb END
        ) WITH ORDINALITY AS e(item, n)
        WHERE coalesce(e.item ->> a.key, '') <> ''
        UNION ALL
        SELECT kind || '.review_conditions[' || (e.n - 1)::text || ']', e.item #>> '{}', 400 + e.n
        FROM jsonb_array_elements(
            CASE WHEN jsonb_typeof(payload -> 'review_conditions') = 'array' THEN payload -> 'review_conditions' ELSE '[]'::jsonb END
        ) WITH ORDINALITY AS e(item, n)
        WHERE coalesce(e.item #>> '{}', '') <> '';
    END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION record_search_text(kind text, payload jsonb) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN coalesce((SELECT string_agg(value, ' ' ORDER BY ord) FROM record_search_fields(kind, payload)), '');
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION observation_search_fields(observations jsonb)
    RETURNS TABLE (field text, value text, ord bigint)
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    BEGIN ATOMIC
        SELECT 'observations[' || (e.n - 1)::text || '].text', e.item ->> 'text', e.n
        FROM jsonb_array_elements(
            CASE WHEN jsonb_typeof(observations) = 'array' THEN observations ELSE '[]'::jsonb END
        ) WITH ORDINALITY AS e(item, n)
        WHERE coalesce(e.item ->> 'text', '') <> '';
    END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION observation_search_text(observations jsonb) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN coalesce((SELECT string_agg(value, ' ' ORDER BY ord) FROM observation_search_fields(observations)), '');
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION tags_search_text(tags text[]) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN coalesce((SELECT string_agg(t, ' ' ORDER BY n) FROM unnest(tags) WITH ORDINALITY AS u(t, n)), '');
-- +goose StatementEnd

-- A search query: one URI is read plainly, since web-search syntax would
-- take its punctuation for operators; any other query takes quotes, or,
-- and a leading minus.
-- +goose StatementBegin
CREATE FUNCTION search_query(query text) RETURNS tsquery
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN CASE WHEN query ~ '^\s*[A-Za-z][A-Za-z0-9+.-]*:\S+\s*$' THEN plainto_tsquery('english', query)
                ELSE websearch_to_tsquery('english', query) END;
-- +goose StatementEnd

-- Any of a search query's terms, for reporting which fields matched: the
-- query's searchable terms with every and and phrase made an or.
-- +goose StatementBegin
CREATE FUNCTION search_any_term(q tsquery) RETURNS tsquery
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    RETURN CASE WHEN querytree(q) IN ('T', '') THEN q
                ELSE to_tsquery('simple', regexp_replace(querytree(q), '&|<[0-9-]+>', '|', 'g')) END;
-- +goose StatementEnd

CREATE TABLE records (
    id          text   NOT NULL,
    kind        text   NOT NULL,
    created_seq bigint NOT NULL,

    CONSTRAINT records_pkey      PRIMARY KEY (id),
    CONSTRAINT records_id_ulid   CHECK (is_ulid(id)),
    CONSTRAINT records_id_kind_key UNIQUE (id, kind),
    CONSTRAINT records_changeset FOREIGN KEY (created_seq) REFERENCES changesets (seq),
    CONSTRAINT records_kind      CHECK (kind IN ('interest', 'inquiry', 'possibility', 'outcome', 'strategy', 'commitment'))
);

-- A record version carries its kind again so the state can be checked
-- against it here. payload holds the typed descriptive fields nothing
-- filters, sorts, joins, or sums on; the fields that are used so are
-- columns.
CREATE TABLE record_versions (
    record_id            text    NOT NULL,
    revision             bigint     NOT NULL,
    valid_from           bigint  NOT NULL,
    valid_to             bigint,
    kind                 text    NOT NULL,
    title                text    NOT NULL,
    body                 text    NOT NULL DEFAULT '',
    state                text    NOT NULL,
    archived             boolean NOT NULL DEFAULT false,
    tags                 text[]  NOT NULL DEFAULT '{}',
    provenance           jsonb   NOT NULL DEFAULT '{}',
    payload              jsonb   NOT NULL DEFAULT '{}',
    outcome_mode         text,
    outcome_scale        text,
    target_date          date,
    commitment_target_id text,
    period_start         timestamptz,
    period_end           timestamptz,
    search               tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('english', title), 'A')
        || setweight(to_tsvector('english', body), 'B')
        || setweight(to_tsvector('english', record_search_text(kind, payload)), 'C')
        || setweight(to_tsvector('english', tags_search_text(tags)), 'D')
    ) STORED,

    CONSTRAINT record_versions_pkey       PRIMARY KEY (record_id, revision),
    CONSTRAINT record_versions_record     FOREIGN KEY (record_id, kind) REFERENCES records (id, kind),
    CONSTRAINT record_versions_target     FOREIGN KEY (commitment_target_id) REFERENCES records (id),
    CONSTRAINT record_versions_valid_from FOREIGN KEY (valid_from) REFERENCES changesets (seq),
    CONSTRAINT record_versions_valid_to   FOREIGN KEY (valid_to) REFERENCES changesets (seq),
    CONSTRAINT record_versions_revision   CHECK (revision > 0),
    CONSTRAINT record_versions_validity   CHECK (valid_to IS NULL OR valid_to > valid_from),
    CONSTRAINT record_versions_no_overlap EXCLUDE USING gist (record_id WITH =, int8range(valid_from, valid_to) WITH &&),
    CONSTRAINT record_versions_title_nonempty CHECK (title <> ''),
    CONSTRAINT record_versions_state CHECK (
        (kind = 'interest' AND state IN ('active', 'dormant', 'retired'))
        OR (kind = 'inquiry' AND state IN ('open', 'paused', 'answered', 'closed'))
        OR (kind = 'possibility' AND state IN ('open', 'set_aside', 'adopted', 'rejected'))
        OR (kind = 'outcome' AND state IN ('proposed', 'pursuing', 'paused', 'achieved', 'retired'))
        OR (kind = 'strategy' AND state IN ('proposed', 'selected', 'superseded', 'retired'))
        OR (kind = 'commitment' AND state IN ('proposed', 'active', 'paused', 'fulfilled', 'withdrawn'))
    ),
    CONSTRAINT record_versions_outcome_has_mode CHECK ((kind = 'outcome') = (outcome_mode IS NOT NULL)),
    CONSTRAINT record_versions_outcome_mode CHECK (outcome_mode IN ('achieve', 'maintain')),
    CONSTRAINT record_versions_outcome_scale CHECK (
        outcome_scale IS NULL OR (kind = 'outcome' AND outcome_scale IN ('ambition', 'goal', 'objective'))
    ),
    CONSTRAINT record_versions_maintain_never_achieved CHECK (NOT (outcome_mode = 'maintain' AND state = 'achieved')),
    CONSTRAINT record_versions_target_date CHECK (target_date IS NULL OR kind = 'outcome'),
    CONSTRAINT record_versions_commitment_target CHECK (
        (kind = 'commitment') = (commitment_target_id IS NOT NULL)
    ),
    CONSTRAINT record_versions_period CHECK (
        (period_start IS NULL AND period_end IS NULL) OR kind = 'commitment'
    ),
    CONSTRAINT record_versions_period_order CHECK (
        period_start IS NULL OR period_end IS NULL OR period_end > period_start
    )
);

CREATE UNIQUE INDEX record_versions_current ON record_versions (record_id) WHERE valid_to IS NULL;
-- As-of reads filter by the validity range, which does not imply valid_to
-- IS NULL, so the filters' indexes carry the range rather than covering
-- only current rows (docs/adrs/001-versioned-tables-for-snapshot-reads.md).
CREATE INDEX record_versions_kind_state ON record_versions (kind, state, valid_from, valid_to);
CREATE INDEX record_versions_target ON record_versions (commitment_target_id, valid_from, valid_to);
CREATE INDEX record_versions_validity ON record_versions (valid_from, valid_to);
CREATE INDEX record_versions_search ON record_versions USING gin (search);
CREATE INDEX record_versions_tags ON record_versions USING gin (tags);

-- A record's area memberships, per revision.
CREATE TABLE record_memberships (
    record_id text NOT NULL,
    revision  bigint  NOT NULL,
    area_id   text NOT NULL,

    CONSTRAINT record_memberships_pkey    PRIMARY KEY (record_id, revision, area_id),
    CONSTRAINT record_memberships_version FOREIGN KEY (record_id, revision) REFERENCES record_versions (record_id, revision),
    CONSTRAINT record_memberships_area    FOREIGN KEY (area_id) REFERENCES areas (id)
);

CREATE INDEX record_memberships_area ON record_memberships (area_id, record_id, revision);

-- A possibility's adoption targets, per revision, in the order given.
CREATE TABLE record_adoption_targets (
    record_id text NOT NULL,
    revision  bigint  NOT NULL,
    ordinal   bigint  NOT NULL,
    target_id text NOT NULL,

    CONSTRAINT record_adoption_targets_pkey    PRIMARY KEY (record_id, revision, ordinal),
    CONSTRAINT record_adoption_targets_version FOREIGN KEY (record_id, revision) REFERENCES record_versions (record_id, revision),
    CONSTRAINT record_adoption_targets_target  FOREIGN KEY (target_id) REFERENCES records (id),
    CONSTRAINT record_adoption_targets_unique  UNIQUE (record_id, revision, target_id)
);

CREATE INDEX record_adoption_targets_target ON record_adoption_targets (target_id);

-- Allocations: an identity per allocation, so its ID and external keys
-- survive revisions of its commitment, and its content per commitment
-- revision.
CREATE TABLE allocations (
    id              text   NOT NULL,
    commitment_id   text   NOT NULL,
    commitment_kind text   NOT NULL DEFAULT 'commitment',
    created_seq     bigint NOT NULL,

    CONSTRAINT allocations_pkey       PRIMARY KEY (id),
    CONSTRAINT allocations_id_ulid    CHECK (is_ulid(id)),
    CONSTRAINT allocations_is_commitment CHECK (commitment_kind = 'commitment'),
    CONSTRAINT allocations_commitment FOREIGN KEY (commitment_id, commitment_kind) REFERENCES records (id, kind),
    CONSTRAINT allocations_identity_key UNIQUE (id, commitment_id),
    CONSTRAINT allocations_changeset  FOREIGN KEY (created_seq) REFERENCES changesets (seq)
);

CREATE INDEX allocations_commitment ON allocations (commitment_id);

CREATE TABLE commitment_allocations (
    record_id     text        NOT NULL,
    revision      bigint         NOT NULL,
    allocation_id text        NOT NULL,
    ordinal       bigint         NOT NULL,
    resource      text        NOT NULL,
    amount        numeric,
    unit          text        NOT NULL,
    intent        text        NOT NULL,
    period_start  timestamptz,
    period_end    timestamptz,

    CONSTRAINT commitment_allocations_pkey       PRIMARY KEY (record_id, revision, allocation_id),
    CONSTRAINT commitment_allocations_version    FOREIGN KEY (record_id, revision) REFERENCES record_versions (record_id, revision),
    CONSTRAINT commitment_allocations_allocation FOREIGN KEY (allocation_id, record_id) REFERENCES allocations (id, commitment_id),
    CONSTRAINT commitment_allocations_ordinal    UNIQUE (record_id, revision, ordinal),
    CONSTRAINT commitment_allocations_resource_nonempty CHECK (resource <> ''),
    CONSTRAINT commitment_allocations_unit_nonempty CHECK (unit <> ''),
    CONSTRAINT commitment_allocations_amount     CHECK (amount >= 0 AND amount <> 'NaN' AND amount < 'Infinity'),
    CONSTRAINT commitment_allocations_intent     CHECK (intent IN ('target', 'limit')),
    CONSTRAINT commitment_allocations_period_order CHECK (
        period_start IS NULL OR period_end IS NULL OR period_end > period_start
    )
);

CREATE INDEX commitment_allocations_allocation ON commitment_allocations (allocation_id);

-- References. The uri and locator are a reference's identity, so they live
-- on the identity row; "references" itself is a reserved word.

CREATE TABLE refs (
    id          text   NOT NULL,
    uri         text   NOT NULL,
    locator     text   NOT NULL DEFAULT '',
    created_seq bigint NOT NULL,

    CONSTRAINT refs_pkey         PRIMARY KEY (id),
    CONSTRAINT refs_id_ulid      CHECK (is_ulid(id)),
    CONSTRAINT refs_changeset    FOREIGN KEY (created_seq) REFERENCES changesets (seq),
    CONSTRAINT refs_uri_nonempty CHECK (uri <> ''),
    CONSTRAINT refs_identity_key UNIQUE (id, uri)
);

CREATE INDEX refs_uri ON refs (uri text_pattern_ops, locator);

CREATE TABLE ref_versions (
    ref_id         text    NOT NULL,
    revision       bigint     NOT NULL,
    valid_from     bigint  NOT NULL,
    valid_to       bigint,
    uri            text    NOT NULL,
    label          text    NOT NULL DEFAULT '',
    type_hint      text    NOT NULL DEFAULT '',
    excerpt        text    NOT NULL DEFAULT '',
    source_time    timestamptz,
    pinned_version text    NOT NULL DEFAULT '',
    archived       boolean NOT NULL DEFAULT false,
    provenance     jsonb   NOT NULL DEFAULT '{}',
    search         tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('english', label), 'A')
        || setweight(to_tsvector('english', excerpt), 'B')
        || setweight(to_tsvector('simple', uri), 'C')
    ) STORED,

    CONSTRAINT ref_versions_pkey       PRIMARY KEY (ref_id, revision),
    CONSTRAINT ref_versions_ref        FOREIGN KEY (ref_id, uri) REFERENCES refs (id, uri),
    CONSTRAINT ref_versions_valid_from FOREIGN KEY (valid_from) REFERENCES changesets (seq),
    CONSTRAINT ref_versions_valid_to   FOREIGN KEY (valid_to) REFERENCES changesets (seq),
    CONSTRAINT ref_versions_revision   CHECK (revision > 0),
    CONSTRAINT ref_versions_validity   CHECK (valid_to IS NULL OR valid_to > valid_from),
    CONSTRAINT ref_versions_no_overlap EXCLUDE USING gist (ref_id WITH =, int8range(valid_from, valid_to) WITH &&)
);

CREATE UNIQUE INDEX ref_versions_current ON ref_versions (ref_id) WHERE valid_to IS NULL;
CREATE INDEX ref_versions_validity ON ref_versions (valid_from, valid_to);
CREATE INDEX ref_versions_search ON ref_versions USING gin (search);

-- Contributions, decisions, and assessments are historical: each is
-- written once, and a correction is a new resource whose supersedes_id
-- names the old one. At most one immediate replacement each.

CREATE TABLE contributions (
    id            text   NOT NULL,
    record_id     text   NOT NULL,
    supersedes_id text,
    created_seq   bigint NOT NULL,

    CONSTRAINT contributions_pkey       PRIMARY KEY (id),
    CONSTRAINT contributions_id_ulid    CHECK (is_ulid(id)),
    CONSTRAINT contributions_record     FOREIGN KEY (record_id) REFERENCES records (id),
    CONSTRAINT contributions_supersedes FOREIGN KEY (supersedes_id) REFERENCES contributions (id),
    CONSTRAINT contributions_changeset  FOREIGN KEY (created_seq) REFERENCES changesets (seq),
    CONSTRAINT contributions_one_replacement UNIQUE (supersedes_id),
    CONSTRAINT contributions_not_own_replacement CHECK (supersedes_id <> id),
    CONSTRAINT contributions_identity_key UNIQUE (id, record_id),
    -- A correction is attached to the same record as what it replaces.
    CONSTRAINT contributions_same_record FOREIGN KEY (supersedes_id, record_id) REFERENCES contributions (id, record_id)
);

CREATE INDEX contributions_record ON contributions (record_id, created_seq);

CREATE TABLE contribution_versions (
    contribution_id text   NOT NULL,
    revision        bigint    NOT NULL,
    valid_from      bigint NOT NULL,
    valid_to        bigint,
    kind            text   NOT NULL,
    body            text   NOT NULL,
    provenance      jsonb  NOT NULL DEFAULT '{}',
    tags            text[] NOT NULL DEFAULT '{}',
    search          tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('english', body), 'B')
        || setweight(to_tsvector('english', tags_search_text(tags)), 'D')
    ) STORED,

    CONSTRAINT contribution_versions_pkey         PRIMARY KEY (contribution_id, revision),
    CONSTRAINT contribution_versions_contribution FOREIGN KEY (contribution_id) REFERENCES contributions (id),
    CONSTRAINT contribution_versions_valid_from   FOREIGN KEY (valid_from) REFERENCES changesets (seq),
    CONSTRAINT contribution_versions_valid_to     FOREIGN KEY (valid_to) REFERENCES changesets (seq),
    CONSTRAINT contribution_versions_revision     CHECK (revision > 0),
    CONSTRAINT contribution_versions_validity     CHECK (valid_to IS NULL OR valid_to > valid_from),
    CONSTRAINT contribution_versions_no_overlap EXCLUDE USING gist (contribution_id WITH =, int8range(valid_from, valid_to) WITH &&),
    CONSTRAINT contribution_versions_kind CHECK (kind IN ('finding', 'observation', 'question', 'reflection', 'synthesis')),
    CONSTRAINT contribution_versions_body_nonempty CHECK (body <> '')
);

CREATE UNIQUE INDEX contribution_versions_current ON contribution_versions (contribution_id) WHERE valid_to IS NULL;
CREATE INDEX contribution_versions_validity ON contribution_versions (valid_from, valid_to);
CREATE INDEX contribution_versions_search ON contribution_versions USING gin (search);
CREATE INDEX contribution_versions_tags ON contribution_versions USING gin (tags);

CREATE TABLE decisions (
    id            text   NOT NULL,
    supersedes_id text,
    created_seq   bigint NOT NULL,

    CONSTRAINT decisions_pkey       PRIMARY KEY (id),
    CONSTRAINT decisions_id_ulid    CHECK (is_ulid(id)),
    CONSTRAINT decisions_supersedes FOREIGN KEY (supersedes_id) REFERENCES decisions (id),
    CONSTRAINT decisions_changeset  FOREIGN KEY (created_seq) REFERENCES changesets (seq),
    CONSTRAINT decisions_one_replacement UNIQUE (supersedes_id),
    CONSTRAINT decisions_not_own_replacement CHECK (supersedes_id <> id)
);

CREATE TABLE decision_versions (
    decision_id    text   NOT NULL,
    revision       bigint    NOT NULL,
    valid_from     bigint NOT NULL,
    valid_to       bigint,
    choice         text   NOT NULL,
    rationale      text   NOT NULL DEFAULT '',
    decision_maker jsonb  NOT NULL DEFAULT '{}',
    decision_maker_name text GENERATED ALWAYS AS (decision_maker ->> 'name') STORED,
    provenance     jsonb  NOT NULL DEFAULT '{}',
    decided_at     timestamptz,
    search         tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('english', choice), 'A') || setweight(to_tsvector('english', rationale), 'B')
    ) STORED,

    CONSTRAINT decision_versions_pkey       PRIMARY KEY (decision_id, revision),
    CONSTRAINT decision_versions_decision   FOREIGN KEY (decision_id) REFERENCES decisions (id),
    CONSTRAINT decision_versions_valid_from FOREIGN KEY (valid_from) REFERENCES changesets (seq),
    CONSTRAINT decision_versions_valid_to   FOREIGN KEY (valid_to) REFERENCES changesets (seq),
    CONSTRAINT decision_versions_revision   CHECK (revision > 0),
    CONSTRAINT decision_versions_validity   CHECK (valid_to IS NULL OR valid_to > valid_from),
    CONSTRAINT decision_versions_no_overlap EXCLUDE USING gist (decision_id WITH =, int8range(valid_from, valid_to) WITH &&),
    CONSTRAINT decision_versions_choice_nonempty CHECK (choice <> '')
);

CREATE UNIQUE INDEX decision_versions_current ON decision_versions (decision_id) WHERE valid_to IS NULL;
CREATE INDEX decision_versions_validity ON decision_versions (valid_from, valid_to);
CREATE INDEX decision_versions_search ON decision_versions USING gin (search);
CREATE INDEX decision_versions_decision_maker_name ON decision_versions (decision_maker_name);

-- The records a decision affects, per revision.
CREATE TABLE decision_affected_records (
    decision_id text NOT NULL,
    revision    bigint  NOT NULL,
    ordinal     bigint  NOT NULL,
    record_id   text NOT NULL,

    CONSTRAINT decision_affected_records_pkey    PRIMARY KEY (decision_id, revision, ordinal),
    CONSTRAINT decision_affected_records_version FOREIGN KEY (decision_id, revision) REFERENCES decision_versions (decision_id, revision),
    CONSTRAINT decision_affected_records_record  FOREIGN KEY (record_id) REFERENCES records (id),
    CONSTRAINT decision_affected_records_unique  UNIQUE (decision_id, revision, record_id)
);

CREATE INDEX decision_affected_records_record ON decision_affected_records (record_id);

-- The decisions a commitment revision's authority basis rests on. Its
-- references are source_links with role authority.
CREATE TABLE commitment_authority_decisions (
    record_id   text   NOT NULL,
    revision    bigint NOT NULL,
    ordinal     bigint NOT NULL,
    decision_id text   NOT NULL,

    CONSTRAINT commitment_authority_decisions_pkey     PRIMARY KEY (record_id, revision, ordinal),
    CONSTRAINT commitment_authority_decisions_version  FOREIGN KEY (record_id, revision) REFERENCES record_versions (record_id, revision),
    CONSTRAINT commitment_authority_decisions_decision FOREIGN KEY (decision_id) REFERENCES decisions (id),
    CONSTRAINT commitment_authority_decisions_unique   UNIQUE (record_id, revision, decision_id)
);

CREATE INDEX commitment_authority_decisions_decision ON commitment_authority_decisions (decision_id);

CREATE TABLE assessments (
    id            text   NOT NULL,
    outcome_id    text   NOT NULL,
    outcome_kind  text   NOT NULL DEFAULT 'outcome',
    supersedes_id text,
    created_seq   bigint NOT NULL,

    CONSTRAINT assessments_outcome_is_outcome CHECK (outcome_kind = 'outcome'),
    CONSTRAINT assessments_pkey       PRIMARY KEY (id),
    CONSTRAINT assessments_id_ulid    CHECK (is_ulid(id)),
    CONSTRAINT assessments_outcome    FOREIGN KEY (outcome_id) REFERENCES records (id),
    CONSTRAINT assessments_supersedes FOREIGN KEY (supersedes_id) REFERENCES assessments (id),
    CONSTRAINT assessments_changeset  FOREIGN KEY (created_seq) REFERENCES changesets (seq),
    CONSTRAINT assessments_one_replacement UNIQUE (supersedes_id),
    CONSTRAINT assessments_not_own_replacement CHECK (supersedes_id <> id),
    CONSTRAINT assessments_identity_key UNIQUE (id, outcome_id),
    -- A correction assesses the same outcome as the assessment it replaces.
    CONSTRAINT assessments_same_outcome FOREIGN KEY (supersedes_id, outcome_id) REFERENCES assessments (id, outcome_id),
    -- The assessed record is an outcome.
    CONSTRAINT assessments_outcome_kind FOREIGN KEY (outcome_id, outcome_kind) REFERENCES records (id, kind)
);

CREATE INDEX assessments_outcome ON assessments (outcome_id);

-- An assessment names the outcome revision it assesses, which must exist.
CREATE TABLE assessment_versions (
    assessment_id    text        NOT NULL,
    revision         bigint         NOT NULL,
    valid_from       bigint      NOT NULL,
    valid_to         bigint,
    outcome_id       text        NOT NULL,
    outcome_revision bigint         NOT NULL,
    as_of            timestamptz NOT NULL,
    judgment         text        NOT NULL,
    observations     jsonb       NOT NULL DEFAULT '[]',
    provenance       jsonb       NOT NULL DEFAULT '{}',
    search           tsvector GENERATED ALWAYS AS (to_tsvector('english', observation_search_text(observations))) STORED,

    CONSTRAINT assessment_versions_pkey       PRIMARY KEY (assessment_id, revision),
    CONSTRAINT assessment_versions_assessment FOREIGN KEY (assessment_id, outcome_id) REFERENCES assessments (id, outcome_id),
    CONSTRAINT assessment_versions_outcome    FOREIGN KEY (outcome_id, outcome_revision) REFERENCES record_versions (record_id, revision),
    CONSTRAINT assessment_versions_valid_from FOREIGN KEY (valid_from) REFERENCES changesets (seq),
    CONSTRAINT assessment_versions_valid_to   FOREIGN KEY (valid_to) REFERENCES changesets (seq),
    CONSTRAINT assessment_versions_revision   CHECK (revision > 0),
    CONSTRAINT assessment_versions_validity   CHECK (valid_to IS NULL OR valid_to > valid_from),
    CONSTRAINT assessment_versions_no_overlap EXCLUDE USING gist (assessment_id WITH =, int8range(valid_from, valid_to) WITH &&),
    CONSTRAINT assessment_versions_judgment   CHECK (judgment IN ('unknown', 'not_met', 'partly_met', 'met'))
);

CREATE UNIQUE INDEX assessment_versions_current ON assessment_versions (assessment_id) WHERE valid_to IS NULL;
CREATE INDEX assessment_versions_validity ON assessment_versions (valid_from, valid_to);
CREATE INDEX assessment_versions_outcome ON assessment_versions (outcome_id, as_of);
CREATE INDEX assessment_versions_search ON assessment_versions USING gin (search);

-- Relations. Kind and endpoints never change, so they live on the identity
-- row, and are repeated on the version row so one partial unique index can
-- hold one active relation per normalized kind and endpoints. The domain
-- stores relates_to as its canonical unordered pair.

CREATE TABLE relations (
    id          text   NOT NULL,
    kind        text   NOT NULL,
    source_type text   NOT NULL,
    source_id   text   NOT NULL,
    target_type text   NOT NULL,
    target_id   text   NOT NULL,
    created_seq bigint NOT NULL,

    CONSTRAINT relations_pkey      PRIMARY KEY (id),
    CONSTRAINT relations_id_ulid   CHECK (is_ulid(id)),
    CONSTRAINT relations_changeset FOREIGN KEY (created_seq) REFERENCES changesets (seq),
    CONSTRAINT relations_kind CHECK (kind IN ('relates_to', 'informs', 'inspires', 'supports', 'challenges', 'advances', 'supersedes', 'precedes')),
    CONSTRAINT relations_endpoint_types CHECK (
        source_type IN ('record', 'contribution', 'assessment', 'reference')
        AND target_type IN ('record', 'contribution')
    ),
    CONSTRAINT relations_no_self_link CHECK (NOT (source_type = target_type AND source_id = target_id)),
    -- relates_to is symmetric and stored as its canonical unordered pair.
    CONSTRAINT relations_relates_to_canonical CHECK (
        kind <> 'relates_to' OR (source_type, source_id) < (target_type, target_id)
    ),
    CONSTRAINT relations_identity_key UNIQUE (id, kind, source_type, source_id, target_type, target_id)
);

CREATE INDEX relations_source ON relations (source_type, source_id);
CREATE INDEX relations_target ON relations (target_type, target_id);

CREATE TABLE relation_versions (
    relation_id text    NOT NULL,
    revision    bigint     NOT NULL,
    valid_from  bigint  NOT NULL,
    valid_to    bigint,
    kind        text    NOT NULL,
    source_type text    NOT NULL,
    source_id   text    NOT NULL,
    target_type text    NOT NULL,
    target_id   text    NOT NULL,
    rationale   text    NOT NULL DEFAULT '',
    provenance  jsonb   NOT NULL DEFAULT '{}',
    removed     boolean NOT NULL DEFAULT false,

    CONSTRAINT relation_versions_pkey       PRIMARY KEY (relation_id, revision),
    CONSTRAINT relation_versions_relation   FOREIGN KEY (relation_id, kind, source_type, source_id, target_type, target_id)
        REFERENCES relations (id, kind, source_type, source_id, target_type, target_id),
    CONSTRAINT relation_versions_valid_from FOREIGN KEY (valid_from) REFERENCES changesets (seq),
    CONSTRAINT relation_versions_valid_to   FOREIGN KEY (valid_to) REFERENCES changesets (seq),
    CONSTRAINT relation_versions_revision   CHECK (revision > 0),
    CONSTRAINT relation_versions_validity   CHECK (valid_to IS NULL OR valid_to > valid_from),
    CONSTRAINT relation_versions_no_overlap EXCLUDE USING gist (relation_id WITH =, int8range(valid_from, valid_to) WITH &&)
);

CREATE UNIQUE INDEX relation_versions_current ON relation_versions (relation_id) WHERE valid_to IS NULL;
CREATE UNIQUE INDEX relation_versions_one_active ON relation_versions (kind, source_type, source_id, target_type, target_id)
    WHERE valid_to IS NULL AND NOT removed;
CREATE INDEX relation_versions_validity ON relation_versions (valid_from, valid_to);

-- Planning placements. Subject and scope never change; a removed placement
-- is a tombstone, and a later placement of the same subject and scope is a
-- new one. scope_area_id null is the global scope.

CREATE TABLE placements (
    id            text   NOT NULL,
    subject_id    text   NOT NULL,
    scope_area_id text,
    scope_key     text   GENERATED ALWAYS AS (coalesce(scope_area_id, '')) STORED,
    created_seq   bigint NOT NULL,

    CONSTRAINT placements_pkey      PRIMARY KEY (id),
    CONSTRAINT placements_id_ulid   CHECK (is_ulid(id)),
    CONSTRAINT placements_subject   FOREIGN KEY (subject_id) REFERENCES records (id),
    CONSTRAINT placements_scope     FOREIGN KEY (scope_area_id) REFERENCES areas (id),
    CONSTRAINT placements_changeset FOREIGN KEY (created_seq) REFERENCES changesets (seq),
    CONSTRAINT placements_identity_key UNIQUE (id, subject_id, scope_key),
    CONSTRAINT placements_scope_nonempty CHECK (scope_area_id <> '')
);

CREATE INDEX placements_subject ON placements (subject_id);

CREATE TABLE placement_versions (
    placement_id  text    NOT NULL,
    revision      bigint     NOT NULL,
    valid_from    bigint  NOT NULL,
    valid_to      bigint,
    subject_id    text    NOT NULL,
    scope_area_id text,
    scope_key     text    GENERATED ALWAYS AS (coalesce(scope_area_id, '')) STORED,
    horizon       text,
    rank          text    COLLATE "C" NOT NULL,
    pinned        boolean NOT NULL DEFAULT false,
    removed       boolean NOT NULL DEFAULT false,

    CONSTRAINT placement_versions_pkey       PRIMARY KEY (placement_id, revision),
    CONSTRAINT placement_versions_placement  FOREIGN KEY (placement_id, subject_id, scope_key)
        REFERENCES placements (id, subject_id, scope_key),
    CONSTRAINT placement_versions_valid_from FOREIGN KEY (valid_from) REFERENCES changesets (seq),
    CONSTRAINT placement_versions_valid_to   FOREIGN KEY (valid_to) REFERENCES changesets (seq),
    CONSTRAINT placement_versions_revision   CHECK (revision > 0),
    CONSTRAINT placement_versions_validity   CHECK (valid_to IS NULL OR valid_to > valid_from),
    CONSTRAINT placement_versions_no_overlap EXCLUDE USING gist (placement_id WITH =, int8range(valid_from, valid_to) WITH &&),
    CONSTRAINT placement_versions_horizon_nonempty CHECK (horizon IS NULL OR horizon <> ''),
    CONSTRAINT placement_versions_scope_nonempty CHECK (scope_area_id <> '')
);

CREATE UNIQUE INDEX placement_versions_current ON placement_versions (placement_id) WHERE valid_to IS NULL;
CREATE UNIQUE INDEX placement_versions_one_per_scope ON placement_versions (subject_id, scope_key)
    WHERE valid_to IS NULL AND NOT removed;
CREATE INDEX placement_versions_scope ON placement_versions (scope_key, rank, valid_from);
CREATE INDEX placement_versions_validity ON placement_versions (valid_from, valid_to);

-- Source associations: the references a revision of any resource, or a
-- changeset, cites, with the reference revision current when cited. Kept
-- here rather than in each resource's JSON so a source can be looked up
-- across everything that cites it. A changeset's own sources have
-- owner_revision 0.
CREATE TABLE source_links (
    owner_type     text   NOT NULL,
    owner_id       text   NOT NULL,
    owner_revision bigint    NOT NULL,
    role           text   NOT NULL,
    ordinal        bigint    NOT NULL,
    ref_id         text   NOT NULL,
    ref_revision   bigint    NOT NULL,
    locator        text   NOT NULL DEFAULT '',
    source_time    timestamptz,

    CONSTRAINT source_links_pkey PRIMARY KEY (owner_type, owner_id, owner_revision, role, ordinal),
    CONSTRAINT source_links_ref  FOREIGN KEY (ref_id, ref_revision) REFERENCES ref_versions (ref_id, revision),
    CONSTRAINT source_links_owner_type CHECK (owner_type IN ('area', 'record', 'reference', 'contribution', 'decision', 'assessment', 'relation', 'placement', 'changeset')),
    CONSTRAINT source_links_role CHECK (role IN ('provenance', 'authority'))
);

CREATE INDEX source_links_ref ON source_links (ref_id);
CREATE INDEX source_links_source_time ON source_links (owner_type, source_time) WHERE source_time IS NOT NULL;

-- The version of each resource valid at a changeset sequence: the one rule
-- every snapshot read uses (docs/adrs/001-versioned-tables-for-snapshot-reads.md).
-- A read passes the watermark it obtained, and sees the same rows however
-- many pages later it asks.

-- +goose StatementBegin
CREATE FUNCTION area_versions_at(s bigint) RETURNS SETOF area_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
        SELECT * FROM area_versions WHERE is_valid_at(valid_from, valid_to, s);
    END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION record_versions_at(s bigint) RETURNS SETOF record_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
        SELECT * FROM record_versions WHERE is_valid_at(valid_from, valid_to, s);
    END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION ref_versions_at(s bigint) RETURNS SETOF ref_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
        SELECT * FROM ref_versions WHERE is_valid_at(valid_from, valid_to, s);
    END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION contribution_versions_at(s bigint) RETURNS SETOF contribution_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
        SELECT * FROM contribution_versions WHERE is_valid_at(valid_from, valid_to, s);
    END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION decision_versions_at(s bigint) RETURNS SETOF decision_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
        SELECT * FROM decision_versions WHERE is_valid_at(valid_from, valid_to, s);
    END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION assessment_versions_at(s bigint) RETURNS SETOF assessment_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
        SELECT * FROM assessment_versions WHERE is_valid_at(valid_from, valid_to, s);
    END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION relation_versions_at(s bigint) RETURNS SETOF relation_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
        SELECT * FROM relation_versions WHERE is_valid_at(valid_from, valid_to, s);
    END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION placement_versions_at(s bigint) RETURNS SETOF placement_versions
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
        SELECT * FROM placement_versions WHERE is_valid_at(valid_from, valid_to, s);
    END;
-- +goose StatementEnd

-- The watermark a read binds to: the latest committed changeset. Writers
-- draw sequences under one lock and commit in that order
-- (docs/adrs/002-one-writer-at-a-time.md), so every changeset at or below
-- it is committed.
-- +goose StatementBegin
CREATE FUNCTION head_seq() RETURNS bigint
    LANGUAGE sql STABLE PARALLEL SAFE
    BEGIN ATOMIC
        SELECT coalesce(max(seq), 0) FROM changesets;
    END;
-- +goose StatementEnd

-- +goose Down

DROP FUNCTION head_seq();
DROP FUNCTION placement_versions_at(bigint);
DROP FUNCTION relation_versions_at(bigint);
DROP FUNCTION assessment_versions_at(bigint);
DROP FUNCTION decision_versions_at(bigint);
DROP FUNCTION contribution_versions_at(bigint);
DROP FUNCTION ref_versions_at(bigint);
DROP FUNCTION record_versions_at(bigint);
DROP FUNCTION area_versions_at(bigint);
DROP TABLE source_links;
DROP TABLE commitment_authority_decisions;
DROP TABLE placement_versions;
DROP TABLE placements;
DROP TABLE relation_versions;
DROP TABLE relations;
DROP TABLE assessment_versions;
DROP TABLE assessments;
DROP TABLE decision_affected_records;
DROP TABLE decision_versions;
DROP TABLE decisions;
DROP TABLE contribution_versions;
DROP TABLE contributions;
DROP TABLE ref_versions;
DROP TABLE refs;
DROP TABLE commitment_allocations;
DROP TABLE allocations;
DROP TABLE record_adoption_targets;
DROP TABLE record_memberships;
DROP TABLE record_versions;
DROP TABLE records;
DROP TABLE area_versions;
DROP TABLE areas;
DROP FUNCTION is_valid_at(bigint, bigint, bigint);
DROP EXTENSION IF EXISTS btree_gist;
DROP FUNCTION search_any_term(tsquery);
DROP FUNCTION search_query(text);
DROP FUNCTION tags_search_text(text[]);
DROP FUNCTION observation_search_text(jsonb);
DROP FUNCTION observation_search_fields(jsonb);
DROP FUNCTION record_search_text(text, jsonb);
DROP FUNCTION record_search_fields(text, jsonb);
