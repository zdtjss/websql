-- 基线迁移：管理库初始 schema + 种子数据
-- 等价于原 sqlite3-init.sql，新增 t_schema_migration 版本记录表。
-- 仅在全新库（无任何业务表）时执行；存量库首次接入迁移系统时自动标记为已执行，跳过本脚本。

CREATE TABLE IF NOT EXISTS t_schema_migration (
    version      TEXT PRIMARY KEY,
    description  TEXT,
    checksum     TEXT,
    applied_at   DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS t_conn (
	id BIGINT PRIMARY KEY,
	db_type TEXT,
	parent_id BIGINT,
	name TEXT,
	user TEXT,
	pwd TEXT,
	url TEXT,
	db_schema TEXT,
	db_version TEXT,
	sort_no INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS t_power (
	id TEXT PRIMARY KEY,
	role_id TEXT,
	conn_id TEXT,
	schema_name TEXT,
	table_name TEXT,
	column_name TEXT,
	power_level TEXT
);

CREATE TABLE IF NOT EXISTS t_role (
	id TEXT PRIMARY KEY,
	name TEXT,
	view_classic INTEGER DEFAULT 0,
	allow_modify INTEGER DEFAULT 1,
	ai_allow_modify INTEGER NOT NULL DEFAULT 1,
	is_builtin INTEGER NOT NULL DEFAULT 0,
	is_admin INTEGER NOT NULL DEFAULT 0
);

insert or ignore into t_role (id, name, view_classic, allow_modify, ai_allow_modify, is_builtin, is_admin) values ('825683877266722816', 'admin', 1, 1, 1, 1, 1);

CREATE TABLE IF NOT EXISTS t_tree (
	id TEXT PRIMARY KEY,
	label TEXT,
	parent TEXT,
	sort_no INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS t_user (
	id TEXT PRIMARY KEY,
	login_name TEXT,
	name TEXT,
	pwd TEXT,
	bio TEXT
);

-- 管理员id一定是 825683877312860160 密码是 123456
INSERT OR IGNORE INTO "t_user" ("id", "login_name", "name", "pwd","bio") VALUES ('825683877312860160', 'admin', '管理员', '7b1e916c05c1777392292b5da927983f','');

-- local 用户，用于本地/桌面模式自动登录，密码是 1，属于 admin 角色
INSERT OR IGNORE INTO "t_user" ("id", "login_name", "name", "pwd","bio") VALUES ('825683877312860161', 'local', 'local', '7e2e1f2e1eb71a6f7915a96201237ff0','');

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

CREATE TABLE IF NOT EXISTS t_user_role (
	id TEXT PRIMARY KEY,
	user_id TEXT,
	role_id TEXT
);

INSERT OR IGNORE INTO "t_user_role" ("id", "user_id", "role_id") VALUES ('825683877367386112', '825683877312860160', '825683877266722816');

-- local 用户绑定 admin 角色
INSERT OR IGNORE INTO "t_user_role" ("id", "user_id", "role_id") VALUES ('825683877367386113', '825683877312860161', '825683877266722816');

-- 登录名唯一索引：写入时统一小写，避免 Reader01 与 reader01 并存。
CREATE UNIQUE INDEX IF NOT EXISTS uk_t_user_login_name ON t_user(login_name);

CREATE INDEX IF NOT EXISTS idx_t_user_role_user_id ON t_user_role(user_id);
CREATE INDEX IF NOT EXISTS idx_t_user_role_role_id ON t_user_role(role_id);
CREATE INDEX IF NOT EXISTS idx_t_power_role_id ON t_power(role_id);
CREATE INDEX IF NOT EXISTS idx_t_conn_parent_id ON t_conn(parent_id);

create table if not exists t_backup (
	id text primary key,
	name text,
	conn_id text,
	schema_name text,
	db_type text,
	size_bytes integer default 0,
	backup_type text default 'full',
	encrypted integer default 0,
	created_at text,
	description text,
	status text default 'completed',
	file_path text
);

create table if not exists t_history (
	id varchar(36) primary key,
	user varchar(30),
	conn_id varchar(36),
	operation_type varchar(36),
	exec_time datetime,
	exec_sql text,
	data json
);

CREATE TABLE IF NOT EXISTS t_system_config (
	id varchar(36) primary key,
	config_key varchar(64) not null unique,
	config_value text,
	config_type varchar(32),
	remark text,
	create_time datetime default current_timestamp,
	update_time datetime default current_timestamp
);

CREATE TABLE IF NOT EXISTS t_ai_session (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	title TEXT,
	messages TEXT,
	context TEXT,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS t_audit_log (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	user_name TEXT,
	conn_id TEXT NOT NULL,
	conn_name TEXT,
	schema_name TEXT,
	session_id TEXT,
	sql_text TEXT NOT NULL,
	sql_type TEXT,
	risk_level TEXT,
	status TEXT NOT NULL DEFAULT 'success',
	source TEXT NOT NULL DEFAULT 'sqleditor',
	tool_name TEXT,
	affected_rows INTEGER DEFAULT 0,
	exec_time_ms INTEGER DEFAULT 0,
	exec_time DATETIME DEFAULT CURRENT_TIMESTAMP,
	error_msg TEXT,
	client_ip TEXT
);

CREATE INDEX IF NOT EXISTS idx_audit_user_id ON t_audit_log(user_id);
CREATE INDEX IF NOT EXISTS idx_audit_conn_id ON t_audit_log(conn_id);
CREATE INDEX IF NOT EXISTS idx_audit_exec_time ON t_audit_log(exec_time);
CREATE INDEX IF NOT EXISTS idx_audit_source ON t_audit_log(source);
CREATE INDEX IF NOT EXISTS idx_audit_sql_type ON t_audit_log(sql_type);
CREATE INDEX IF NOT EXISTS idx_audit_risk_level ON t_audit_log(risk_level);
CREATE INDEX IF NOT EXISTS idx_audit_session_id ON t_audit_log(session_id);

insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000001', 'ai.modelList', '[{"id":"model_default_001","provider":"openai","baseUrl":"https://api.openai.com/v1","model":"deepseek-v3.2","apiKey":"","temperature":0.7,"frequencyPenalty":0.5,"presencePenalty":0.3,"maxTokens":0,"enableThinking":false,"isDefault":true}]', 'ai', 'AI 模型配置列表');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000002', 'ai.selectedModelId', 'model_default_001', 'ai', '当前选中的模型ID');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000003', 'system.outterUser', 'http://localhost:8081/nway-system/login/getLoginUser', 'system', '外部用户认证接口 URL');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000004', 'system.allowedIP', '["::1","127.0.0.1"]', 'system', '允许的 IP 地址列表（JSON 格式）');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000005', 'system.defaultHomepage', 'ai', 'system', '默认首页');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000010', 'audit.enabled', 'true', 'audit', '审计日志全局开关');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000011', 'audit.recordQuery', 'false', 'audit', '是否审计只读查询（SELECT/SHOW/DESCRIBE）');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000012', 'audit.recordWrite', 'true', 'audit', '是否审计写操作（INSERT/UPDATE/DELETE）');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000013', 'audit.recordDangerous', 'true', 'audit', '是否审计高风险操作（DROP/TRUNCATE/ALTER）');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000014', 'audit.recordAgentTools', 'true', 'audit', '是否审计 AI Agent 工具调用');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000015', 'audit.recordSQLEditor', 'true', 'audit', '是否审计 SQL 编辑器直接执行');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000016', 'audit.retentionDays', '90', 'audit', '审计日志保留天数');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000017', 'audit.minRiskLevel', 'low', 'audit', '最低记录风险等级（low/medium/high）');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000020', 'ai.roleCapabilityVersion', '2', 'ai', '角色能力版本：1=旧协议，2=支持独立 AI 开关');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000021', 'ai.aiPolicyEnforce', 'true', 'ai', 'AI 写双门槛是否已生效');
insert or ignore into t_system_config (id, config_key, config_value, config_type, remark) values ('825683877400000022', 'system.metricRetentionDays', '7', 'system', '驾驶舱运行指标历史保留天数（1-7天）');

CREATE TABLE IF NOT EXISTS t_prompt (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	content TEXT NOT NULL,
	created_by TEXT,
	role_id TEXT,
	schemas TEXT,
	tables TEXT,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS t_prompt_share (
	id TEXT PRIMARY KEY,
	prompt_id TEXT NOT NULL,
	shared_by TEXT NOT NULL,
	shared_to TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_prompt_share_prompt ON t_prompt_share (prompt_id);
CREATE INDEX IF NOT EXISTS idx_prompt_share_to ON t_prompt_share (shared_to);

-- SQL 收藏夹：支持后端同步、分类、标签、关联连接/Schema
CREATE TABLE IF NOT EXISTS t_sql_snippet (
	id TEXT PRIMARY KEY,
	user_id TEXT,
	title TEXT NOT NULL,
	description TEXT,
	sql_content TEXT NOT NULL,
	category TEXT,
	tags TEXT,
	db_type TEXT,
	conn_id TEXT,
	schema_name TEXT,
	created_at DATETIME,
	updated_at DATETIME
);
CREATE INDEX IF NOT EXISTS idx_snippet_user_id ON t_sql_snippet(user_id);
CREATE INDEX IF NOT EXISTS idx_snippet_category ON t_sql_snippet(category);

-- 监控指标持久化表：存储历史趋势数据，支持按连接/指标/时间范围查询
CREATE TABLE IF NOT EXISTS t_monitor_metric (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	conn_id TEXT NOT NULL,
	metric_name TEXT NOT NULL,
	metric_value DOUBLE NOT NULL,
	collected_at DATETIME NOT NULL,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_monitor_metric_conn_time ON t_monitor_metric(conn_id, collected_at);
CREATE INDEX IF NOT EXISTS idx_monitor_metric_name_time ON t_monitor_metric(metric_name, collected_at);

-- 用户级 KV 存储：持久化前端 localStorage 数据（主题、侧边栏、SQL 草稿、标签页等），
-- 解决桌面模式动态端口导致 localStorage origin 变化数据丢失的问题。按 user_id 隔离。
CREATE TABLE IF NOT EXISTS t_user_storage (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	storage_key TEXT NOT NULL,
	storage_value TEXT,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_user_storage_user_key ON t_user_storage(user_id, storage_key);
CREATE INDEX IF NOT EXISTS idx_user_storage_user_id ON t_user_storage(user_id);

-- 全局权限修订号（单行表）：角色/权限变更与 Revision 同事务提交
CREATE TABLE IF NOT EXISTS t_permission_revision (
    id         INTEGER PRIMARY KEY,
    revision   BIGINT NOT NULL DEFAULT 0,
    updated_at DATETIME
);

INSERT OR IGNORE INTO t_permission_revision (id, revision, updated_at) VALUES (1, 0, CURRENT_TIMESTAMP);

-- 数据脱敏规则：管理员对已授权列配置的数据保护策略
CREATE TABLE IF NOT EXISTS t_data_mask_rule (
    id          TEXT PRIMARY KEY,
    conn_id     TEXT NOT NULL,
    schema_name TEXT NOT NULL DEFAULT '',
    table_name  TEXT NOT NULL,
    column_name TEXT NOT NULL,
    action      TEXT NOT NULL,
    enabled     INTEGER NOT NULL DEFAULT 1,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_data_mask_rule
    ON t_data_mask_rule (conn_id, schema_name, table_name, column_name);

CREATE INDEX IF NOT EXISTS idx_data_mask_rule_conn ON t_data_mask_rule (conn_id);

-- 多实例心跳表：每个实例定期上报自身快照，概览接口据此聚合全部实例运行状态（不含应用版本字段）
CREATE TABLE IF NOT EXISTS t_instance_heartbeat (
    instance_id  TEXT PRIMARY KEY,
    hostname     TEXT,
    addr         TEXT,
    pid          INTEGER,
    mode         TEXT,
    started_at   DATETIME,
    last_seen_at DATETIME,
    metrics      TEXT
);

CREATE INDEX IF NOT EXISTS idx_instance_hb_last_seen ON t_instance_heartbeat(last_seen_at);

-- 全局配置修订号（单行表）：配置写入与修订号递增同事务提交，多实例轮询刷新进程内缓存
CREATE TABLE IF NOT EXISTS t_config_revision (
    id         INTEGER PRIMARY KEY,
    revision   BIGINT NOT NULL DEFAULT 0,
    updated_at DATETIME
);

INSERT OR IGNORE INTO t_config_revision (id, revision, updated_at) VALUES (1, 0, CURRENT_TIMESTAMP);

-- 管理驾驶舱运行指标与连接池历史采样表（保留天数可配置，1-7 天）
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
    system_mem_used_bytes      BIGINT,
    system_mem_total_bytes     BIGINT,
    goroutines                 INTEGER,
    io_read_bps                DOUBLE,
    io_write_bps               DOUBLE,
    net_rx_util_percent        DOUBLE,
    net_tx_util_percent        DOUBLE,
    cpu_limit_cores            DOUBLE,
    cpu_throttled_count        BIGINT,
    cpu_throttled_ms           DOUBLE,
    net_rx_bps                 DOUBLE,
    net_tx_bps                 DOUBLE,
    pool_max_open              INTEGER,
    pool_open                  INTEGER,
    pool_in_use                INTEGER,
    pool_idle                  INTEGER,
    pool_wait_count            BIGINT,
    pool_wait_duration_ms      BIGINT,
    mgmt_pool_max_open         INTEGER,
    mgmt_pool_open             INTEGER,
    mgmt_pool_in_use           INTEGER,
    mgmt_pool_idle             INTEGER,
    mgmt_pool_wait_count       BIGINT,
    mgmt_pool_wait_duration_ms BIGINT
);

CREATE INDEX IF NOT EXISTS idx_imh_instance_time ON t_instance_metric_history(instance_id, sampled_at);
CREATE INDEX IF NOT EXISTS idx_imh_sampled_at ON t_instance_metric_history(sampled_at);

-- 管理驾驶舱连接池历史采样表：按连接池记录采样，用于展示高占比连接的独立趋势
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
