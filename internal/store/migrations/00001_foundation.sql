-- The foundation every other table rests on: identifiers, the instance,
-- principals and their identities, changesets and their commit order,
-- idempotency receipts, external keys, and the compatibility floor.
-- docs/adrs/001-versioned-tables-for-snapshot-reads.md,
-- docs/adrs/002-one-writer-at-a-time.md,
-- docs/adrs/003-identity-and-local-trust.md, and
-- docs/adrs/006-identifiers-and-resource-uris.md are the design.

-- +goose Up

-- Identifiers are ULIDs held as their canonical 26-character Crockford
-- base32 text. The regex is the whole grammar: the first character carries
-- the two spare high bits, so it never exceeds 7.
-- +goose StatementBegin
CREATE FUNCTION is_ulid(candidate text) RETURNS boolean
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
    RETURN candidate ~ '^[0-7][0-9A-HJKMNP-TV-Z]{25}$';
-- +goose StatementEnd

-- A ULID with the same bits as a UUID, which is how the migration mints the
-- instance's identity from PostgreSQL's time-ordered uuidv7().
-- +goose StatementBegin
CREATE FUNCTION ulid_from_uuid(u uuid) RETURNS text
    LANGUAGE plpgsql IMMUTABLE STRICT PARALLEL SAFE AS $$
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
-- +goose StatementEnd

-- The instance: one row, created by this migration, whose ID resource URIs
-- name. Snapshot and restore carry it over; another instance seeded from the
-- same fixture has another.
CREATE TABLE instance (
    singleton  boolean     NOT NULL DEFAULT true,
    id         text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT instance_pkey      PRIMARY KEY (singleton),
    CONSTRAINT instance_singleton CHECK (singleton),
    CONSTRAINT instance_id_ulid   CHECK (is_ulid(id))
);

INSERT INTO instance (id) VALUES (ulid_from_uuid(uuidv7()));

-- Principals are the authenticated writers. An identity maps one
-- transport-presented credential to one principal; mapping is an operator
-- act, never an RPC.
CREATE TABLE principals (
    id           text        NOT NULL,
    kind         text        NOT NULL,
    display_name text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT principals_pkey    PRIMARY KEY (id),
    CONSTRAINT principals_id_ulid CHECK (is_ulid(id)),
    CONSTRAINT principals_kind    CHECK (kind IN ('user', 'agent', 'service')),
    CONSTRAINT principals_display_name_nonempty CHECK (display_name <> '')
);

CREATE TABLE identities (
    scheme       text        NOT NULL,
    value        text        NOT NULL,
    principal_id text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT identities_pkey      PRIMARY KEY (scheme, value),
    CONSTRAINT identities_principal FOREIGN KEY (principal_id) REFERENCES principals (id),
    CONSTRAINT identities_scheme    CHECK (scheme IN ('unix', 'tailscale'))
);

CREATE INDEX identities_principal_id ON identities (principal_id);

-- A changeset's sequence is drawn under the writer lock, so sequence order
-- is commit order and the sequence is the change cursor. Gaps from rolled
-- back transactions are harmless.
CREATE SEQUENCE changeset_seq AS bigint;

CREATE TABLE changesets (
    seq             bigint      NOT NULL,
    id              text        NOT NULL,
    committed_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    principal_id    text        NOT NULL,
    identity_scheme text        NOT NULL,
    client_kind     text        NOT NULL DEFAULT '',
    client_label    text        NOT NULL DEFAULT '',
    rationale       text        NOT NULL DEFAULT '',
    procedure       text        NOT NULL,

    CONSTRAINT changesets_pkey      PRIMARY KEY (seq),
    CONSTRAINT changesets_id_key    UNIQUE (id),
    CONSTRAINT changesets_id_ulid   CHECK (is_ulid(id)),
    CONSTRAINT changesets_principal FOREIGN KEY (principal_id) REFERENCES principals (id),
    CONSTRAINT changesets_client_kind CHECK (client_kind IN ('', 'ui', 'cli', 'mcp', 'seed')),
    CONSTRAINT changesets_identity_scheme CHECK (identity_scheme IN ('unix', 'loopback', 'tailscale'))
);

