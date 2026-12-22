-- 管理驾驶舱运行指标与连接池历史采样表（MySQL / MariaDB 手动增量脚本）
-- 采样周期与实例心跳一致，用于系统运行状态/连接池趋势图；保留天数可配置（1-7 天，默认 7 天）
CREATE TABLE IF NOT EXISTS t_instance_metric_history (
    id                         VARCHAR(64) PRIMARY KEY,
    instance_id                VARCHAR(128) NOT NULL,
    sampled_at                 BIGINT NOT NULL,
    cpu_percent                DOUBLE,
    system_cpu_percent         DOUBLE,
    load1                      DOUBLE,
    load5                      DOUBLE,
    load15                     DOUBLE,
    mem_alloc_bytes            BIGINT,
    mem_sys_bytes              BIGINT,
    goroutines                 INT,
    io_read_bps                DOUBLE,
    io_write_bps               DOUBLE,
    net_rx_util_percent        DOUBLE,
    net_tx_util_percent        DOUBLE,
    pool_max_open              INT,
    pool_open                  INT,
    pool_in_use                INT,
    pool_idle                  INT,
    pool_wait_count            BIGINT,
    pool_wait_duration_ms      BIGINT,
    mgmt_pool_max_open         INT,
    mgmt_pool_open             INT,
    mgmt_pool_in_use           INT,
    mgmt_pool_idle             INT,
    mgmt_pool_wait_count       BIGINT,
    mgmt_pool_wait_duration_ms BIGINT,
    KEY idx_imh_instance_time (instance_id, sampled_at),
    KEY idx_imh_sampled_at (sampled_at)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

INSERT IGNORE INTO t_system_config (id, config_key, config_value, config_type, remark)
VALUES ('825683877400000022', 'system.metricRetentionDays', '7', 'system', '驾驶舱运行指标历史保留天数（1-7天）');

INSERT IGNORE INTO t_schema_migration (version, description, checksum)
VALUES ('0014_instance_metric_history', 'instance metric history', '');
