// Package configexport 提供「用户配置导出」能力：把管理库中的系统设置、提示词、
// 目录、连接、审计配置与收藏导出为可直接回灌管理库的 SQL 文件。
//
// 导出内容为全量配置（管理员操作），连接密码（pwd）与 AI apiKey 按原值（密文/原样）导出，
// 因此更换 AES 密钥后连接密码需要重新配置。生成的文件按当前管理库方言（SQLite / MySQL/MariaDB）
// 生成对应的建表语句与 INSERT 冲突忽略语义，不保证跨方言回灌。
package configexport

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"websql/internal/pkg/dbaccess"

	admin "websql/internal/app/admin"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"

	"github.com/jmoiron/sqlx"
)

// dialect 生成 SQL 时的目标方言。管理库仅可能为 SQLite 或 MySQL/MariaDB。
type dialect int

const (
	dialectSQLite dialect = iota
	dialectMySQL
)

// label 用于导出文件头与执行说明，明确脚本适用的数据库。
func (d dialect) label() string {
	if d == dialectMySQL {
		return "MySQL/MariaDB"
	}
	return "SQLite"
}

// token 用于导出文件名，区分方言，避免同一次导出混淆。
func (d dialect) token() string {
	if d == dialectMySQL {
		return "mysql"
	}
	return "sqlite"
}

// detectDialect 依据管理库驱动名判定导出目标方言。
func detectDialect(db *sqlx.DB) dialect {
	driver := strings.ToLower(db.DriverName())
	if strings.Contains(driver, "mysql") || strings.Contains(driver, "maria") {
		return dialectMySQL
	}
	return dialectSQLite
}

// exportBlock 描述一个导出块：分组标题、目标表、列顺序、取数 SQL 与是否输出建表语句。
type exportBlock struct {
	section string
	table   string
	columns []string
	query   string
	emitDDL bool
}

// 导出顺序即文件中的展示顺序；t_system_config 分「系统设置」与「审计配置」两组。
var exportBlocks = []exportBlock{
	{
		section: "系统设置",
		table:   "t_system_config",
		columns: []string{"id", "config_key", "config_value", "config_type", "remark", "create_time", "update_time"},
		query:   "select `id`,`config_key`,`config_value`,`config_type`,`remark`,`create_time`,`update_time` from t_system_config where config_type is null or config_type <> 'audit' order by config_type, config_key",
		emitDDL: true,
	},
	{
		section: "审计配置",
		table:   "t_system_config",
		columns: []string{"id", "config_key", "config_value", "config_type", "remark", "create_time", "update_time"},
		query:   "select `id`,`config_key`,`config_value`,`config_type`,`remark`,`create_time`,`update_time` from t_system_config where config_type = 'audit' order by config_key",
	},
	{
		section: "提示词",
		table:   "t_prompt",
		columns: []string{"id", "title", "content", "created_by", "role_id", "schemas", "tables", "created_at", "updated_at"},
		query:   "select `id`,`title`,`content`,`created_by`,`role_id`,`schemas`,`tables`,`created_at`,`updated_at` from t_prompt order by id",
		emitDDL: true,
	},
	{
		section: "提示词",
		table:   "t_prompt_share",
		columns: []string{"id", "prompt_id", "shared_by", "shared_to"},
		query:   "select `id`,`prompt_id`,`shared_by`,`shared_to` from t_prompt_share order by id",
		emitDDL: true,
	},
	{
		section: "目录",
		table:   "t_tree",
		columns: []string{"id", "label", "parent", "sort_no"},
		query:   "select `id`,`label`,`parent`,`sort_no` from t_tree order by parent, sort_no, label",
		emitDDL: true,
	},
	{
		section: "连接",
		table:   "t_conn",
		columns: []string{"id", "db_type", "parent_id", "name", "user", "pwd", "url", "db_schema", "db_version", "sort_no"},
		query:   "select `id`,`db_type`,`parent_id`,`name`,`user`,`pwd`,`url`,`db_schema`,`db_version`,`sort_no` from t_conn order by parent_id, sort_no, id",
		emitDDL: true,
	},
	{
		section: "收藏",
		table:   "t_sql_snippet",
		columns: []string{"id", "user_id", "title", "description", "sql_content", "category", "tags", "db_type", "conn_id", "schema_name", "created_at", "updated_at"},
		query:   "select `id`,`user_id`,`title`,`description`,`sql_content`,`category`,`tags`,`db_type`,`conn_id`,`schema_name`,`created_at`,`updated_at` from t_sql_snippet order by id",
		emitDDL: true,
	},
}

