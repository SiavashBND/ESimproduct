-- +goose Up
CREATE TABLE providers (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind             text        NOT NULL CHECK (kind IN ('goip', 'esim', 'google')),
    name             text        NOT NULL,
    config_encrypted bytea,
    created_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (kind, name)
);

CREATE TABLE devices (
    id                    uuid PRIMARY KEY,                -- generated in app: bound to credentials as AAD
    name                  text        NOT NULL,
    model                 text        NOT NULL DEFAULT '',
    serial                text        NOT NULL DEFAULT '',
    adapter               text        NOT NULL,            -- adapter key (e.g. mock); real GoIP adapter arrives with vendor docs
    host                  text        NOT NULL,
    port                  integer     NOT NULL CHECK (port BETWEEN 1 AND 65535),
    credentials_encrypted bytea,
    status                text        NOT NULL DEFAULT 'unknown' CHECK (status IN ('unknown', 'online', 'offline')),
    firmware              text        NOT NULL DEFAULT '',
    last_seen_at          timestamptz,
    last_error            text        NOT NULL DEFAULT '',
    consecutive_failures  integer     NOT NULL DEFAULT 0,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX devices_name_key ON devices (lower(name));
CREATE UNIQUE INDEX devices_endpoint_key ON devices (lower(host), port);

CREATE TABLE device_ports (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id  uuid        NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    port_no    integer     NOT NULL CHECK (port_no >= 0),
    status     text        NOT NULL DEFAULT 'unknown',
    signal     integer CHECK (signal BETWEEN 0 AND 100),   -- normalized 0..100 by the adapter
    line_id    uuid,                                       -- FK to sim_lines added in phase 3
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (device_id, port_no)
);

CREATE TABLE device_events (
    id         bigserial PRIMARY KEY,
    device_id  uuid        NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    port_no    integer,
    type       text        NOT NULL,
    severity   text        NOT NULL CHECK (severity IN ('info', 'warning', 'error')),
    payload    jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX device_events_device_idx ON device_events (device_id, id DESC);

INSERT INTO permissions (code, description) VALUES
    ('devices:read',  'View devices, ports and events (without network address)'),
    ('devices:write', 'Register, edit, delete and sync devices; see device addresses');

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r JOIN permissions p ON p.code IN ('devices:read', 'devices:write') WHERE r.name IN ('admin', 'operator');
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r JOIN permissions p ON p.code = 'devices:read' WHERE r.name = 'viewer';

-- +goose Down
DELETE FROM permissions WHERE code IN ('devices:read', 'devices:write');
DROP TABLE device_events;
DROP TABLE device_ports;
DROP TABLE devices;
DROP TABLE providers;
