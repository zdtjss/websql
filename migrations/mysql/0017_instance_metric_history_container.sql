-- 运行指标历史补充容器口径采样：CPU 配额核数、限流次数/时长与网络收发速率（MySQL / MariaDB 手动增量脚本）
ALTER TABLE t_instance_metric_history
    ADD COLUMN cpu_limit_cores DOUBLE NULL,
    ADD COLUMN cpu_throttled_count BIGINT NULL,
    ADD COLUMN cpu_throttled_ms DOUBLE NULL,
    ADD COLUMN net_rx_bps DOUBLE NULL,
    ADD COLUMN net_tx_bps DOUBLE NULL;

INSERT IGNORE INTO t_schema_migration (version, description, checksum)
VALUES ('0017_instance_metric_history_container', 'instance metric history container metrics', '');