// ddlSQLiteByTable 为 SQLite 管理库对应的建表语句。
// SQLite 采用动态类型，VARCHAR/DATETIME 等类型声明均可接受。
var ddlSQLiteByTable = map[string]string{
	"t_system_config": "CREATE TABLE IF NOT EXISTS `t_system_config` (\n" +
		"  `id` VARCHAR(64) PRIMARY KEY,\n" +
		"  `config_key` VARCHAR(64) NOT NULL,\n" +
		"  `config_value` TEXT,\n" +
		"  `config_type` VARCHAR(32),\n" +
		"  `remark` TEXT,\n" +
		"  `create_time` DATETIME,\n" +
		"  `update_time` DATETIME,\n" +
		"  UNIQUE (`config_key`)\n" +
		");",
	"t_prompt": "CREATE TABLE IF NOT EXISTS `t_prompt` (\n" +
		"  `id` VARCHAR(64) PRIMARY KEY,\n" +
		"  `title` VARCHAR(256) NOT NULL,\n" +
		"  `content` TEXT NOT NULL,\n" +
		"  `created_by` VARCHAR(64),\n" +
		"  `role_id` VARCHAR(64),\n" +
		"  `schemas` TEXT,\n" +
		"  `tables` TEXT,\n" +
		"  `created_at` DATETIME,\n" +
		"  `updated_at` DATETIME\n" +
		");",
	"t_prompt_share": "CREATE TABLE IF NOT EXISTS `t_prompt_share` (\n" +
		"  `id` VARCHAR(64) PRIMARY KEY,\n" +
		"  `prompt_id` VARCHAR(64) NOT NULL,\n" +
		"  `shared_by` VARCHAR(64) NOT NULL,\n" +
		"  `shared_to` VARCHAR(64) NOT NULL\n" +
		");",
	"t_tree": "CREATE TABLE IF NOT EXISTS `t_tree` (\n" +
		"  `id` VARCHAR(64) PRIMARY KEY,\n" +
		"  `label` VARCHAR(256),\n" +
		"  `parent` VARCHAR(64),\n" +
		"  `sort_no` INTEGER NOT NULL DEFAULT 0\n" +
		");",
	"t_conn": "CREATE TABLE IF NOT EXISTS `t_conn` (\n" +
		"  `id` VARCHAR(64) PRIMARY KEY,\n" +
		"  `db_type` VARCHAR(64),\n" +
		"  `parent_id` VARCHAR(64),\n" +
		"  `name` VARCHAR(256),\n" +
		"  `user` VARCHAR(128),\n" +
		"  `pwd` VARCHAR(512),\n" +
		"  `url` VARCHAR(1024),\n" +
		"  `db_schema` VARCHAR(256),\n" +
		"  `db_version` VARCHAR(64),\n" +
		"  `sort_no` INTEGER NOT NULL DEFAULT 0\n" +
		");",
	"t_sql_snippet": "CREATE TABLE IF NOT EXISTS `t_sql_snippet` (\n" +
		"  `id` VARCHAR(64) PRIMARY KEY,\n" +
		"  `user_id` VARCHAR(64),\n" +
		"  `title` VARCHAR(256) NOT NULL,\n" +
		"  `description` TEXT,\n" +
		"  `sql_content` TEXT NOT NULL,\n" +
		"  `category` VARCHAR(128),\n" +
		"  `tags` VARCHAR(512),\n" +
		"  `db_type` VARCHAR(64),\n" +
		"  `conn_id` VARCHAR(64),\n" +
		"  `schema_name` VARCHAR(128),\n" +
		"  `created_at` DATETIME,\n" +
		"  `updated_at` DATETIME\n" +
		");",
}

