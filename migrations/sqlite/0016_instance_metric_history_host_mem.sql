-- 运行指标历史补充宿主（操作系统）内存采样：已用 / 总量
ALTER TABLE t_instance_metric_history ADD COLUMN system_mem_used_bytes BIGINT;
ALTER TABLE t_instance_metric_history ADD COLUMN system_mem_total_bytes BIGINT;
