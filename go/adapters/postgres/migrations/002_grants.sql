CREATE TABLE grants (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES users (id),
    namespace  text NOT NULL,
    role       text NOT NULL CHECK (role IN ('viewer', 'owner')),
    granted_by uuid NOT NULL REFERENCES users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    -- NULL means that the grant does not end by itself.
    expires_at timestamptz,
    revoked_at timestamptz
);

CREATE INDEX grants_active ON grants (user_id, namespace) WHERE revoked_at IS NULL;

CREATE TABLE audit_events (
    id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id   uuid NOT NULL REFERENCES users (id),
    action    text NOT NULL,
    namespace text NOT NULL,
    pod       text NOT NULL DEFAULT '',
    at        timestamptz NOT NULL,
    details   jsonb NOT NULL DEFAULT '{}'
);

CREATE INDEX audit_events_namespace ON audit_events (namespace, id DESC);
