-- +goose Up
CREATE TABLE email_accounts (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             uuid REFERENCES users (id) ON DELETE SET NULL,
    first_name          text        NOT NULL DEFAULT '',
    last_name           text        NOT NULL DEFAULT '',
    email               text        NOT NULL,
    organization_id     uuid REFERENCES organizations (id) ON DELETE SET NULL,
    status              text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'active', 'suspended', 'missing')),
    service_type        text        NOT NULL DEFAULT 'google_workspace',
    provider            text        NOT NULL,           -- adapter key
    provider_account_id text,                           -- user id at the provider
    last_error          text        NOT NULL DEFAULT '',
    synced_at           timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX email_accounts_email_key ON email_accounts (lower(email));
CREATE UNIQUE INDEX email_accounts_provider_id_key ON email_accounts (provider, provider_account_id) WHERE provider_account_id IS NOT NULL;
CREATE INDEX email_accounts_user_idx ON email_accounts (user_id);
CREATE INDEX email_accounts_org_idx ON email_accounts (organization_id);

INSERT INTO permissions (code, description) VALUES
    ('email:read',  'View email accounts'),
    ('email:write', 'Create, edit, suspend and activate email accounts; sync with the provider');
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r JOIN permissions p ON p.code IN ('email:read', 'email:write') WHERE r.name IN ('admin', 'operator');
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r JOIN permissions p ON p.code = 'email:read' WHERE r.name = 'viewer';

-- +goose Down
DELETE FROM permissions WHERE code IN ('email:read', 'email:write');
DROP TABLE email_accounts;
