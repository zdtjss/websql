-- WebSQL 管理库初始化脚本（MySQL 方言）
-- 用于生产环境首次部署，由系统管理员手动执行。
-- 后续 schema 变更通过增量迁移脚本由管理员手动执行，不自动升级。

create table if not exists t_conn (
	id varchar(36) primary key,
	db_type varchar(64),
	parent_id varchar(36),
	name varchar(64),
	user varchar(64),
	pwd varchar(256),
	url varchar(512),
	db_schema varchar(128),
	db_version varchar(64),
	sort_no int not null default 0,
	key idx_t_conn_parent_id (parent_id)
);

create table if not exists t_power (
	id varchar(36) primary key,
	role_id varchar(36),
	conn_id varchar(36),
	schema_name varchar(128),
	table_name varchar(128),
	column_name varchar(128),
	power_level varchar(32),
	key idx_t_power_role_id (role_id)
);

create table if not exists t_role (
	id varchar(36) primary key,
	name varchar(64),
	view_classic integer default 0,
	allow_modify integer default 1,
	ai_allow_modify integer not null default 1,
	is_builtin integer not null default 0,
	is_admin integer not null default 0
);

insert ignore into t_role (id, name, view_classic, allow_modify, ai_allow_modify, is_builtin, is_admin) values ('825683877266722816', 'admin', 1, 1, 1, 1, 1);

create table if not exists t_tree (
	id varchar(36) primary key,
	label varchar(64),
	parent varchar(36),
	sort_no int not null default 0
);

create table if not exists t_user (
	id varchar(36) primary key,
	login_name varchar(64),
	name varchar(64),
	pwd varchar(256),
	bio varchar(512),
	unique key uk_t_user_login_name (login_name)
);

-- 管理员id一定是 825683877312860160 密码是 123456
INSERT IGNORE INTO t_user (id, login_name, name, pwd, bio) VALUES ('825683877312860160', 'admin', '管理员', '7b1e916c05c1777392292b5da927983f','');

-- local 用户，用于本地/桌面模式自动登录，密码是 1，属于 admin 角色
INSERT IGNORE INTO t_user (id, login_name, name, pwd, bio) VALUES ('825683877312860161', 'local', 'local', '7e2e1f2e1eb71a6f7915a96201237ff0','');

