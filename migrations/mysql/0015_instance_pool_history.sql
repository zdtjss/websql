-- 管理驾驶舱连接池历史采样表（MySQL / MariaDB 手动增量脚本）
-- 按连接池记录采样，用于展示高占比连接的独立趋势；保留天数跟随 system.metricRetentionDays（1-7 天）
-- pool_id 为连接 ID（t_conn.id）；名称/类型/版本/所属目录为固定信息，查询时关联 t_conn、t_tree 补齐，不重复存储
CREATE TABLE IF NOT EXISTS t_instance_pool_history (
    id               VARCHAR(64) PRIMARY KEY,
    instance_id      VARCHAR(128) NOT NULL,
    pool_id          VARCHAR(255) NOT NULL,
    sampled_at       BIGINT NOT NULL,
    max_open         INT,
    open_count       INT,
    in_use           INT,
    idle             INT,
    wait_count       BIGINT,
    wait_duration_ms BIGINT,
    KEY idx_iph_instance_time (instance_id, sampled_at),
    KEY idx_iph_sampled_at (sampled_at)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_general_ci;

INSERT IGNORE INTO t_schema_migration (version, description, checksum)
VALUES ('0015_instance_pool_history', 'instance pool history', '');