// ddlMySQLByTable 为 MySQL/MariaDB 管理库对应的建表语句。
// 列类型、字符集与 migrations/full/mysql_full.sql 保持一致：提示词正文用 MEDIUMTEXT
// （TEXT 仅 64KB，长提示词会导入失败），时间列使用 TIMESTAMP 默认值，并声明 ENGINE/CHARSET。
var ddlMySQLByTable = map[string]string{
	"t_system_config": "CREATE TABLE IF NOT EXISTS `t_system_config` (\n" +
		"  `id` VARCHAR(36) PRIMARY KEY,\n" +
		"  `config_key` VARCHAR(64) NOT NULL,\n" +
		"  `config_value` TEXT,\n" +
		"  `config_type` VARCHAR(32),\n" +
		"  `remark` TEXT,\n" +
		"  `create_time` TIMESTAMP DEFAULT CURRENT_TIMESTAMP,\n" +
		"  `update_time` TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,\n" +
		"  UNIQUE KEY `uk_t_system_config_key` (`config_key`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;",
	"t_prompt": "CREATE TABLE IF NOT EXISTS `t_prompt` (\n" +
		"  `id` VARCHAR(36) PRIMARY KEY,\n" +
		"  `title` VARCHAR(256) NOT NULL,\n" +
		"  `content` MEDIUMTEXT NOT NULL,\n" +
		"  `created_by` VARCHAR(36),\n" +
		"  `role_id` VARCHAR(36),\n" +
		"  `schemas` TEXT,\n" +
		"  `tables` TEXT,\n" +
		"  `created_at` TIMESTAMP DEFAULT CURRENT_TIMESTAMP,\n" +
		"  `updated_at` TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;",
	"t_prompt_share": "CREATE TABLE IF NOT EXISTS `t_prompt_share` (\n" +
		"  `id` VARCHAR(36) PRIMARY KEY,\n" +
		"  `prompt_id` VARCHAR(36) NOT NULL,\n" +
		"  `shared_by` VARCHAR(36) NOT NULL,\n" +
		"  `shared_to` VARCHAR(36) NOT NULL,\n" +
		"  KEY `idx_t_prompt_share_prompt_id` (`prompt_id`),\n" +
		"  KEY `idx_t_prompt_share_shared_to` (`shared_to`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;",
	"t_tree": "CREATE TABLE IF NOT EXISTS `t_tree` (\n" +
		"  `id` VARCHAR(36) PRIMARY KEY,\n" +
		"  `label` VARCHAR(64),\n" +
		"  `parent` VARCHAR(36),\n" +
		"  `sort_no` INT NOT NULL DEFAULT 0\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;",
	"t_conn": "CREATE TABLE IF NOT EXISTS `t_conn` (\n" +
		"  `id` VARCHAR(36) PRIMARY KEY,\n" +
		"  `db_type` VARCHAR(64),\n" +
		"  `parent_id` VARCHAR(36),\n" +
		"  `name` VARCHAR(64),\n" +
		"  `user` VARCHAR(64),\n" +
		"  `pwd` VARCHAR(256),\n" +
		"  `url` VARCHAR(512),\n" +
		"  `db_schema` VARCHAR(128),\n" +
		"  `db_version` VARCHAR(64),\n" +
		"  `sort_no` INT NOT NULL DEFAULT 0,\n" +
		"  KEY `idx_t_conn_parent_id` (`parent_id`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;",
	"t_sql_snippet": "CREATE TABLE IF NOT EXISTS `t_sql_snippet` (\n" +
		"  `id` VARCHAR(64) PRIMARY KEY,\n" +
		"  `user_id` VARCHAR(64),\n" +
		"  `title` VARCHAR(255) NOT NULL,\n" +
		"  `description` TEXT,\n" +
		"  `sql_content` TEXT NOT NULL,\n" +
		"  `category` VARCHAR(100),\n" +
		"  `tags` VARCHAR(500),\n" +
		"  `db_type` VARCHAR(50),\n" +
		"  `conn_id` VARCHAR(64),\n" +
		"  `schema_name` VARCHAR(100),\n" +
		"  `created_at` DATETIME,\n" +
		"  `updated_at` DATETIME,\n" +
		"  KEY `idx_snippet_user_id` (`user_id`),\n" +
		"  KEY `idx_snippet_category` (`category`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;",
}

// ddlFor 按目标方言返回建表语句。
func ddlFor(table string, d dialect) string {
	if d == dialectMySQL {
		return ddlMySQLByTable[table]
	}
	return ddlSQLiteByTable[table]
}

// ExportUserConfig GET /api/system/config/export?dialect=sqlite|mysql
// 管理员导出全量用户配置为 SQL 文本，前端取 content 后触发浏览器下载。
// dialect 省略时按当前管理库方言生成；显式指定用于跨方言迁移（如 SQLite 管理库导出给 MySQL/MariaDB 回灌）。
func ExportUserConfig(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	db := dbaccess.Get()
	d, ok := resolveDialect(httpx.Query(r, "dialect"), detectDialect(db))
	if !ok {
		response.WriteErr(w, 200, 400, "不支持的目标方言，仅支持 sqlite / mysql（mariadb）")
		return
	}
	sqlText, err := buildExportSQL(db, d)
	if err != nil {
		log.Printf("[ConfigExport] 生成导出 SQL 失败: %v", err)
		response.WriteErr(w, 200, 500, "导出失败")
		return
	}
	filename := "websql-user-config-" + d.token() + "-" + time.Now().Format("20060102-150405") + ".sql"
	response.WriteOK(w, map[string]any{"filename": filename, "content": sqlText})
}

