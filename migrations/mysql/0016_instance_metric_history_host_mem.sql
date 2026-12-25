-- 运行指标历史补充宿主（操作系统）内存采样（MySQL / MariaDB 手动增量脚本）
ALTER TABLE t_instance_metric_history
    ADD COLUMN system_mem_used_bytes BIGINT NULL,
    ADD COLUMN system_mem_total_bytes BIGINT NULL;

INSERT IGNORE INTO t_schema_migration (version, description, checksum)
VALUES ('0016_instance_metric_history_host_mem', 'instance metric history host memory', '');
