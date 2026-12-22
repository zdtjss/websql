-- 管理驾驶舱运行指标与连接池历史采样表
-- 采样周期与实例心跳一致，用于系统运行状态/连接池趋势图；保留天数可配置（1-7 天，默认 7 天）
CREATE TABLE IF NOT EXISTS t_instance_metric_history (
    id                        VARCHAR(64) PRIMARY KEY,
    instance_id               VARCHAR(128) NOT NULL,
    sampled_at                BIGINT NOT NULL,
    cpu_percent               DOUBLE,
    system_cpu_percent        DOUBLE,
    load1                     DOUBLE,
    load5                     DOUBLE,
    load15                    DOUBLE,
    mem_alloc_bytes           BIGINT,
    mem_sys_bytes             BIGINT,
    goroutines                INTEGER,
    io_read_bps               DOUBLE,
    io_write_bps              DOUBLE,
    net_rx_util_percent       DOUBLE,
    net_tx_util_percent       DOUBLE,
    pool_max_open             INTEGER,
    pool_open                 INTEGER,
    pool_in_use               INTEGER,
    pool_idle                 INTEGER,
    pool_wait_count           BIGINT,
    pool_wait_duration_ms     BIGINT,
    mgmt_pool_max_open        INTEGER,
    mgmt_pool_open            INTEGER,
    mgmt_pool_in_use          INTEGER,
    mgmt_pool_idle            INTEGER,
    mgmt_pool_wait_count      BIGINT,
    mgmt_pool_wait_duration_ms BIGINT
);

CREATE INDEX IF NOT EXISTS idx_imh_instance_time ON t_instance_metric_history(instance_id, sampled_at);
CREATE INDEX IF NOT EXISTS idx_imh_sampled_at ON t_instance_metric_history(sampled_at);

insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000022', 'system.metricRetentionDays', '7', 'system', '驾驶舱运行指标历史保留天数（1-7天）');
