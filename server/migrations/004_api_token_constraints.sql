ALTER TABLE api_token DROP CONSTRAINT IF EXISTS api_token_user_id_name_key;
ALTER TABLE api_token ALTER COLUMN name TYPE VARCHAR(64);
CREATE UNIQUE INDEX IF NOT EXISTS uq_api_token_user_active_name
    ON api_token(user_id, lower(name)) WHERE revoked_at IS NULL;
