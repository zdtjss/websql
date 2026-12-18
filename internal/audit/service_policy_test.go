package audit

import (
	"path/filepath"
	"testing"
	"time"

	"websql/internal/pkg/dbaccess"

	"github.com/jmoiron/sqlx"
)

func defaultTestConfig() *AuditConfig {
	return &AuditConfig{
		Enabled:          true,
		RecordQuery:      false,
		RecordWrite:      true,
		RecordDangerous:  true,
		RecordAgentTools: true,
		RecordSQLEditor:  true,
		RetentionDays:    90,
		MinRiskLevel:     "low",
	}
}

// TestShouldRecord_TypeSwitches 校验所有已知事件类型都受对应审计类型开关控制，导出始终可留痕。
func TestShouldRecord_TypeSwitches(t *testing.T) {
	cases := []struct {
		name   string
		entry  *AuditEntry
		mutate func(cfg *AuditConfig)
		want   bool
	}{
		{name: "只读查询默认不记录", entry: &AuditEntry{Source: "sqleditor", SQLType: "SELECT", RiskLevel: "low"}, want: false},
		{name: "开启只读查询后记录", entry: &AuditEntry{Source: "sqleditor", SQLType: "SELECT", RiskLevel: "low"}, mutate: func(cfg *AuditConfig) { cfg.RecordQuery = true }, want: true},
		{name: "导出不受只读查询开关影响", entry: &AuditEntry{Source: "export", SQLType: "EXPORT", RiskLevel: "medium"}, want: true},
		{name: "Agent 导出默认记录", entry: &AuditEntry{Source: "agent", SQLType: "EXPORT", RiskLevel: "low"}, want: true},
		{name: "DDL 默认记录", entry: &AuditEntry{Source: "ddl", SQLType: "DDL", RiskLevel: "high"}, want: true},
		{name: "关闭高风险后不记录 DDL", entry: &AuditEntry{Source: "ddl", SQLType: "DDL", RiskLevel: "high"}, mutate: func(cfg *AuditConfig) { cfg.RecordDangerous = false }, want: false},
		{name: "关闭高风险后不记录备份恢复", entry: &AuditEntry{Source: "backup", SQLType: "RESTORE", RiskLevel: "high"}, mutate: func(cfg *AuditConfig) { cfg.RecordDangerous = false }, want: false},
		{name: "关闭高风险后不记录权限变更", entry: &AuditEntry{Source: "permission", SQLType: "PERMISSION_CHANGE", RiskLevel: "high"}, mutate: func(cfg *AuditConfig) { cfg.RecordDangerous = false }, want: false},
		{name: "关闭高风险后不记录库账号变更", entry: &AuditEntry{Source: "dbadmin", SQLType: "DB_PRIVILEGE", RiskLevel: "high"}, mutate: func(cfg *AuditConfig) { cfg.RecordDangerous = false }, want: false},
		{name: "关闭高风险后不记录 Agent 命令执行", entry: &AuditEntry{Source: "agent", SQLType: "SHELL", RiskLevel: "medium"}, mutate: func(cfg *AuditConfig) { cfg.RecordDangerous = false }, want: false},
		{name: "关闭高风险后不记录代码生成导出", entry: &AuditEntry{Source: "agent", SQLType: "CODEGEN", RiskLevel: "medium"}, mutate: func(cfg *AuditConfig) { cfg.RecordDangerous = false }, want: false},
		{name: "数据同步默认记录", entry: &AuditEntry{Source: "datasync", SQLType: "SYNC", RiskLevel: "medium"}, want: true},
		{name: "关闭写操作后不记录数据同步", entry: &AuditEntry{Source: "datasync", SQLType: "SYNC", RiskLevel: "medium"}, mutate: func(cfg *AuditConfig) { cfg.RecordWrite = false }, want: false},
		{name: "关闭写操作后不记录导入", entry: &AuditEntry{Source: "import", SQLType: "IMPORT", RiskLevel: "high"}, mutate: func(cfg *AuditConfig) { cfg.RecordWrite = false }, want: false},
		{name: "关闭写操作后不记录 Agent 文件写入", entry: &AuditEntry{Source: "agent", SQLType: "FS_WRITE", RiskLevel: "medium"}, mutate: func(cfg *AuditConfig) { cfg.RecordWrite = false }, want: false},
		{name: "内部安全事件仍落库供安全留痕", entry: &AuditEntry{Source: "agent", SQLType: "SEC_OUTPUT", RiskLevel: "high"}, want: true},
		{name: "关闭 Agent 工具审计后不记录内部事件", entry: &AuditEntry{Source: "agent", SQLType: "SEC_OUTPUT", RiskLevel: "high"}, mutate: func(cfg *AuditConfig) { cfg.RecordAgentTools = false }, want: false},
		{name: "总开关关闭时不记录", entry: &AuditEntry{Source: "export", SQLType: "EXPORT", RiskLevel: "medium"}, mutate: func(cfg *AuditConfig) { cfg.Enabled = false }, want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := defaultTestConfig()
			if tc.mutate != nil {
				tc.mutate(cfg)
			}
			svc := &AuditService{config: cfg}
			if got := svc.ShouldRecord(tc.entry); got != tc.want {
				t.Fatalf("ShouldRecord(%s/%s) = %v, want %v", tc.entry.Source, tc.entry.SQLType, got, tc.want)
			}
		})
	}
}