-- 生物识别（WebAuthn）凭证表：服务端保存公钥、签名计数器等，登录时必须验签
create table if not exists t_user_bio_credential (
    id varchar(36) primary key,
    user_id varchar(36) not null,
    client_type varchar(16) not null default 'pc',
    user_handle varchar(128) not null default '',
    credential_id varchar(1400) not null,
    credential_id_hash char(64) not null,
    public_key varchar(2048) not null,
    algorithm varchar(16) not null,
    sign_count bigint not null default 0,
    transports varchar(128) default '',
    is_valid tinyint not null default 1,
    created_at datetime default current_timestamp,
    updated_at datetime default current_timestamp on update current_timestamp,
    unique key uk_bio_credential_hash (credential_id_hash),
    unique key uk_bio_user_client (user_id, client_type)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

create table if not exists t_user_role (
	id varchar(36) primary key,
	user_id varchar(36),
	role_id varchar(36),
	key idx_t_user_role_user_id (user_id),
	key idx_t_user_role_role_id (role_id)
);

INSERT IGNORE INTO t_user_role (id, user_id, role_id) VALUES ('825683877367386112', '825683877312860160', '825683877266722816');

-- local 用户绑定 admin 角色
INSERT IGNORE INTO t_user_role (id, user_id, role_id) VALUES ('825683877367386113', '825683877312860161', '825683877266722816');

create table if not exists t_backup (
	id varchar(36) primary key,
	name varchar(128),
	conn_id varchar(36),
	schema_name varchar(128),
	db_type varchar(32),
	size_bytes bigint default 0,
	backup_type varchar(32) default 'full',
	encrypted tinyint default 0,
	created_at datetime,
	description text,
	status varchar(32) default 'completed',
	file_path varchar(512)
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
	create_time TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	update_time TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS t_ai_session (
	id varchar(64) primary key,
	user_id varchar(64) not null,
	title varchar(256),
	messages MEDIUMTEXT,
	context TEXT,
	created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
	INDEX idx_user_id (user_id)
);

CREATE TABLE IF NOT EXISTS t_audit_log (
	id varchar(36) primary key,
	user_id varchar(36) not null,
	user_name varchar(64),
	conn_id varchar(36) not null,
	conn_name varchar(128),
	schema_name varchar(128),
	session_id varchar(128),
	sql_text text not null,
	sql_type varchar(32),
	risk_level varchar(16),
	status varchar(32) not null default 'success',
	source varchar(32) not null default 'sqleditor',
	tool_name varchar(64),
	affected_rows int default 0,
	exec_time_ms int default 0,
	exec_time TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	error_msg text,
	client_ip varchar(64),
	INDEX idx_audit_user_id (user_id),
	INDEX idx_audit_conn_id (conn_id),
	INDEX idx_audit_exec_time (exec_time),
	INDEX idx_audit_source (source),
	INDEX idx_audit_sql_type (sql_type),
	INDEX idx_audit_risk_level (risk_level),
	INDEX idx_audit_session_id (session_id)
);

insert ignore into t_system_config (id, config_key, config_value, config_type, remark) values
('825683877400000001', 'ai.modelList', '[{"id":"model_default_001","provider":"openai","baseUrl":"https://api.openai.com/v1","model":"deepseek-v3.2","apiKey":"","temperature":0.7,"frequencyPenalty":0.5,"presencePenalty":0.3,"maxTokens":0,"enableThinking":false,"isDefault":true}]', 'ai', 'AI 模型配置列表'),
('825683877400000002', 'ai.selectedModelId', 'model_default_001', 'ai', '当前选中的模型ID'),
('825683877400000003', 'system.outterUser', 'http://localhost:8081/nway-system/login/getLoginUser', 'system', '外部用户认证接口 URL'),
('825683877400000006', 'system.allowedIP', '["::1","127.0.0.1"]', 'system', '允许的 IP 地址列表（JSON 格式）'),
('825683877400000007', 'system.defaultHomepage', 'ai', 'system', '默认首页'),
('825683877400000010', 'audit.enabled', 'true', 'audit', '审计日志全局开关'),
('825683877400000011', 'audit.recordQuery', 'false', 'audit', '是否审计只读查询（SELECT/SHOW/DESCRIBE）'),
('825683877400000012', 'audit.recordWrite', 'true', 'audit', '是否审计写操作（INSERT/UPDATE/DELETE）'),
('825683877400000013', 'audit.recordDangerous', 'true', 'audit', '是否审计高风险操作（DROP/TRUNCATE/ALTER）'),
('825683877400000014', 'audit.recordAgentTools', 'true', 'audit', '是否审计 AI Agent 工具调用'),
('825683877400000015', 'audit.recordSQLEditor', 'true', 'audit', '是否审计 SQL 编辑器直接执行'),
('825683877400000016', 'audit.retentionDays', '90', 'audit', '审计日志保留天数'),
('825683877400000017', 'audit.minRiskLevel', 'low', 'audit', '最低记录风险等级（low/medium/high）'),
('825683877400000020', 'ai.roleCapabilityVersion', '2', 'ai', '角色能力版本：1=旧协议，2=支持独立 AI 开关'),
('825683877400000021', 'ai.aiPolicyEnforce', 'true', 'ai', 'AI 写双门槛是否已生效');

CREATE TABLE IF NOT EXISTS t_prompt (
	id varchar(36) primary key,
	title varchar(256) not null,
	content MEDIUMTEXT not null,
	created_by varchar(36),
	role_id varchar(36),
	`schemas` TEXT,
	`tables` TEXT,
	created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS t_prompt_share (
	id varchar(36) primary key,
	prompt_id varchar(36) not null,
	shared_by varchar(36) not null,
	shared_to varchar(36) not null,
	INDEX idx_prompt_id (prompt_id),
	INDEX idx_shared_to (shared_to)
);

-- SQL 收藏夹：支持后端同步、分类、标签、关联连接/Schema
CREATE TABLE IF NOT EXISTS t_sql_snippet (
	id varchar(64) primary key,
	user_id varchar(64),
	title varchar(255) not null,
	description text,
	sql_content text not null,
	category varchar(100),
	tags varchar(500),
	db_type varchar(50),
	conn_id varchar(64),
	schema_name varchar(100),
	created_at datetime,
	updated_at datetime,
	INDEX idx_snippet_user_id (user_id),
	INDEX idx_snippet_category (category)
);

-- 监控指标持久化表：存储历史趋势数据，支持按连接/指标/时间范围查询
CREATE TABLE IF NOT EXISTS t_monitor_metric (
	id BIGINT AUTO_INCREMENT PRIMARY KEY,
	conn_id VARCHAR(64) NOT NULL,
	metric_name VARCHAR(100) NOT NULL,
	metric_value DOUBLE NOT NULL,
	collected_at DATETIME NOT NULL,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	INDEX idx_monitor_metric_conn_time (conn_id, collected_at),
	INDEX idx_monitor_metric_name_time (metric_name, collected_at)
);

-- 用户级 KV 存储：持久化前端 localStorage 数据（主题、侧边栏、SQL 草稿、标签页等），
-- 解决桌面模式动态端口导致 localStorage origin 变化数据丢失的问题。按 user_id 隔离。
CREATE TABLE IF NOT EXISTS t_user_storage (
	id VARCHAR(36) PRIMARY KEY,
	user_id VARCHAR(36) NOT NULL,
	storage_key VARCHAR(128) NOT NULL,
	storage_value MEDIUMTEXT,
	created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
	UNIQUE KEY uk_user_storage_user_key (user_id, storage_key),
	INDEX idx_user_storage_user_id (user_id)
);

-- 迁移版本记录表：记录已执行的增量迁移脚本版本，供系统管理员确认升级状态
CREATE TABLE IF NOT EXISTS t_schema_migration (
    version      VARCHAR(64) PRIMARY KEY,
    description  TEXT,
    checksum     VARCHAR(64),
    applied_at   DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 全量脚本已包含以下增量变更，登记版本避免管理员重复执行导致「列/表已存在」
INSERT IGNORE INTO t_schema_migration (version, description, checksum) VALUES
('0002_ai_allow_modify', 'applied via full init', ''),
('0003_permission_revision', 'applied via full init', ''),
('0004_data_mask_rule', 'applied via full init', ''),
('0005_user_storage_mediumtext', 'applied via full init', ''),
('0012_instance_heartbeat', 'applied via full init', ''),
('0013_config_revision', 'applied via full init', ''),
('0014_instance_metric_history', 'applied via full init', ''),
('0015_instance_pool_history', 'applied via full init', ''),
('0016_instance_metric_history_host_mem', 'applied via full init', ''),
('0018_user_bio_credential', 'applied via full init', '');

-- 全局权限修订号（单行表）：角色/权限变更与 Revision 同事务提交
CREATE TABLE IF NOT EXISTS t_permission_revision (
    id         INT PRIMARY KEY,
    revision   BIGINT NOT NULL DEFAULT 0,
    updated_at DATETIME
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

INSERT IGNORE INTO t_permission_revision (id, revision, updated_at) VALUES (1, 0, NOW());

-- 数据脱敏规则：管理员对已授权列配置的数据保护策略
CREATE TABLE IF NOT EXISTS t_data_mask_rule (
    id          VARCHAR(36) PRIMARY KEY,
    conn_id     VARCHAR(64) NOT NULL,
    schema_name VARCHAR(128) NOT NULL DEFAULT '',
    table_name  VARCHAR(128) NOT NULL,
    column_name VARCHAR(128) NOT NULL,
    action      VARCHAR(16) NOT NULL,
    enabled     TINYINT NOT NULL DEFAULT 1,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
    UNIQUE KEY uk_data_mask_rule (conn_id, schema_name, table_name, column_name),
    KEY idx_data_mask_rule_conn (conn_id)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

-- 多实例心跳表：每个实例定期上报自身快照，概览接口据此聚合全部实例运行状态（不含应用版本字段）
CREATE TABLE IF NOT EXISTS t_instance_heartbeat (
    instance_id  VARCHAR(128) PRIMARY KEY,
    hostname     VARCHAR(255),
    addr         VARCHAR(255),
    pid          INT,
    mode         VARCHAR(32),
    started_at   DATETIME,
    last_seen_at DATETIME,
    metrics      TEXT,
    KEY idx_instance_hb_last_seen (last_seen_at)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

-- 全局配置修订号（单行表）：配置写入与修订号递增同事务提交，多实例轮询刷新进程内缓存
CREATE TABLE IF NOT EXISTS t_config_revision (
    id         INT PRIMARY KEY,
    revision   BIGINT NOT NULL DEFAULT 0,
    updated_at DATETIME
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4;

INSERT IGNORE INTO t_config_revision (id, revision, updated_at) VALUES (1, 0, NOW());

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
    goroutines                 INT,
    io_read_bps                DOUBLE,
    io_write_bps               DOUBLE,
    net_rx_util_percent        DOUBLE,
    net_tx_util_percent        DOUBLE,
    cpu_limit_cores            DOUBLE,
    cpu_throttled_count        BIGINT,
    cpu_throttled_ms           DOUBLE,
    net_rx_bps                 DOUBLE,
    net_tx_bps                 DOUBLE,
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

-- 管理驾驶舱连接池历史采样表：按连接池记录采样，用于展示高占比连接的独立趋势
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
