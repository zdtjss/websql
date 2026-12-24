package migration

import (
	"os"
	"strings"
	"testing"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

// TestRunMigrations_AISecuritySchema 验证全新 SQLite 库通过全量脚本初始化后，
// 具备 AI 数据权限改造所需的列与表。
func TestRunMigrations_AISecuritySchema(t *testing.T) {
	db, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("打开内存库失败：%v", err)
	}
	defer db.Close()
	// modernc sqlite 的内存库按连接隔离，限制单连接保证迁移与断言看到同一库
	db.SetMaxOpenConns(1)

	full, err := os.ReadFile("../../migrations/sqlite_full.sql")
	if err != nil {
		t.Fatalf("读取全量脚本失败：%v", err)
	}
	if err := RunMigrations(db, "sqlite", os.DirFS("../../migrations/sqlite"), string(full)); err != nil {
		t.Fatalf("执行迁移失败：%v", err)
	}

	// 1) t_role.ai_allow_modify 存在，且种子角色按 allow_modify 初始化
	var aiAllow int
	if err := db.Get(&aiAllow, "select ai_allow_modify from t_role where id = '825683877266722816'"); err != nil {
		t.Fatalf("读取 ai_allow_modify 失败：%v", err)
	}
	var allowModify int
	if err := db.Get(&allowModify, "select allow_modify from t_role where id = '825683877266722816'"); err != nil {
		t.Fatalf("读取 allow_modify 失败：%v", err)
	}
	if aiAllow != allowModify {
		t.Fatalf("迁移后 ai_allow_modify(%d) 应等于 allow_modify(%d)", aiAllow, allowModify)
	}

	// 2) 权限修订号单行表已就绪
	var revision uint64
	if err := db.Get(&revision, "select revision from t_permission_revision where id = 1"); err != nil {
		t.Fatalf("读取 t_permission_revision 失败：%v", err)
	}
	if revision != 0 {
		t.Fatalf("初始修订号应为 0，实际 %d", revision)
	}

	// 3) 脱敏规则表与唯一索引就绪
	if _, err := db.Exec(`
		insert into t_data_mask_rule (id, conn_id, schema_name, table_name, column_name, action, enabled)
		values ('r1', 'c1', 's1', 'users', 'phone', 'partial', 1)`); err != nil {
		t.Fatalf("插入脱敏规则失败：%v", err)
	}
	if _, err := db.Exec(`
		insert into t_data_mask_rule (id, conn_id, schema_name, table_name, column_name, action, enabled)
		values ('r2', 'c1', 's1', 'users', 'phone', 'redact', 1)`); err == nil {
		t.Fatal("同连接同表同列应触发唯一索引冲突")
	}

	// 4) 提示词分享表索引就绪
	var indexCount int
	if err := db.Get(&indexCount, `select count(1) from sqlite_master
		where type = 'index' and name in ('idx_prompt_share_prompt', 'idx_prompt_share_to')`); err != nil {
		t.Fatalf("读取分享表索引失败：%v", err)
	}
	if indexCount != 2 {
		t.Fatalf("t_prompt_share 应有 2 个索引，实际 %d", indexCount)
	}

	// 5) 迁移版本记录完整
	var applied int
	if err := db.Get(&applied, "select count(1) from t_schema_migration"); err != nil {
		t.Fatalf("读取迁移记录失败：%v", err)
	}
	if applied < 1 {
		t.Fatalf("应记录至少 1 个迁移版本，实际 %d", applied)
	}
}