// TestQueryAuditLogs_HidesInternalEvents 校验 AI 内部事件不出现在审计日志列表与总数中。
func TestQueryAuditLogs_HidesInternalEvents(t *testing.T) {
	db, err := sqlx.Open("sqlite", filepath.Join(t.TempDir(), "audit_query.db"))
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE t_audit_log (
		id TEXT PRIMARY KEY, user_id TEXT, user_name TEXT, conn_id TEXT, conn_name TEXT,
		schema_name TEXT, session_id TEXT, sql_text TEXT, sql_type TEXT, risk_level TEXT,
		status TEXT NOT NULL DEFAULT 'success', source TEXT NOT NULL DEFAULT 'sqleditor',
		tool_name TEXT, affected_rows INTEGER DEFAULT 0, exec_time_ms INTEGER DEFAULT 0,
		exec_time DATETIME DEFAULT CURRENT_TIMESTAMP, error_msg TEXT, client_ip TEXT
	)`)
	if err != nil {
		t.Fatalf("建表失败：%v", err)
	}
	dbaccess.Init(db)
	t.Cleanup(func() {
		dbaccess.Init(nil)
		_ = db.Close()
	})

	now := time.Now()
	rows := []struct {
		id, sqlType, source, risk, status string
		at                                time.Time
	}{
		{"n1", "SELECT", "agent", "low", "success", now},
		{"n2", "UPDATE", "sqleditor", "medium", "success", now.Add(-time.Second)},
		{"i1", "SEC_OUTPUT", "agent", "high", "denied", now.Add(-2 * time.Second)},
		{"i2", "TOOL_RESULT_RETAINED", "agent", "high", "info", now.Add(-3 * time.Second)},
		{"i3", "SEC_PERSIST", "agent", "high", "denied", now.Add(-4 * time.Second)},
	}
	for _, r := range rows {
		_, err := db.Exec(`INSERT INTO t_audit_log
			(id, user_id, user_name, conn_id, conn_name, schema_name, session_id, sql_text, sql_type,
			 risk_level, status, source, tool_name, affected_rows, exec_time_ms, exec_time, error_msg, client_ip)
			VALUES (?, 'u1', '用户', 'c1', '连接', '', '', 'select 1', ?, ?, ?, ?, ?, 0, 0, ?, '', '')`,
			r.id, r.sqlType, r.risk, r.status, r.source, "tool", r.at)
		if err != nil {
			t.Fatalf("插入审计记录失败：%v", err)
		}
	}

	logs, total, err := queryAuditLogs("", "", "", "", "", "", "", "", "", 1, 20)
	if err != nil {
		t.Fatalf("查询审计日志失败：%v", err)
	}
	if total != 2 || len(logs) != 2 {
		t.Fatalf("列表应隐藏内部事件，应有 2 条，实际 total=%d len=%d", total, len(logs))
	}
	for _, l := range logs {
		if l.ID == "i1" || l.ID == "i2" || l.ID == "i3" {
			t.Fatalf("内部事件不应出现在审计日志列表：%+v", l)
		}
	}
}
