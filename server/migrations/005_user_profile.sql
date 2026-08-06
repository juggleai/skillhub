-- 用户资料变更请求：记录自助修改的申请、机器与人工审核结果。
-- changes / old_values 使用 JSONB 承载一次请求内的多字段变更，形如 {"displayName": "新名字"}。
CREATE TABLE profile_change_request (
    id BIGSERIAL PRIMARY KEY,
    user_id VARCHAR(128) NOT NULL REFERENCES user_account(id) ON DELETE CASCADE,
    changes JSONB NOT NULL,
    old_values JSONB NOT NULL DEFAULT '{}'::jsonb,
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING'
        CHECK (status IN ('PENDING', 'MACHINE_REJECTED', 'APPROVED', 'REJECTED', 'CANCELLED')),
    -- TIPS: 本仓库不提供机器审核实现，该列恒为 SKIPPED，不得写入 PASS/FAIL 伪造审核结论。
    machine_result VARCHAR(32) NOT NULL DEFAULT 'SKIPPED'
        CHECK (machine_result IN ('PASS', 'FAIL', 'SKIPPED')),
    machine_reason TEXT,
    reviewer_id VARCHAR(128) REFERENCES user_account(id),
    review_comment TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    reviewed_at TIMESTAMPTZ
);

CREATE INDEX idx_profile_change_request_user ON profile_change_request(user_id);
CREATE INDEX idx_profile_change_request_status ON profile_change_request(status);
CREATE INDEX idx_profile_change_request_created_at ON profile_change_request(created_at DESC);
CREATE INDEX idx_profile_change_request_changes ON profile_change_request USING GIN (changes);

-- 同一用户至多一条待审请求：提交新申请时既有 PENDING 会被置为 CANCELLED。
CREATE UNIQUE INDEX uq_profile_change_request_pending
    ON profile_change_request(user_id) WHERE status = 'PENDING';