-- The revisions a changeset wrote, in mutation order.
CREATE TABLE changeset_entries (
    seq            bigint NOT NULL,
    ordinal        bigint    NOT NULL,
    mutation_index bigint    NOT NULL,
    mutation       text   NOT NULL,
    resource_type  text   NOT NULL,
    resource_id    text   NOT NULL,
    revision       bigint    NOT NULL,

    CONSTRAINT changeset_entries_pkey      PRIMARY KEY (seq, ordinal),
    CONSTRAINT changeset_entries_changeset FOREIGN KEY (seq) REFERENCES changesets (seq),
    CONSTRAINT changeset_entries_resource_key UNIQUE (seq, resource_type, resource_id)
);

CREATE INDEX changeset_entries_resource ON changeset_entries (resource_type, resource_id, seq);

-- An exact retry returns the stored response. A receipt is scoped to the
-- authenticated principal and the procedure, and bound to the canonical
-- request by its hash. Receipts are kept indefinitely in the first version.
CREATE TABLE idempotency_receipts (
    principal_id text        NOT NULL,
    procedure    text        NOT NULL,
    key          text        NOT NULL,
    request_hash bytea       NOT NULL,
    response     bytea       NOT NULL,
    seq          bigint,
    created_at   timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT idempotency_receipts_pkey      PRIMARY KEY (principal_id, procedure, key),
    CONSTRAINT idempotency_receipts_principal FOREIGN KEY (principal_id) REFERENCES principals (id),
    CONSTRAINT idempotency_receipts_changeset FOREIGN KEY (seq) REFERENCES changesets (seq),
    CONSTRAINT idempotency_receipts_key_nonempty CHECK (key <> '')
);

-- External keys are unique per resource type and namespace, and stay
-- attached to their resource permanently.
CREATE TABLE external_keys (
    resource_type text   NOT NULL,
    namespace     text   NOT NULL,
    key           text   NOT NULL,
    resource_id   text   NOT NULL,
    created_seq   bigint NOT NULL,

    CONSTRAINT external_keys_pkey      PRIMARY KEY (resource_type, namespace, key),
    CONSTRAINT external_keys_changeset FOREIGN KEY (created_seq) REFERENCES changesets (seq),
    CONSTRAINT external_keys_resource_type CHECK (resource_type IN ('area', 'record', 'reference', 'contribution', 'decision', 'assessment', 'relation', 'placement', 'allocation')),
    CONSTRAINT external_keys_namespace_nonempty CHECK (namespace <> ''),
    CONSTRAINT external_keys_key_nonempty CHECK (key <> '')
);

CREATE INDEX external_keys_resource ON external_keys (resource_type, resource_id);

-- The compatibility floor: the lowest migration a binary must carry to
-- serve this schema. One row; a migration that removes or changes
-- something raises it.
CREATE TABLE schema_floor (
    singleton boolean NOT NULL DEFAULT true,
    version   bigint  NOT NULL,

    CONSTRAINT schema_floor_pkey      PRIMARY KEY (singleton),
    CONSTRAINT schema_floor_singleton CHECK (singleton)
);

INSERT INTO schema_floor (version) VALUES (1);

-- +goose Down

DROP TABLE schema_floor;
DROP TABLE external_keys;
DROP TABLE idempotency_receipts;
DROP TABLE changeset_entries;
DROP TABLE changesets;
DROP SEQUENCE changeset_seq;
DROP TABLE identities;
DROP TABLE principals;
DROP TABLE instance;
DROP FUNCTION ulid_from_uuid(uuid);
DROP FUNCTION is_ulid(text);
