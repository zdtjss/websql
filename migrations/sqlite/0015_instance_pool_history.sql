-- 管理驾驶舱连接池历史采样表：按连接池记录采样，用于展示高占比连接的独立趋势
-- 采样周期与运行指标一致，保留天数跟随 system.metricRetentionDays（1-7 天）
-- pool_id 为连接 ID（t_conn.id）；名称/类型/版本/所属目录为固定信息，查询时关联 t_conn、t_tree 补齐，不重复存储
CREATE TABLE IF NOT EXISTS t_instance_pool_history (
    id               VARCHAR(64) PRIMARY KEY,
    instance_id      VARCHAR(128) NOT NULL,
    pool_id          VARCHAR(255) NOT NULL,
    sampled_at       BIGINT NOT NULL,
    max_open         INTEGER,
    open_count       INTEGER,
    in_use           INTEGER,
    idle             INTEGER,
    wait_count       BIGINT,
    wait_duration_ms BIGINT
);

CREATE INDEX IF NOT EXISTS idx_iph_instance_time ON t_instance_pool_history(instance_id, sampled_at);
CREATE INDEX IF NOT EXISTS idx_iph_sampled_at ON t_instance_pool_history(sampled_at);
