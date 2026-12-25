-- 运行指标历史补充容器口径采样：CPU 配额核数、限流次数/时长与网络收发速率
ALTER TABLE t_instance_metric_history ADD COLUMN cpu_limit_cores DOUBLE;
ALTER TABLE t_instance_metric_history ADD COLUMN cpu_throttled_count BIGINT;
ALTER TABLE t_instance_metric_history ADD COLUMN cpu_throttled_ms DOUBLE;
ALTER TABLE t_instance_metric_history ADD COLUMN net_rx_bps DOUBLE;
ALTER TABLE t_instance_metric_history ADD COLUMN net_tx_bps DOUBLE;
