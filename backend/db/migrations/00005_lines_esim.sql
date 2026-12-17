-- +goose Up
CREATE TABLE operators (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text        NOT NULL,
    country    text        NOT NULL DEFAULT '',   -- ISO 3166-1 alpha-2
    mcc_mnc    text        NOT NULL DEFAULT '',   -- digits only, e.g. 43211
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX operators_name_key ON operators (lower(name));
CREATE UNIQUE INDEX operators_mcc_mnc_key ON operators (mcc_mnc) WHERE mcc_mnc <> '';

CREATE TABLE sim_lines (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    msisdn             text,                       -- E.164 with leading +
    iccid              text,
    type               text        NOT NULL CHECK (type IN ('physical', 'esim')),
    operator_id        uuid REFERENCES operators (id) ON DELETE RESTRICT,
    status             text        NOT NULL DEFAULT 'inactive' CHECK (status IN ('inactive', 'active', 'suspended', 'expired', 'terminated')),
    activated_at       timestamptz,
    expires_at         timestamptz,
    assigned_user_id   uuid REFERENCES users (id) ON DELETE SET NULL,
    expiry_notified_at timestamptz,               -- set once the "expiring soon" warning was recorded
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CHECK (msisdn IS NOT NULL OR iccid IS NOT NULL)
);
CREATE UNIQUE INDEX sim_lines_msisdn_key ON sim_lines (msisdn) WHERE msisdn IS NOT NULL;
CREATE UNIQUE INDEX sim_lines_iccid_key ON sim_lines (iccid) WHERE iccid IS NOT NULL;
CREATE INDEX sim_lines_expires_idx ON sim_lines (expires_at) WHERE expires_at IS NOT NULL;
CREATE INDEX sim_lines_user_idx ON sim_lines (assigned_user_id);

-- a line occupies at most one device port; deleting a line frees the port
ALTER TABLE device_ports ADD CONSTRAINT device_ports_line_fk FOREIGN KEY (line_id) REFERENCES sim_lines (id) ON DELETE SET NULL;
CREATE UNIQUE INDEX device_ports_line_key ON device_ports (line_id) WHERE line_id IS NOT NULL;

CREATE TABLE esim_profiles (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    line_id      uuid        NOT NULL UNIQUE REFERENCES sim_lines (id) ON DELETE CASCADE,
    provider     text        NOT NULL,            -- provider adapter key
    provider_ref text        NOT NULL,            -- profile id at the provider
    state        text        NOT NULL DEFAULT 'unknown' CHECK (state IN ('unknown', 'available', 'active', 'suspended', 'expired')),
    usage        jsonb,                           -- only when the provider exposes usage
    last_error   text        NOT NULL DEFAULT '',
    synced_at    timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider, provider_ref)
);

INSERT INTO permissions (code, description) VALUES
    ('lines:read',  'View operators, SIM/eSIM lines and eSIM profiles'),
    ('lines:write', 'Manage operators and lines, assign them to users and device ports, sync eSIM profiles');
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r JOIN permissions p ON p.code IN ('lines:read', 'lines:write') WHERE r.name IN ('admin', 'operator');
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r JOIN permissions p ON p.code = 'lines:read' WHERE r.name = 'viewer';

-- +goose Down
DELETE FROM permissions WHERE code IN ('lines:read', 'lines:write');
DROP TABLE esim_profiles;
DROP INDEX device_ports_line_key;
ALTER TABLE device_ports DROP CONSTRAINT device_ports_line_fk;
DROP TABLE sim_lines;
DROP TABLE operators;