// TestRunMigrations_InstanceMetricHistoryIncremental 验证存量库从基线增量升级时创建运行指标历史表并写入默认保留天数。
func TestRunMigrations_InstanceMetricHistoryIncremental(t *testing.T) {
	db, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("打开内存库失败：%v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	baseline, err := os.ReadFile("../../migrations/sqlite/0001_baseline.sql")
	if err != nil {
		t.Fatalf("读取基线脚本失败：%v", err)
	}
	for _, stmt := range splitStatements(string(baseline)) {
		if stmt == "" {
			continue
		}
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("执行基线脚本失败：%v\n语句: %s", err, truncate(stmt, 200))
		}
	}

	if err := RunMigrations(db, "sqlite", os.DirFS("../../migrations/sqlite")); err != nil {
		t.Fatalf("存量库增量迁移失败：%v", err)
	}
	if _, err := db.Exec(`INSERT INTO t_instance_metric_history (id, instance_id, sampled_at, cpu_percent) VALUES ('h1', 'i1', 1, 2.5)`); err != nil {
		t.Fatalf("运行指标历史表应已创建：%v", err)
	}
	if _, err := db.Exec(`INSERT INTO t_instance_metric_history (id, instance_id, sampled_at, system_mem_used_bytes, system_mem_total_bytes)
		VALUES ('h2', 'i1', 2, 6144, 16384)`); err != nil {
		t.Fatalf("运行指标历史表应包含宿主内存字段：%v", err)
	}
	if _, err := db.Exec(`INSERT INTO t_instance_metric_history (id, instance_id, sampled_at,
		cpu_limit_cores, cpu_throttled_count, cpu_throttled_ms, net_rx_bps, net_tx_bps)
		VALUES ('h3', 'i1', 3, 0.5, 2, 12.5, 1024, 512)`); err != nil {
		t.Fatalf("运行指标历史表应包含容器口径字段：%v", err)
	}
	var retention string
	if err := db.Get(&retention, `SELECT config_value FROM t_system_config WHERE config_key = 'system.metricRetentionDays'`); err != nil {
		t.Fatalf("默认保留天数配置缺失：%v", err)
	}
	if retention != "7" {
		t.Fatalf("默认保留天数应为 7，实际 %q", retention)
	}
}

// TestRunMigrations_PackagedFreshDB 复现发行包首次启动场景：
// 包内 nway.sqlite3.db 由全量脚本直接创建（schema 已最新但没有迁移版本记录），
// 迁移器会将其识别为存量库并标记基线为已执行，不得中断启动。
func TestRunMigrations_PackagedFreshDB(t *testing.T) {
	db, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("打开内存库失败：%v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	full, err := os.ReadFile("../../migrations/sqlite_full.sql")
	if err != nil {
		t.Fatalf("读取全量脚本失败：%v", err)
	}
	for _, stmt := range splitStatements(string(full)) {
		if stmt == "" {
			continue
		}
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("执行全量脚本语句失败：%v\n语句: %s", err, truncate(stmt, 200))
		}
	}

	// 模拟旧打包脚本产出的库：有全量 schema，但无任何迁移版本记录
	if _, err := db.Exec("DELETE FROM t_schema_migration"); err != nil {
		t.Fatalf("清空迁移记录失败：%v", err)
	}

	if err := RunMigrations(db, "sqlite", os.DirFS("../../migrations/sqlite"), string(full)); err != nil {
		t.Fatalf("存量库重放迁移应成功，实际失败：%v", err)
	}

	var applied int
	if err := db.Get(&applied, "select count(1) from t_schema_migration"); err != nil {
		t.Fatalf("读取迁移记录失败：%v", err)
	}
	// 版本数按脚本目录实际文件数比对，新增脚本时无需再改断言
	entries, err := os.ReadDir("../../migrations/sqlite")
	if err != nil {
		t.Fatalf("读取迁移脚本目录失败：%v", err)
	}
	wantApplied := 0
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			wantApplied++
		}
	}
	if applied != wantApplied {
		t.Fatalf("应登记 %d 个迁移版本，实际 %d", wantApplied, applied)
	}

	var row struct {
		AllowModify   int `db:"allow_modify"`
		AIAllowModify int `db:"ai_allow_modify"`
	}
	if err := db.Get(&row, "select allow_modify, ai_allow_modify from t_role where id = '825683877266722816'"); err != nil {
		t.Fatalf("读取角色数据失败：%v", err)
	}
	if row.AIAllowModify != row.AllowModify {
		t.Fatalf("全量库角色数据异常：ai_allow_modify(%d) 应等于 allow_modify(%d)", row.AIAllowModify, row.AllowModify)
	}
}
