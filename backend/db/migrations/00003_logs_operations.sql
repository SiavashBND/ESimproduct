-- +goose Up
CREATE TABLE audit_logs (
    id         bigserial PRIMARY KEY,
    actor_id   uuid,                       -- user id or api client id (see actor_type)
    actor_type text        NOT NULL DEFAULT 'user' CHECK (actor_type IN ('user', 'api_client', 'system')),
    action     text        NOT NULL,
    entity     text        NOT NULL,
    entity_id  text        NOT NULL DEFAULT '',
    before     jsonb,
    after      jsonb,
    ip         text        NOT NULL DEFAULT '',
    request_id text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_logs_created_at_idx ON audit_logs (created_at DESC);
CREATE INDEX audit_logs_entity_idx ON audit_logs (entity, entity_id);

CREATE TABLE api_request_logs (
    id         bigserial PRIMARY KEY,
    request_id text        NOT NULL DEFAULT '',
    actor_id   uuid,
    actor_type text        NOT NULL DEFAULT 'anonymous' CHECK (actor_type IN ('user', 'api_client', 'anonymous')),
    method     text        NOT NULL,
    path       text        NOT NULL,
    status     integer     NOT NULL,
    latency_ms integer     NOT NULL,
    ip         text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX api_request_logs_created_at_idx ON api_request_logs (created_at DESC);

CREATE TABLE operations (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind            text        NOT NULL,
    target          text        NOT NULL DEFAULT '',
    idempotency_key text        UNIQUE,
    status          text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),
    attempts        integer     NOT NULL DEFAULT 0,
    result          jsonb,
    error           text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    finished_at     timestamptz
);
CREATE INDEX operations_created_at_idx ON operations (created_at DESC);

-- +goose Down
DROP TABLE operations;
DROP TABLE api_request_logs;
DROP TABLE audit_logs;