// resolveDialect 解析前端指定的目标方言，空值回退到管理库方言。
func resolveDialect(requested string, fallback dialect) (dialect, bool) {
	switch strings.ToLower(strings.TrimSpace(requested)) {
	case "":
		return fallback, true
	case "sqlite", "sqlite3":
		return dialectSQLite, true
	case "mysql", "mariadb":
		return dialectMySQL, true
	default:
		return 0, false
	}
}

// buildExportSQL 组装完整的导出 SQL 文本。
func buildExportSQL(db *sqlx.DB, d dialect) (string, error) {
	source := detectDialect(db)

	var b strings.Builder
	b.WriteString("-- WebSQL 用户配置导出\n")
	b.WriteString("-- 导出时间: " + time.Now().Format("2006-01-02 15:04:05") + "\n")
	b.WriteString("-- 目标方言: " + d.label() + "\n")
	if d != source {
		b.WriteString("-- 源管理库方言: " + source.label() + "（跨方言导出，仅建议用于迁移，导入后请核对数据）\n")
	}
	b.WriteString("-- 包含内容: 系统设置、提示词、目录、连接、审计配置、收藏\n")
	b.WriteString("-- 安全说明: 连接密码(pwd)与 AI apiKey 按原值导出；更换 AES 密钥后连接密码需重新配置。\n")
	b.WriteString("-- 执行说明: 脚本按目标方言 " + d.label() + " 生成，仅适用于该方言；采用 IGNORE 语义保证幂等，重复执行不会覆盖既有配置。\n")

	emittedDDL := map[string]bool{}
	lastSection := ""
	for _, blk := range exportBlocks {
		if blk.section != lastSection {
			b.WriteString("\n-- ============================================================\n")
			b.WriteString("-- " + blk.section + "\n")
			b.WriteString("-- ============================================================\n")
			lastSection = blk.section
		}
		if blk.emitDDL && !emittedDDL[blk.table] {
			b.WriteString(ddlFor(blk.table, d) + "\n")
			emittedDDL[blk.table] = true
		}

		rows, err := queryRows(db, blk.query)
		if err != nil {
			return "", fmt.Errorf("查询 %s 失败: %w", blk.table, err)
		}
		b.WriteString(fmt.Sprintf("-- %s: %d 条\n", blk.table, len(rows)))
		for _, row := range rows {
			b.WriteString(renderInsert(blk.table, blk.columns, row, d) + "\n")
		}
	}
	return b.String(), nil
}

// queryRows 执行查询并把每行扫描为「小写列名 -> 值」的映射，避免为每张表定义结构体。
func queryRows(db *sqlx.DB, query string) ([]map[string]any, error) {
	rows, err := db.Queryx(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]map[string]any, 0)
	for rows.Next() {
		raw := map[string]any{}
		if err := rows.MapScan(raw); err != nil {
			return nil, err
		}
		// 归一化列名为小写，兼容不同驱动返回的列名大小写差异。
		norm := make(map[string]any, len(raw))
		for k, v := range raw {
			norm[strings.ToLower(k)] = v
		}
		result = append(result, norm)
	}
	return result, rows.Err()
}

// renderInsert 生成单条 INSERT 语句（含方言对应的冲突忽略语义）。
func renderInsert(table string, columns []string, row map[string]any, d dialect) string {
	keyword := "INSERT OR IGNORE INTO"
	if d == dialectMySQL {
		keyword = "INSERT IGNORE INTO"
	}

	var b strings.Builder
	b.WriteString(keyword + " `" + table + "` (")
	for i, col := range columns {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("`" + col + "`")
	}
	b.WriteString(") VALUES (")
	for i, col := range columns {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(renderValue(row[col], d))
	}
	b.WriteString(");")
	return b.String()
}

// renderValue 将驱动返回的值渲染为 SQL 字面量。
func renderValue(v any, d dialect) string {
	switch t := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		return quoteString(string(t), d)
	case string:
		return quoteString(t, d)
	case time.Time:
		return quoteString(t.Format("2006-01-02 15:04:05"), d)
	case bool:
		if t {
			return "1"
		}
		return "0"
	case int64:
		return strconv.FormatInt(t, 10)
	case int:
		return strconv.Itoa(t)
	case int32:
		return strconv.FormatInt(int64(t), 10)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32)
	default:
		return quoteString(fmt.Sprintf("%v", t), d)
	}
}

// quoteString 按方言转义字符串字面量。
// SQLite 仅需把单引号写成两个单引号；MySQL 还需转义反斜杠（默认开启反斜杠转义）。
func quoteString(s string, d dialect) string {
	if d == dialectMySQL {
		s = strings.ReplaceAll(s, "\\", "\\\\")
	}
	s = strings.ReplaceAll(s, "'", "''")
	return "'" + s + "'"
}
