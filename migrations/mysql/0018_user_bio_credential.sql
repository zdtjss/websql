-- 生物识别（WebAuthn）凭证表：服务端保存公钥、签名计数器等，登录时必须验签（MySQL / MariaDB 手动增量脚本）
CREATE TABLE IF NOT EXISTS t_user_bio_credential (
    id VARCHAR(36) PRIMARY KEY,
    user_id VARCHAR(36) NOT NULL,
    client_type VARCHAR(16) NOT NULL DEFAULT 'pc',
    user_handle VARCHAR(128) NOT NULL DEFAULT '',
    credential_id VARCHAR(1400) NOT NULL,
    credential_id_hash CHAR(64) NOT NULL,
    public_key VARCHAR(2048) NOT NULL,
    algorithm VARCHAR(16) NOT NULL,
    sign_count BIGINT NOT NULL DEFAULT 0,
    transports VARCHAR(128) DEFAULT '',
    is_valid TINYINT NOT NULL DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    UNIQUE KEY uk_bio_credential_hash (credential_id_hash),
    UNIQUE KEY uk_bio_user_client (user_id, client_type)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

INSERT IGNORE INTO t_schema_migration (version, description, checksum)
VALUES ('0018_user_bio_credential', 'user bio credential (webauthn)', '');
