CREATE TABLE mcp_source (
    id BIGSERIAL PRIMARY KEY,
    slug VARCHAR(64) NOT NULL UNIQUE,
    name VARCHAR(128) NOT NULL,
    base_url VARCHAR(512) NOT NULL DEFAULT '',
    kind VARCHAR(32) NOT NULL CHECK (kind IN ('REGISTRY', 'MANUAL', 'IMPORT')),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    last_synced_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO mcp_source (slug, name, base_url, kind) VALUES
    ('official', 'Model Context Protocol Registry', 'https://registry.modelcontextprotocol.io/v0.1', 'REGISTRY'),
    ('manual', '平台手工录入', '', 'MANUAL');

CREATE TABLE mcp_server (
    id BIGSERIAL PRIMARY KEY,
    source_id BIGINT NOT NULL REFERENCES mcp_source(id),
    name VARCHAR(256) NOT NULL UNIQUE,
    server_name VARCHAR(128) NOT NULL,
    title VARCHAR(256) NOT NULL DEFAULT '',
    summary TEXT NOT NULL DEFAULT '',
    repository_url VARCHAR(512) NOT NULL DEFAULT '',
    website_url VARCHAR(512) NOT NULL DEFAULT '',
    latest_version_id BIGINT,
    latest_version VARCHAR(64) NOT NULL DEFAULT '',
    transport VARCHAR(32) NOT NULL DEFAULT 'stdio' CHECK (transport IN ('streamable-http', 'sse', 'stdio')),
    credential_placement VARCHAR(16) NOT NULL DEFAULT 'none' CHECK (credential_placement IN ('header', 'query', 'path', 'env', 'none')),
    credential_mode_hint VARCHAR(16) NOT NULL DEFAULT 'shared' CHECK (credential_mode_hint IN ('shared', 'per_member')),
    auth_kind VARCHAR(32) NOT NULL DEFAULT 'NONE' CHECK (auth_kind IN ('NONE', 'OAUTH', 'BEARER', 'APIKEY_HEADER', 'APIKEY_QUERY', 'APIKEY_PATH', 'APIKEY_ENV')),
    secret_count INTEGER NOT NULL DEFAULT 0,
    url_variables_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    labels_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    requires_secret BOOLEAN NOT NULL DEFAULT FALSE,
    hostable VARCHAR(16) NOT NULL DEFAULT 'yes' CHECK (hostable IN ('yes', 'needs_input', 'desktop_only')),
    hostable_reason VARCHAR(32) NOT NULL DEFAULT '',
    curation_status VARCHAR(16) NOT NULL DEFAULT 'PENDING' CHECK (curation_status IN ('PENDING', 'APPROVED', 'REJECTED', 'DELISTED')),
    tool_count INTEGER NOT NULL DEFAULT 0,
    upstream_status VARCHAR(32) NOT NULL DEFAULT '',
    published_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_mcp_server_curation ON mcp_server(curation_status, updated_at DESC);
CREATE INDEX idx_mcp_server_hostable ON mcp_server(hostable, transport);
CREATE INDEX idx_mcp_server_server_name ON mcp_server(server_name);

CREATE TABLE mcp_server_version (
    id BIGSERIAL PRIMARY KEY,
    server_id BIGINT NOT NULL REFERENCES mcp_server(id) ON DELETE CASCADE,
    version VARCHAR(64) NOT NULL,
    server_json JSONB NOT NULL,
    published_at TIMESTAMPTZ,
    is_latest BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(server_id, version)
);

ALTER TABLE mcp_server ADD CONSTRAINT fk_mcp_server_latest_version FOREIGN KEY (latest_version_id) REFERENCES mcp_server_version(id);
CREATE INDEX idx_mcp_server_version_latest ON mcp_server_version(server_id, is_latest);

CREATE TABLE mcp_server_tool (
    id BIGSERIAL PRIMARY KEY,
    server_id BIGINT NOT NULL REFERENCES mcp_server(id) ON DELETE CASCADE,
    version_id BIGINT NOT NULL REFERENCES mcp_server_version(id) ON DELETE CASCADE,
    tool_name VARCHAR(256) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    input_schema JSONB NOT NULL DEFAULT '{}'::jsonb,
    probed_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    probe_source VARCHAR(16) NOT NULL DEFAULT 'MANUAL' CHECK (probe_source IN ('PROBE', 'MANUAL', 'IMPORT')),
    sort_order INTEGER NOT NULL DEFAULT 0,
    UNIQUE(version_id, tool_name)
);

CREATE TABLE mcp_server_search_document (
    server_id BIGINT PRIMARY KEY REFERENCES mcp_server(id) ON DELETE CASCADE,
    content TEXT NOT NULL DEFAULT '',
    tsv TSVECTOR NOT NULL DEFAULT ''::tsvector,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_mcp_search_tsv ON mcp_server_search_document USING GIN(tsv);

CREATE TABLE mcp_sync_run (
    id BIGSERIAL PRIMARY KEY,
    source_id BIGINT NOT NULL REFERENCES mcp_source(id),
    started_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    finished_at TIMESTAMPTZ,
    status VARCHAR(16) NOT NULL DEFAULT 'RUNNING' CHECK (status IN ('RUNNING', 'OK', 'PARTIAL', 'FAILED')),
    fetched_count INTEGER NOT NULL DEFAULT 0,
    skipped_count INTEGER NOT NULL DEFAULT 0,
    cursor VARCHAR(512) NOT NULL DEFAULT '',
    error VARCHAR(1024) NOT NULL DEFAULT ''
);

CREATE INDEX idx_mcp_sync_run_source ON mcp_sync_run(source_id, started_at DESC);
