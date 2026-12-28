package system

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"websql/internal/config"
	"websql/internal/database"
	"websql/internal/pkg/dbaccess"
	"websql/internal/sysmetrics"

	"github.com/jmoiron/sqlx"
)

func setupOverviewDB(t *testing.T) *sqlx.DB {
	t.Helper()
	db, err := sqlx.Open("sqlite", filepath.Join(t.TempDir(), "overview.db"))
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	db.SetMaxOpenConns(4)
	stmts := []string{
		`CREATE TABLE t_user (id TEXT PRIMARY KEY, login_name TEXT, name TEXT)`,
		`CREATE TABLE t_role (id TEXT PRIMARY KEY, name TEXT, is_admin INTEGER DEFAULT 0)`,
		`CREATE TABLE t_user_role (id TEXT PRIMARY KEY, user_id TEXT, role_id TEXT)`,
		`CREATE TABLE t_conn (id TEXT PRIMARY KEY, name TEXT, db_type TEXT, db_version TEXT, parent_id TEXT)`,
		`CREATE TABLE t_tree (id TEXT PRIMARY KEY, label TEXT, parent TEXT, sort_no INTEGER DEFAULT 0)`,
		`CREATE TABLE t_ai_session (id TEXT PRIMARY KEY)`,
		`CREATE TABLE t_prompt (id TEXT PRIMARY KEY)`,
		`CREATE TABLE t_audit_log (
			id TEXT PRIMARY KEY, user_id TEXT, status TEXT, source TEXT, sql_type TEXT,
			exec_time DATETIME, sql_text TEXT
		)`,
		`CREATE TABLE t_system_config (
			id TEXT PRIMARY KEY, config_key TEXT UNIQUE, config_value TEXT,
			config_type TEXT, remark TEXT, create_time DATETIME, update_time DATETIME
		)`,
		`CREATE TABLE t_instance_heartbeat (
			instance_id TEXT PRIMARY KEY, hostname TEXT, addr TEXT, pid INTEGER,
			mode TEXT, started_at DATETIME, last_seen_at DATETIME, metrics TEXT
		)`,
		`CREATE TABLE t_config_revision (
			id INTEGER PRIMARY KEY, revision BIGINT NOT NULL DEFAULT 0, updated_at DATETIME
		)`,
		`CREATE TABLE t_instance_metric_history (
			id VARCHAR(64) PRIMARY KEY, instance_id VARCHAR(128) NOT NULL, sampled_at BIGINT NOT NULL,
			cpu_percent DOUBLE, system_cpu_percent DOUBLE, load1 DOUBLE, load5 DOUBLE, load15 DOUBLE,
			mem_alloc_bytes BIGINT, mem_sys_bytes BIGINT,
			system_mem_used_bytes BIGINT, system_mem_total_bytes BIGINT, goroutines INTEGER,
			io_read_bps DOUBLE, io_write_bps DOUBLE, net_rx_util_percent DOUBLE, net_tx_util_percent DOUBLE,
			cpu_limit_cores DOUBLE, cpu_throttled_count BIGINT, cpu_throttled_ms DOUBLE,
			net_rx_bps DOUBLE, net_tx_bps DOUBLE,
			pool_max_open INTEGER, pool_open INTEGER, pool_in_use INTEGER, pool_idle INTEGER,
			pool_wait_count BIGINT, pool_wait_duration_ms BIGINT,
			mgmt_pool_max_open INTEGER, mgmt_pool_open INTEGER, mgmt_pool_in_use INTEGER, mgmt_pool_idle INTEGER,
			mgmt_pool_wait_count BIGINT, mgmt_pool_wait_duration_ms BIGINT
		)`,
		`CREATE INDEX idx_imh_instance_time ON t_instance_metric_history(instance_id, sampled_at)`,
		`CREATE TABLE t_instance_pool_history (
			id VARCHAR(64) PRIMARY KEY, instance_id VARCHAR(128) NOT NULL, pool_id VARCHAR(255) NOT NULL,
			sampled_at BIGINT NOT NULL, max_open INTEGER, open_count INTEGER, in_use INTEGER, idle INTEGER,
			wait_count BIGINT, wait_duration_ms BIGINT
		)`,
		`CREATE INDEX idx_iph_instance_time ON t_instance_pool_history(instance_id, sampled_at)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("建表失败：%v\n%s", err, s)
		}
	}
	dbaccess.Init(db)
	t.Cleanup(func() {
		dbaccess.Init(nil)
		poolSnapshotCache.Store(nil)
		mgmtPoolCache.Store(nil)
		mgmtDBInfoMu.Lock()
		mgmtDBInfoValue = nil
		mgmtDBInfoMu.Unlock()
		_ = db.Close()
	})
	return db
}

func withRemoteConfig(t *testing.T) *config.Config {
	t.Helper()
	old := config.Get()
	cfg := &config.Config{IsRemote: true}
	config.SetActive(cfg)
	t.Cleanup(func() { config.SetActive(old) })
	return cfg
}

// TestAdminOverview_UsageAggregation 校验计数、24h/7d 边界、趋势分组与 AI 配置。
func TestAdminOverview_UsageAggregation(t *testing.T) {
	db := setupOverviewDB(t)
	withRemoteConfig(t)

	// 用户与角色：u1、u2 为管理员（u1 角色显式 is_admin，u2 角色名兜底），u3 普通用户
	mustExec(t, db, `INSERT INTO t_user (id, login_name, name) VALUES ('u1','a','A'),('u2','b','B'),('u3','c','C')`)
	mustExec(t, db, `INSERT INTO t_role (id, name, is_admin) VALUES ('r1','ops',1),('r2','管理员',0),('r3','dev',0)`)
	mustExec(t, db, `INSERT INTO t_user_role (id, user_id, role_id) VALUES ('ur1','u1','r1'),('ur2','u1','r2'),('ur3','u2','r2'),('ur4','u3','r3')`)
	mustExec(t, db, `INSERT INTO t_conn (id) VALUES ('c1'),('c2')`)
	mustExec(t, db, `INSERT INTO t_ai_session (id) VALUES ('s1'),('s2'),('s3')`)
	mustExec(t, db, `INSERT INTO t_prompt (id) VALUES ('p1'),('p2'),('p3'),('p4')`)

	now := time.Now()
	logs := []struct {
		id, userID, status, source, sqlType string
		at                                  time.Time
	}{
		// 管理员操作不进入驾驶舱使用统计
		{"a1", "u1", "success", "sqleditor", "SELECT", now.Add(-1 * time.Hour)},
		{"a2", "u2", "failed", "ai_agent", "INSERT", now.Add(-2 * time.Hour)},
		{"a3", "u1", "success", "sqleditor", "DELETE", now.Add(-3 * 24 * time.Hour)},
		// 普通用户 u3 操作计入统计
		{"a4", "u3", "success", "sqleditor", "INSERT", now.Add(-10 * 24 * time.Hour)},
		{"a5", "u3", "failed", "ai_agent", "UPDATE", now.Add(-1 * time.Hour)},
		{"a6", "u3", "success", "ai_agent", "DDL", now.Add(-2 * 24 * time.Hour)},
		// 历史记录（20 天前）计入累计总数，但不进入近 7 日统计
		{"a7", "u3", "success", "permission", "PERMISSION_CHANGE", now.Add(-20 * 24 * time.Hour)},
		{"a8", "u3", "success", "dbadmin", "DB_PRIVILEGE", now.Add(-20 * 24 * time.Hour)},
	}
	for _, l := range logs {
		mustExec(t, db, `INSERT INTO t_audit_log (id, user_id, status, source, sql_type, exec_time, sql_text) VALUES (?, ?, ?, ?, ?, ?, 'select 1')`,
			l.id, l.userID, l.status, l.source, l.sqlType, l.at)
	}

	modelList := `[{"id":"m1","provider":"openai","baseUrl":"x","model":"m-one","apiKey":"secret"},{"id":"m2","provider":"openai","baseUrl":"x","model":"m-two","apiKey":"secret"}]`
	mustExec(t, db, `INSERT INTO t_system_config (id, config_key, config_value, config_type, remark) VALUES ('cfg1','ai.modelList',?,'ai','AI 模型配置列表'),('cfg2','ai.selectedModelId','m1','ai','当前选中的模型ID')`, modelList)

	body := invokeOverviewHandler(t)
	var data adminOverviewResponse
	if err := json.Unmarshal(body, &data); err != nil {
		t.Fatalf("解析概览响应失败：%v", err)
	}

	if data.Runtime.Status != "ok" || data.Runtime.DB != "ok" {
		t.Fatalf("管理库可用时状态应为 ok，实际 status=%s db=%s", data.Runtime.Status, data.Runtime.DB)
	}
	if data.Runtime.Mode != "remote" || data.Runtime.IsDesktop {
		t.Fatalf("部署模式应为 remote，实际 %s desktop=%v", data.Runtime.Mode, data.Runtime.IsDesktop)
	}
	if data.Runtime.GoVersion == "" || data.Runtime.InstanceID == "" || data.Runtime.StartedAt == "" {
		t.Fatalf("运行时基础字段不应为空：%+v", data.Runtime)
	}

	u := data.Usage
	if u.Users != 3 || u.Admins != 2 || u.Roles != 3 {
		t.Errorf("用户/管理员/角色计数错误：users=%d admins=%d roles=%d", u.Users, u.Admins, u.Roles)
	}
	if u.Connections != 2 || u.AISessions != 3 || u.Prompts != 4 {
		t.Errorf("连接/会话/提示词计数错误：conns=%d sessions=%d prompts=%d", u.Connections, u.AISessions, u.Prompts)
	}
	if u.AuditTotal != 5 || u.AuditLast24h != 1 || u.AuditLast7d != 2 || u.AuditFailed != 1 || u.ActiveUsers24h != 1 {
		t.Errorf("审计统计错误：total=%d 24h=%d 7d=%d failed=%d active24h=%d",
			u.AuditTotal, u.AuditLast24h, u.AuditLast7d, u.AuditFailed, u.ActiveUsers24h)
	}
	if len(u.Trend7d) == 0 {
		t.Fatalf("近 7 日趋势不应为空")
	}
	trendSum := 0
	activeSum := 0
	for _, p := range u.Trend7d {
		trendSum += p.Count
		activeSum += p.ActiveUsers
		if p.ActiveUsers < 1 || p.ActiveUsers > p.Count {
			t.Errorf("每日活跃用户应在 1~操作数之间：%+v", p)
		}
		if len(p.Date) != 10 {
			t.Errorf("趋势日期格式应为 YYYY-MM-DD，实际 %q", p.Date)
		}
	}
	if trendSum != 2 || activeSum != 2 {
		t.Errorf("近 7 日趋势总数/活跃用户合计应为 2/2，实际 %d/%d: %+v", trendSum, activeSum, u.Trend7d)
	}

	if !data.AI.Configured || data.AI.ModelCount != 2 || data.AI.SelectedModelID != "m1" {
		t.Errorf("AI 配置汇总错误：%+v", data.AI)
	}

	// 响应不包含应用版本字段（goVersion 为 Go 运行时版本、dbVersion 为管理库官方版本）
	raw := string(body)
	if strings.Contains(raw, `"version"`) {
		t.Errorf("概览响应不应包含应用 version 字段：%s", raw)
	}
	var generic map[string]any
	if err := json.Unmarshal(body, &generic); err != nil {
		t.Fatalf("解析通用 JSON 失败：%v", err)
	}
	assertNoVersionKey(t, generic, "")
}

func assertNoVersionKey(t *testing.T, v any, path string) {
	t.Helper()
	switch m := v.(type) {
	case map[string]any:
		for k, child := range m {
			lower := strings.ToLower(k)
			if lower == "version" || (strings.HasSuffix(lower, "version") && lower != "goversion" && lower != "dbversion") {
				t.Errorf("响应不应包含应用版本字段 %s%s", path, k)
			}
			assertNoVersionKey(t, child, path+k+".")
		}
	case []any:
		for _, child := range m {
			assertNoVersionKey(t, child, path+"[].")
		}
	}
}

// TestAdminOverview_TrendActiveUsersDistinct 校验趋势中每日活跃用户按 user_id 去重。
func TestAdminOverview_TrendActiveUsersDistinct(t *testing.T) {
	db := setupOverviewDB(t)
	withRemoteConfig(t)

	now := time.Now()
	day1 := time.Date(now.Year(), now.Month(), now.Day()-3, 12, 0, 0, 0, now.Location())
	day2 := day1.AddDate(0, 0, 1)
	logs := []struct {
		id, userID string
		at         time.Time
	}{
		// 同一天：u1 两次、u2 一次 → 操作数 3，活跃用户 2
		{"t1", "u1", day1},
		{"t2", "u1", day1.Add(time.Hour)},
		{"t3", "u2", day1.Add(2 * time.Hour)},
		// 次日：u2 一次 → 操作数 1，活跃用户 1
		{"t4", "u2", day2},
	}
	for _, l := range logs {
		mustExec(t, db, `INSERT INTO t_audit_log (id, user_id, status, source, sql_type, exec_time, sql_text) VALUES (?, ?, 'success', 'sqleditor', 'UPDATE', ?, 'update t set a=1')`,
			l.id, l.userID, l.at)
	}

	overview := buildAdminOverview()
	points := map[string]overviewTrendPoint{}
	for _, p := range overview.Usage.Trend7d {
		points[p.Date] = p
	}
	d1 := points[day1.Format("2006-01-02")]
	if d1.Count != 3 || d1.ActiveUsers != 2 {
		t.Errorf("首日应为操作数 3、活跃用户 2，实际 %+v", d1)
	}
	d2 := points[day2.Format("2006-01-02")]
	if d2.Count != 1 || d2.ActiveUsers != 1 {
		t.Errorf("次日应为操作数 1、活跃用户 1，实际 %+v", d2)
	}
}

// TestAdminOverview_MultiInstanceHeartbeat 校验心跳在线判定、isCurrent 标记、稳定排序与过期清理。
func TestAdminOverview_MultiInstanceHeartbeat(t *testing.T) {
	db := setupOverviewDB(t)
	withRemoteConfig(t)

	metricsJSON, _ := json.Marshal(heartbeatMetrics{
		Snapshot: sysmetrics.Snapshot{
			CPUPercent: 3.2, SystemCPUPercent: 21.5, MemAllocBytes: 1024, Goroutines: 42, GoroutinesPeak: 64,
		},
		Pools: &PoolSnapshot{
			PoolCount: 2,
			Top:       []PoolStat{{ID: "c1", Name: "生产库", DbType: "mysql", MaxOpen: 50, Open: 6, InUse: 3, Idle: 3}},
		},
		GoVersion: "go1.27.5",
	})
	// 旧版本心跳：metrics 中无 pools 字段，读取侧应兼容（Pools 为空）
	legacyMetricsJSON, _ := json.Marshal(sysmetrics.Snapshot{
		CPUPercent: 3.2, SystemCPUPercent: 21.5, MemAllocBytes: 1024, Goroutines: 42,
	})

	// 在线实例（30 秒内上报）
	mustExec(t, db, `INSERT INTO t_instance_heartbeat (instance_id, hostname, addr, pid, mode, started_at, last_seen_at, metrics)
		VALUES ('inst-b', 'websql-b', '10.0.0.12:8080', 222, 'remote',
			datetime(CURRENT_TIMESTAMP, '-3600 seconds'), CURRENT_TIMESTAMP, ?)`, string(metricsJSON))
	// 过期实例（120 秒前上报，离线但仍展示最近快照）
	mustExec(t, db, `INSERT INTO t_instance_heartbeat (instance_id, hostname, addr, pid, mode, started_at, last_seen_at, metrics)
		VALUES ('inst-a', 'websql-a', '10.0.0.11:8080', 111, 'remote',
			datetime(CURRENT_TIMESTAMP, '-7200 seconds'), datetime(CURRENT_TIMESTAMP, '-120 seconds'), ?)`, string(legacyMetricsJSON))
	// 超过 24 小时的过期行应被清理
	mustExec(t, db, `INSERT INTO t_instance_heartbeat (instance_id, hostname, addr, pid, mode, started_at, last_seen_at, metrics)
		VALUES ('inst-old', 'websql-old', '10.0.0.9:8080', 99, 'remote',
			datetime(CURRENT_TIMESTAMP, '-90000 seconds'), datetime(CURRENT_TIMESTAMP, '-25 hours'), '{}')`)

	cleanupExpiredHeartbeats()
	var remainOld int
	if err := db.Get(&remainOld, `SELECT COUNT(*) FROM t_instance_heartbeat WHERE instance_id = 'inst-old'`); err != nil {
		t.Fatalf("查询过期清理结果失败：%v", err)
	}
	if remainOld != 0 {
		t.Fatalf("超过 24 小时的过期心跳行应被清理，实际剩余 %d", remainOld)
	}

	overview := buildAdminOverview()
	if overview.Runtime.InstancesTotal != 3 {
		t.Fatalf("实例总数应为 3（当前 + 2 心跳），实际 %d", overview.Runtime.InstancesTotal)
	}
	if overview.Runtime.InstancesOnline != 2 {
		t.Fatalf("在线实例数应为 2（当前 + 在线心跳），实际 %d", overview.Runtime.InstancesOnline)
	}

	byID := map[string]SnapshotInstance{}
	currentCount := 0
	for _, inst := range overview.Instances {
		byID[inst.InstanceID] = inst
		if inst.IsCurrent {
			currentCount++
			if !inst.Online {
				t.Errorf("当前实例必须始终在线")
			}
			if inst.GoVersion == "" {
				t.Errorf("当前实例应携带 Go 版本：%+v", inst)
			}
		}
	}
	if currentCount != 1 {
		t.Fatalf("应恰有 1 个 isCurrent 实例，实际 %d", currentCount)
	}
	onlineInst, ok := byID["inst-b"]
	if !ok || !onlineInst.Online || onlineInst.IsCurrent {
		t.Errorf("inst-b 应为在线且非当前实例：%+v", onlineInst)
	}
	if onlineInst.UptimeSeconds < 3590 || onlineInst.UptimeSeconds > 3700 {
		t.Errorf("在线实例运行时长应约 3600 秒，实际 %d", onlineInst.UptimeSeconds)
	}
	if onlineInst.Metrics.Goroutines != 42 || onlineInst.Metrics.GoroutinesPeak != 64 {
		t.Errorf("心跳指标应被解析，goroutines=%d peak=%d", onlineInst.Metrics.Goroutines, onlineInst.Metrics.GoroutinesPeak)
	}
	if onlineInst.Pools == nil || onlineInst.Pools.PoolCount != 2 || len(onlineInst.Pools.Top) != 1 || onlineInst.Pools.Top[0].Name != "生产库" {
		t.Errorf("心跳连接池快照应被解析：%+v", onlineInst.Pools)
	}
	if onlineInst.GoVersion != "go1.27.5" {
		t.Errorf("心跳 Go 版本应被解析：%+v", onlineInst)
	}
	offlineInst, ok := byID["inst-a"]
	if !ok || offlineInst.Online {
		t.Errorf("inst-a 应为离线：%+v", offlineInst)
	}
	if offlineInst.LastSeenAt == "" || offlineInst.Metrics.CPUPercent != 3.2 {
		t.Errorf("离线实例应保留最近快照与最后心跳时间：%+v", offlineInst)
	}
	if offlineInst.Pools != nil {
		t.Errorf("旧版本心跳不含 pools 字段时应保持为空：%+v", offlineInst.Pools)
	}
	if offlineInst.GoVersion != "" {
		t.Errorf("旧版本心跳不含 Go 版本字段时应保持为空：%+v", offlineInst)
	}
	if overview.Runtime.DBType != "sqlite" || overview.Runtime.DBVersion == "" {
		t.Errorf("概览运行时应携带管理库官方类型/版本：%+v", overview.Runtime)
	}
	if overview.Runtime.DBPool == nil || overview.Runtime.DBPool.MaxOpen != 4 {
		t.Errorf("概览运行时应携带管理库连接池状态：%+v", overview.Runtime.DBPool)
	}

	// 在线优先、同状态内按 hostname 稳定排序
	for i := 1; i < len(overview.Instances); i++ {
		prev, cur := overview.Instances[i-1], overview.Instances[i]
		if !prev.Online && cur.Online {
			t.Errorf("在线实例应排在离线实例之前：%s 在 %s 之后", cur.Hostname, prev.Hostname)
		}
		if prev.Online == cur.Online && prev.Hostname > cur.Hostname {
			t.Errorf("同状态下实例列表应按 hostname 稳定排序：%s > %s", prev.Hostname, cur.Hostname)
		}
	}
}

// TestWriteInstanceHeartbeat_UpsertAndRemove 校验 SQLite 方言下的心跳 UPSERT、时间字段与退出清理。
func TestWriteInstanceHeartbeat_UpsertAndRemove(t *testing.T) {
	db := setupOverviewDB(t)
	withRemoteConfig(t)
	SetInstanceAddr("127.0.0.1:18081")
	t.Cleanup(func() { SetInstanceAddr("") })

	writeInstanceHeartbeat()
	// 模拟本实例已有旧心跳行：再次上报应覆盖而非报错
	writeInstanceHeartbeat()

	rows := loadHeartbeatInstances()
	if len(rows) != 1 {
		t.Fatalf("应存在 1 条本实例心跳，实际 %d", len(rows))
	}
	row := rows[0]
	if row.InstanceID != InstanceID() || row.Hostname == "" || row.Addr != "127.0.0.1:18081" || row.Mode != "remote" {
		t.Errorf("心跳基础字段错误：%+v", row)
	}
	if !row.Online {
		t.Errorf("刚写入的心跳应判定在线")
	}
	if row.StartedAt == "" || row.LastSeenAt == "" || row.UptimeSeconds < 0 {
		t.Errorf("心跳时间字段缺失：%+v", row)
	}
	if row.Pools == nil || row.Pools.PoolCount != 0 {
		t.Errorf("实例连接池快照不应包含管理库：%+v", row.Pools)
	}
	if row.GoVersion == "" {
		t.Errorf("心跳应携带 Go 版本：%+v", row)
	}

	removeInstanceHeartbeat()
	var count int
	if err := db.Get(&count, `SELECT COUNT(*) FROM t_instance_heartbeat WHERE instance_id = ?`, InstanceID()); err != nil {
		t.Fatalf("查询心跳行失败：%v", err)
	}
	if count != 0 {
		t.Fatalf("退出清理后本实例心跳行应删除，实际剩余 %d", count)
	}
}

// TestIsPrimaryInstance 校验多实例选主：本地/桌面恒为主；远程按在线实例运行时间最长者为主，
// 更老的实例下线后由当前实例接替。
func TestIsPrimaryInstance(t *testing.T) {
	db := setupOverviewDB(t)
	cfg := withRemoteConfig(t)

	// 本地/桌面模式为单实例，恒为主实例
	cfg.IsRemote = false
	if !IsPrimaryInstance() {
		t.Fatal("本地模式应恒为主实例")
	}
	cfg.IsRemote = true

	self := InstanceID()
	mustExec(t, db, `INSERT INTO t_instance_heartbeat (instance_id, hostname, addr, pid, mode, started_at, last_seen_at, metrics)
		VALUES (?, 'h', '', 1, 'remote', datetime(CURRENT_TIMESTAMP, '-100 seconds'), CURRENT_TIMESTAMP, '')`, self)
	if !IsPrimaryInstance() {
		t.Fatal("仅当前实例在线时应为主实例")
	}

	// 存在运行时间更长的在线实例：主实例为对方
	mustExec(t, db, `INSERT INTO t_instance_heartbeat (instance_id, hostname, addr, pid, mode, started_at, last_seen_at, metrics)
		VALUES ('other-older', 'h2', '', 2, 'remote', datetime(CURRENT_TIMESTAMP, '-1000 seconds'), CURRENT_TIMESTAMP, '')`)
	if IsPrimaryInstance() {
		t.Fatal("存在运行时间更长的在线实例时当前实例不应为主实例")
	}

	// 更老的实例离线后由当前实例接替
	mustExec(t, db, `UPDATE t_instance_heartbeat SET last_seen_at = datetime(CURRENT_TIMESTAMP, '-60 seconds') WHERE instance_id = 'other-older'`)
	if !IsPrimaryInstance() {
		t.Fatal("更老的实例离线后应由当前实例接替主实例")
	}
}

// TestAdminOverview_DegradedWithoutDB 管理库不可用时降级：计数为 0、db=error、仅返回当前实例。
func TestAdminOverview_DegradedWithoutDB(t *testing.T) {
	oldCfg := config.Get()
	cfg := &config.Config{IsRemote: true}
	config.SetActive(cfg)
	t.Cleanup(func() { config.SetActive(oldCfg) })

	oldMngt := database.Mngtdb
	database.Mngtdb = nil
	dbaccess.Init(nil)
	t.Cleanup(func() {
		dbaccess.Init(nil)
		database.Mngtdb = oldMngt
	})

	overview := buildAdminOverview()
	if overview.Runtime.DB != "error" || overview.Runtime.Status != "degraded" {
		t.Fatalf("管理库不可用时应降级，实际 db=%s status=%s", overview.Runtime.DB, overview.Runtime.Status)
	}
	if overview.Usage.Users != 0 || overview.Usage.AuditTotal != 0 {
		t.Errorf("管理库不可用时计数应为 0：%+v", overview.Usage)
	}
	if overview.Usage.Trend7d == nil {
		t.Errorf("空统计应返回空数组而非 null")
	}
	if len(overview.Instances) != 1 || !overview.Instances[0].IsCurrent || !overview.Instances[0].Online {
		t.Fatalf("管理库不可用时仅返回当前实例：%+v", overview.Instances)
	}
	if overview.Runtime.InstancesTotal != 1 || overview.Runtime.InstancesOnline != 1 {
		t.Errorf("实例摘要应为 1/1，实际 %d/%d", overview.Runtime.InstancesTotal, overview.Runtime.InstancesOnline)
	}
}

// invokeOverviewHandler 调用 handler 并返回解包后的 data 字节。
func invokeOverviewHandler(t *testing.T) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/admin/overview", nil)
	GetAdminOverviewHandler(rec, req)
	if rec.Code != 200 {
		t.Fatalf("handler HTTP 状态应为 200，实际 %d", rec.Code)
	}
	var envelope struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("解析响应信封失败：%v body=%s", err, rec.Body.String())
	}
	if envelope.Code != 200 {
		t.Fatalf("响应 code 应为 200，实际 %d", envelope.Code)
	}
	return envelope.Data
}

func mustExec(t *testing.T, db *sqlx.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("执行 SQL 失败：%v\nSQL: %s", err, query)
	}
}

// TestAdminOverviewHistory_Aggregation 校验趋势按时间桶聚合、按连接池聚合与高占比排序截断、当前实例管理库池视角与范围过滤。
func TestAdminOverviewHistory_Aggregation(t *testing.T) {
	db := setupOverviewDB(t)
	withRemoteConfig(t)

	now := time.Now()
	base := (now.UnixMilli() / 30000) * 30000
	currentID := InstanceID()
	insertMetric := func(id, instanceID string, at int64, cpu, memAlloc float64, goroutines, mgmtInUse int) {
		t.Helper()
		mustExec(t, db, `INSERT INTO t_instance_metric_history (
			id, instance_id, sampled_at, cpu_percent, system_cpu_percent, load1, load5, load15,
			mem_alloc_bytes, mem_sys_bytes, system_mem_used_bytes, system_mem_total_bytes, goroutines,
			io_read_bps, io_write_bps, net_rx_util_percent, net_tx_util_percent,
			cpu_limit_cores, cpu_throttled_count, cpu_throttled_ms, net_rx_bps, net_tx_bps,
			mgmt_pool_max_open, mgmt_pool_open, mgmt_pool_in_use, mgmt_pool_idle,
			mgmt_pool_wait_count, mgmt_pool_wait_duration_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, instanceID, at, cpu, cpu*2, 1.0, 2.0, 3.0,
			memAlloc, memAlloc*2, memAlloc*10, memAlloc*100, goroutines, 100.0, 50.0, 1.0, 2.0,
			0.5, 4, 20.0, 1000.0, 500.0,
			10, 3, mgmtInUse, 2, 1, 50)
	}
	insertPool := func(id, instanceID, poolID string, at int64, maxOpen, inUse, idle, open, wait int) {
		t.Helper()
		mustExec(t, db, `INSERT INTO t_instance_pool_history (
			id, instance_id, pool_id, sampled_at,
			max_open, open_count, in_use, idle, wait_count, wait_duration_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, instanceID, poolID, at, maxOpen, open, inUse, idle, wait, wait*100)
	}
	// 连接固定信息（名称/类型/版本/所属目录）不落采样表，查询时关联 t_conn、t_tree 补齐
	mustExec(t, db, `INSERT INTO t_tree (id, label) VALUES ('dir-1', '生产目录')`)
	mustExec(t, db, `INSERT INTO t_conn (id, name, db_type, db_version, parent_id) VALUES
		('c1', '生产库', 'mysql', '8.0.36', 'dir-1'),
		('c2', '报表库', 'mysql', '8.0.36', NULL),
		('c3', '归档库', 'oracle', '19c', NULL),
		('c5', '空闲库A', 'sqlite', '3.45.0', NULL),
		('c6', '空闲库B', 'sqlite', '3.45.0', NULL),
		('c9', '其他实例库', 'mysql', '8.0.36', NULL)`)
	insertMetric("h1", currentID, base-90000, 10, 100, 10, 1)
	insertMetric("h2", currentID, base-85000, 20, 300, 30, 3)
	insertMetric("h3", currentID, base-30000, 40, 500, 50, 5)
	// 超出 1h 范围的旧数据不应计入
	insertMetric("h-old", currentID, now.Add(-2*time.Hour).UnixMilli(), 99, 999, 99, 9)
	// 其他实例数据只影响其自身趋势
	insertMetric("h-other", "inst-other", base-60000, 5, 50, 5, 1)

	// 同一连接池在同一时间桶内的多条采样应求平均/累加
	insertPool("p1", currentID, "c1", base-90000, 10, 2, 1, 3, 1)
	insertPool("p2", currentID, "c1", base-85000, 10, 4, 2, 5, 2)
	insertPool("p3", currentID, "c1", base-30000, 10, 8, 1, 9, 0)
	insertPool("p4", currentID, "c2", base-85000, 100, 1, 0, 1, 0)
	insertPool("p5", currentID, "c3", base-85000, 10, 9, 0, 9, 0)
	insertPool("p6", currentID, "c5", base-85000, 100, 0, 0, 0, 0)
	insertPool("p7", currentID, "c6", base-85000, 100, 0, 0, 0, 0)
	// 超出范围的旧采样与其他实例采样不应计入
	insertPool("p-old", currentID, "c4", now.Add(-2*time.Hour).UnixMilli(), 10, 5, 0, 5, 0)
	insertPool("p-other", "inst-other", "c9", base-60000, 10, 5, 0, 5, 0)

	resp := buildAdminOverviewHistory(currentID, "1h", now)
	if resp.Range != "1h" || resp.BucketMs != 30000 || resp.InstanceID != currentID {
		t.Fatalf("历史响应元信息错误：%+v", resp)
	}
	if len(resp.Metrics) != 2 || len(resp.ManagementPool) != 2 {
		t.Fatalf("应聚合为 2 个时间桶，实际 metrics=%d mgmt=%d", len(resp.Metrics), len(resp.ManagementPool))
	}
	m0 := resp.Metrics[0]
	if m0.CPUPercent != 15 || m0.SystemCPUPercent != 30 || m0.MemAllocBytes != 200 || m0.Goroutines != 20 {
		t.Errorf("首桶均值错误：%+v", m0)
	}
	if m0.SystemMemUsedBytes == nil || *m0.SystemMemUsedBytes != 2000 ||
		m0.SystemMemTotalBytes == nil || *m0.SystemMemTotalBytes != 20000 {
		t.Errorf("首桶宿主内存均值错误：已用=%v 总量=%v", m0.SystemMemUsedBytes, m0.SystemMemTotalBytes)
	}
	if m0.Load1 == nil || *m0.Load1 != 1 || m0.IOReadBps == nil || *m0.IOReadBps != 100 {
		t.Errorf("首桶可空指标均值错误：%+v", m0)
	}
	if m0.CPULimitCores == nil || *m0.CPULimitCores != 0.5 || m0.NetRxBps == nil || *m0.NetRxBps != 1000 ||
		m0.NetTxBps == nil || *m0.NetTxBps != 500 {
		t.Errorf("首桶容器配额/网络速率均值错误：%+v", m0)
	}
	// 首桶含两条采样，限流次数与时长按桶内合计
	if m0.CPUThrottledCount != 8 || m0.CPUThrottledMs != 40 {
		t.Errorf("首桶限流合计错误：次数=%v 时长=%v", m0.CPUThrottledCount, m0.CPUThrottledMs)
	}
	if resp.Metrics[1].CPUPercent != 40 {
		t.Errorf("第二桶 CPU 均值应为 40，实际 %+v", resp.Metrics[1])
	}
	g0 := resp.ManagementPool[0]
	if g0.InUse != 2 || g0.Idle != 2 || g0.MaxOpen != 10 || g0.WaitCount != 2 {
		t.Errorf("首桶管理库连接池聚合错误：%+v", g0)
	}

	// 连接池按平均使用率高到低排序并返回全部：c3（90%）> c1（55%）> c2（1%）> 空闲库A > 空闲库B
	if len(resp.PoolSeries) != 5 {
		t.Fatalf("连接池趋势应返回全部 5 个连接池，实际 %d", len(resp.PoolSeries))
	}
	if resp.PoolSeries[0].ID != "c3" || resp.PoolSeries[1].ID != "c1" || resp.PoolSeries[2].ID != "c2" ||
		resp.PoolSeries[3].ID != "c5" || resp.PoolSeries[4].ID != "c6" {
		t.Fatalf("连接池趋势排序错误：%+v", resp.PoolSeries)
	}
	c1Series := resp.PoolSeries[1]
	if c1Series.Name != "生产库" || c1Series.DbType != "mysql" || c1Series.DbVersion != "8.0.36" || c1Series.DirName != "生产目录" {
		t.Errorf("连接池趋势元信息错误：%+v", c1Series)
	}
	if len(c1Series.Points) != 2 {
		t.Fatalf("c1 应聚合为 2 个时间桶，实际 %d", len(c1Series.Points))
	}
	cp0 := c1Series.Points[0]
	if cp0.T != base-90000 || cp0.InUse != 3 || cp0.Idle != 1.5 || cp0.Open != 4 || cp0.MaxOpen != 10 || cp0.WaitCount != 3 || cp0.WaitDurationMs != 300 {
		t.Errorf("首桶连接池聚合错误：%+v", cp0)
	}
	if c1Series.Points[1].InUse != 8 {
		t.Errorf("第二桶连接池均值错误：%+v", c1Series.Points[1])
	}

	// 查询其他实例时，管理库连接池仍取当前响应实例视角，连接池趋势只含该实例数据
	other := buildAdminOverviewHistory("inst-other", "1h", now)
	if len(other.Metrics) != 1 || other.Metrics[0].CPUPercent != 5 {
		t.Fatalf("其他实例趋势错误：%+v", other.Metrics)
	}
	if len(other.ManagementPool) != 2 {
		t.Errorf("管理库连接池趋势应固定取当前实例视角，实际 %d 桶", len(other.ManagementPool))
	}
	if len(other.PoolSeries) != 1 || other.PoolSeries[0].ID != "c9" {
		t.Errorf("其他实例连接池趋势应仅包含该实例连接池，实际 %+v", other.PoolSeries)
	}
}

// TestMetricHistory_WriteRetentionAndCleanup 校验采样写入、保留天数配置约束与过期清理。
func TestMetricHistory_WriteRetentionAndCleanup(t *testing.T) {
	db := setupOverviewDB(t)
	withRemoteConfig(t)

	pools := &PoolSnapshot{
		PoolCount: 1,
		Top: []PoolStat{{
			ID: "c1", Name: "生产库", DbType: "mysql", DbVersion: "8.0.36", DirName: "生产目录",
			MaxOpen: 20, Open: 4, InUse: 2, Idle: 2, WaitCount: 1, WaitDurationMs: 30,
		}},
	}
	mgmt := &PoolSnapshot{
		PoolCount: 1,
		Top:       []PoolStat{{ID: "mgmt", Name: "管理库", DbType: "sqlite", MaxOpen: 10, Open: 3, InUse: 1, Idle: 2}},
	}
	hostMemUsed, hostMemTotal := uint64(6<<30), uint64(16<<30)
	netRxBps, netTxBps := 2048.0, 1024.0
	writeMetricHistorySample(db, sysmetrics.Snapshot{
		CPUPercent: 12.5, SystemCPUPercent: 30, MemAllocBytes: 1024, Goroutines: 42,
		SystemMemUsedBytes: &hostMemUsed, SystemMemTotalBytes: &hostMemTotal,
		CPULimitCores: 0.5, CPULimited: true, CPUThrottledCount: 3, CPUThrottledMs: 12.5,
		NetRxBps: &netRxBps, NetTxBps: &netTxBps,
	}, pools, mgmt)

	var count int
	if err := db.Get(&count, `SELECT COUNT(*) FROM t_instance_metric_history WHERE instance_id = ?`, InstanceID()); err != nil {
		t.Fatalf("查询采样记录失败：%v", err)
	}
	if count != 1 {
		t.Fatalf("应写入 1 条采样记录，实际 %d", count)
	}
	var cpu float64
	var mgmtPoolInUse int
	var hostMemUsedBytes, hostMemTotalBytes int64
	var cpuLimitCores, throttledMs, netRxBpsVal, netTxBpsVal float64
	var throttledCount int64
	if err := db.QueryRow(`SELECT cpu_percent, mgmt_pool_in_use, system_mem_used_bytes, system_mem_total_bytes,
		cpu_limit_cores, cpu_throttled_count, cpu_throttled_ms, net_rx_bps, net_tx_bps
		FROM t_instance_metric_history WHERE instance_id = ?`, InstanceID()).
		Scan(&cpu, &mgmtPoolInUse, &hostMemUsedBytes, &hostMemTotalBytes,
			&cpuLimitCores, &throttledCount, &throttledMs, &netRxBpsVal, &netTxBpsVal); err != nil {
		t.Fatalf("读取采样字段失败：%v", err)
	}
	if cpu != 12.5 || mgmtPoolInUse != 1 || hostMemUsedBytes != 6<<30 || hostMemTotalBytes != 16<<30 {
		t.Errorf("采样字段错误：cpu=%v mgmtPoolInUse=%d hostMem=%d/%d", cpu, mgmtPoolInUse, hostMemUsedBytes, hostMemTotalBytes)
	}
	if cpuLimitCores != 0.5 || throttledCount != 3 || throttledMs != 12.5 || netRxBpsVal != 2048 || netTxBpsVal != 1024 {
		t.Errorf("容器口径采样字段错误：limit=%v throttled=%d/%v net=%v/%v",
			cpuLimitCores, throttledCount, throttledMs, netRxBpsVal, netTxBpsVal)
	}
	var poolID string
	var poolInUse, poolMaxOpen int
	var poolWaitCount int64
	if err := db.QueryRow(`SELECT pool_id, in_use, max_open, wait_count FROM t_instance_pool_history WHERE instance_id = ?`, InstanceID()).Scan(&poolID, &poolInUse, &poolMaxOpen, &poolWaitCount); err != nil {
		t.Fatalf("读取连接池采样失败：%v", err)
	}
	if poolID != "c1" || poolInUse != 2 || poolMaxOpen != 20 || poolWaitCount != 1 {
		t.Errorf("连接池采样字段错误：id=%s inUse=%d maxOpen=%d wait=%d", poolID, poolInUse, poolMaxOpen, poolWaitCount)
	}

	// 保留天数配置：1-7 天有效，越界/非法值回退或收敛
	setRetention := func(v string) {
		mustExec(t, db, `INSERT INTO t_system_config (id, config_key, config_value, config_type) VALUES ('ret', 'system.metricRetentionDays', ?, 'system')
			ON CONFLICT(config_key) DO UPDATE SET config_value = excluded.config_value`, v)
	}
	setRetention("3")
	if got := metricRetentionDays(db); got != 3 {
		t.Errorf("配置 3 天应生效，实际 %d", got)
	}
	setRetention("99")
	if got := metricRetentionDays(db); got != maxMetricRetentionDays {
		t.Errorf("超过上限应收敛为 %d，实际 %d", maxMetricRetentionDays, got)
	}
	setRetention("bad")
	if got := metricRetentionDays(db); got != defaultMetricRetentionDays {
		t.Errorf("非法配置应回退默认 %d，实际 %d", defaultMetricRetentionDays, got)
	}
	setRetention("1")

	oldAt := time.Now().Add(-48 * time.Hour).UnixMilli()
	mustExec(t, db, `INSERT INTO t_instance_metric_history (id, instance_id, sampled_at, cpu_percent) VALUES ('old', ?, ?, 1)`, InstanceID(), oldAt)
	mustExec(t, db, `INSERT INTO t_instance_pool_history (id, instance_id, pool_id, sampled_at, in_use) VALUES ('p-old', ?, 'c1', ?, 1)`, InstanceID(), oldAt)
	cleanupExpiredMetricHistory()
	if err := db.Get(&count, `SELECT COUNT(*) FROM t_instance_metric_history WHERE id = 'old'`); err != nil {
		t.Fatalf("查询清理结果失败：%v", err)
	}
	if count != 0 {
		t.Fatalf("超过保留期的采样应被清理，实际剩余 %d", count)
	}
	if err := db.Get(&count, `SELECT COUNT(*) FROM t_instance_pool_history WHERE id = 'p-old'`); err != nil {
		t.Fatalf("查询连接池清理结果失败：%v", err)
	}
	if count != 0 {
		t.Fatalf("超过保留期的连接池采样应被清理，实际剩余 %d", count)
	}
	if err := db.Get(&count, `SELECT COUNT(*) FROM t_instance_metric_history WHERE id <> 'old'`); err != nil {
		t.Fatalf("查询保留记录失败：%v", err)
	}
	if count == 0 {
		t.Errorf("保留期内的采样不应被清理")
	}
	if err := db.Get(&count, `SELECT COUNT(*) FROM t_instance_pool_history WHERE id <> 'p-old'`); err != nil {
		t.Fatalf("查询保留连接池记录失败：%v", err)
	}
	if count == 0 {
		t.Errorf("保留期内的连接池采样不应被清理")
	}
}

// TestAdminOverviewHistoryHandler_Validation 校验趋势接口参数校验与空数组兜底。
func TestAdminOverviewHistoryHandler_Validation(t *testing.T) {
	setupOverviewDB(t)
	withRemoteConfig(t)

	call := func(query string) (int, json.RawMessage) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/admin/overview/history"+query, nil)
		GetAdminOverviewHistoryHandler(rec, req)
		var envelope struct {
			Code int             `json:"code"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("解析响应信封失败：%v body=%s", err, rec.Body.String())
		}
		return envelope.Code, envelope.Data
	}

	if code, _ := call("?range=bad"); code != 400 {
		t.Fatalf("非法范围应返回 400，实际 %d", code)
	}
	code, data := call("?range=1h")
	if code != 200 {
		t.Fatalf("合法请求应返回 200，实际 %d", code)
	}
	var resp overviewHistoryResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		t.Fatalf("解析历史响应失败：%v", err)
	}
	if resp.Metrics == nil || resp.PoolSeries == nil || resp.ManagementPool == nil {
		t.Errorf("无历史数据时应返回空数组而非 null：%+v", resp)
	}
	if resp.InstanceID != InstanceID() || resp.Range != "1h" {
		t.Errorf("默认应返回当前实例与 1h 范围：%+v", resp)
	}
}

// TestGetManagementDBInfo_Cached 校验管理库固定信息只采集一次，后续复用缓存。
func TestGetManagementDBInfo_Cached(t *testing.T) {
	db := setupOverviewDB(t)

	info := getManagementDBInfo(db)
	if info.Type != "sqlite" || info.Version == "" {
		t.Fatalf("管理库信息采集不完整：%+v", info)
	}
	if mgmtDBInfoValue == nil {
		t.Fatalf("首次采集成功后应写入缓存")
	}
	// 关闭连接后仍可命中缓存，证明未重复查询管理库
	_ = db.Close()
	cached := getManagementDBInfo(db)
	if cached != info {
		t.Fatalf("再次读取应复用缓存：%+v != %+v", cached, info)
	}
}
