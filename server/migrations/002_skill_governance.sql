CREATE TABLE skill (
    id BIGSERIAL PRIMARY KEY,
    namespace_id BIGINT NOT NULL REFERENCES namespace(id),
    slug VARCHAR(128) NOT NULL,
    display_name VARCHAR(256) NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    owner_id VARCHAR(128) NOT NULL REFERENCES user_account(id),
    source_skill_id BIGINT REFERENCES skill(id),
    visibility VARCHAR(32) NOT NULL CHECK (visibility IN ('PUBLIC', 'NAMESPACE_ONLY', 'PRIVATE')),
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'ARCHIVED')),
    latest_version_id BIGINT,
    hidden BOOLEAN NOT NULL DEFAULT FALSE,
    hidden_at TIMESTAMPTZ,
    hidden_by VARCHAR(128) REFERENCES user_account(id),
    download_count BIGINT NOT NULL DEFAULT 0,
    star_count BIGINT NOT NULL DEFAULT 0,
    rating_avg NUMERIC(3,2) NOT NULL DEFAULT 0,
    rating_count BIGINT NOT NULL DEFAULT 0,
    created_by VARCHAR(128) NOT NULL REFERENCES user_account(id),
    updated_by VARCHAR(128) NOT NULL REFERENCES user_account(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(namespace_id, slug, owner_id)
);

CREATE INDEX idx_skill_namespace_slug ON skill(namespace_id, slug);
CREATE INDEX idx_skill_visibility_status ON skill(visibility, status, hidden);

CREATE TABLE skill_version (
    id BIGSERIAL PRIMARY KEY,
    skill_id BIGINT NOT NULL REFERENCES skill(id) ON DELETE CASCADE,
    version VARCHAR(64) NOT NULL,
    version_sort BIGINT NOT NULL DEFAULT 0,
    changelog TEXT NOT NULL DEFAULT '',
    manifest_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    parsed_metadata_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    status VARCHAR(32) NOT NULL CHECK (status IN ('DRAFT', 'UPLOADED', 'PENDING_REVIEW', 'PUBLISHED', 'REJECTED', 'YANKED')),
    requested_visibility VARCHAR(32) CHECK (requested_visibility IN ('PUBLIC', 'NAMESPACE_ONLY', 'PRIVATE')),
    reject_reason VARCHAR(512),
    published_by VARCHAR(128) REFERENCES user_account(id),
    published_at TIMESTAMPTZ,
    created_by VARCHAR(128) NOT NULL REFERENCES user_account(id),
    file_count INTEGER NOT NULL DEFAULT 0,
    total_size BIGINT NOT NULL DEFAULT 0,
    bundle_key VARCHAR(512),
    bundle_sha256 VARCHAR(64),
    bundle_ready BOOLEAN NOT NULL DEFAULT FALSE,
    download_ready BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(skill_id, version)
);

ALTER TABLE skill ADD CONSTRAINT fk_skill_latest_version FOREIGN KEY (latest_version_id) REFERENCES skill_version(id);
CREATE INDEX idx_skill_version_skill_status ON skill_version(skill_id, status);

CREATE TABLE skill_file (
    id BIGSERIAL PRIMARY KEY,
    skill_version_id BIGINT NOT NULL REFERENCES skill_version(id) ON DELETE CASCADE,
    file_path VARCHAR(512) NOT NULL,
    content_type VARCHAR(128) NOT NULL,
    size_bytes BIGINT NOT NULL,
    sha256 VARCHAR(64) NOT NULL,
    storage_key VARCHAR(512) NOT NULL,
    is_entry_file BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(skill_version_id, file_path)
);

CREATE TABLE skill_tag (
    id BIGSERIAL PRIMARY KEY,
    skill_id BIGINT NOT NULL REFERENCES skill(id) ON DELETE CASCADE,
    tag_name VARCHAR(64) NOT NULL,
    target_version_id BIGINT NOT NULL REFERENCES skill_version(id),
    created_by VARCHAR(128) NOT NULL REFERENCES user_account(id),
    updated_by VARCHAR(128) NOT NULL REFERENCES user_account(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(skill_id, tag_name)
);

CREATE TABLE review_task (
    id BIGSERIAL PRIMARY KEY,
    skill_version_id BIGINT NOT NULL REFERENCES skill_version(id),
    namespace_id BIGINT NOT NULL REFERENCES namespace(id),
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED', 'WITHDRAWN')),
    lock_version INTEGER NOT NULL DEFAULT 1,
    submitted_by VARCHAR(128) NOT NULL REFERENCES user_account(id),
    reviewed_by VARCHAR(128) REFERENCES user_account(id),
    review_comment TEXT,
    submitted_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    reviewed_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX uq_review_task_pending ON review_task(skill_version_id) WHERE status = 'PENDING';
CREATE INDEX idx_review_task_namespace_status ON review_task(namespace_id, status, submitted_at DESC);

CREATE TABLE promotion_request (
    id BIGSERIAL PRIMARY KEY,
    source_skill_id BIGINT NOT NULL REFERENCES skill(id),
    source_version_id BIGINT NOT NULL REFERENCES skill_version(id),
    target_namespace_id BIGINT NOT NULL REFERENCES namespace(id),
    target_skill_id BIGINT REFERENCES skill(id),
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED')),
    lock_version INTEGER NOT NULL DEFAULT 1,
    submitted_by VARCHAR(128) NOT NULL REFERENCES user_account(id),
    reviewed_by VARCHAR(128) REFERENCES user_account(id),
    review_comment TEXT,
    submitted_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    reviewed_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX uq_promotion_request_pending ON promotion_request(source_version_id) WHERE status = 'PENDING';

CREATE TABLE label_definition (
    id BIGSERIAL PRIMARY KEY,
    slug VARCHAR(64) NOT NULL UNIQUE,
    type VARCHAR(32) NOT NULL,
    visible_in_filter BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE label_translation (
    id BIGSERIAL PRIMARY KEY,
    label_id BIGINT NOT NULL REFERENCES label_definition(id) ON DELETE CASCADE,
    locale VARCHAR(16) NOT NULL,
    display_name VARCHAR(128) NOT NULL,
    UNIQUE(label_id, locale)
);

CREATE TABLE skill_label (
    skill_id BIGINT NOT NULL REFERENCES skill(id) ON DELETE CASCADE,
    label_id BIGINT NOT NULL REFERENCES label_definition(id) ON DELETE CASCADE,
    assigned_by VARCHAR(128) NOT NULL REFERENCES user_account(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY(skill_id, label_id)
);

CREATE TABLE skill_report (
    id BIGSERIAL PRIMARY KEY,
    skill_id BIGINT NOT NULL REFERENCES skill(id),
    reporter_id VARCHAR(128) NOT NULL REFERENCES user_account(id),
    reason VARCHAR(64) NOT NULL,
    details TEXT,
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'RESOLVED', 'DISMISSED')),
    disposition VARCHAR(64),
    handled_by VARCHAR(128) REFERENCES user_account(id),
    handle_comment TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    handled_at TIMESTAMPTZ
);

CREATE INDEX idx_skill_report_status ON skill_report(status, created_at DESC);

CREATE TABLE skill_search_document (
    skill_id BIGINT PRIMARY KEY REFERENCES skill(id) ON DELETE CASCADE,
    namespace_slug VARCHAR(64) NOT NULL,
    skill_slug VARCHAR(128) NOT NULL,
    title TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    keywords TEXT NOT NULL DEFAULT '',
    search_vector TSVECTOR NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_skill_search_vector ON skill_search_document USING GIN(search_vector);
