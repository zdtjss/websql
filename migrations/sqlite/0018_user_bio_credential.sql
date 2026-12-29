-- 生物识别（WebAuthn）凭证表：服务端保存公钥、签名计数器等，登录时必须验签
CREATE TABLE IF NOT EXISTS t_user_bio_credential (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    client_type TEXT NOT NULL DEFAULT 'pc',
    user_handle TEXT NOT NULL DEFAULT '',
    credential_id TEXT NOT NULL,
    credential_id_hash TEXT NOT NULL,
    public_key TEXT NOT NULL,
    algorithm TEXT NOT NULL,
    sign_count INTEGER NOT NULL DEFAULT 0,
    transports TEXT DEFAULT '',
    is_valid INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_bio_credential_hash ON t_user_bio_credential(credential_id_hash);
CREATE UNIQUE INDEX IF NOT EXISTS uk_bio_user_client ON t_user_bio_credential(user_id, client_type);
