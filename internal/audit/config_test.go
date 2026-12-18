package audit

import (
	"path/filepath"
	"sync/atomic"
	"testing"

	"websql/internal/pkg/dbaccess"

	"github.com/jmoiron/sqlx"
)

// TestSaveAuditConfigToDB_TxBumpAndHook 审计配置批量写入同一事务、递增配置修订号并触发保存后刷新钩子。
func TestSaveAuditConfigToDB_TxBumpAndHook(t *testing.T) {
	db, err := sqlx.Open("sqlite", filepath.Join(t.TempDir(), "audit_cfg.db"))
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	db.SetMaxOpenConns(1)
	stmts := []string{
		`CREATE TABLE t_system_config (
			id TEXT PRIMARY KEY, config_key TEXT UNIQUE, config_value TEXT,
			config_type TEXT, remark TEXT, create_time DATETIME, update_time DATETIME
		)`,
		`CREATE TABLE t_config_revision (
			id INTEGER PRIMARY KEY, revision BIGINT NOT NULL DEFAULT 0, updated_at DATETIME
		)`,
		`INSERT INTO t_config_revision (id, revision, updated_at) VALUES (1, 0, CURRENT_TIMESTAMP)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("建表失败：%v", err)
		}
	}
	dbaccess.Init(db)
	t.Cleanup(func() {
		dbaccess.Init(nil)
		SetConfigRevisionBumper(nil)
		SetConfigSavedHook(nil)
		_ = db.Close()
	})

	bumpCalls := 0
	SetConfigRevisionBumper(func(tx *sqlx.Tx) error {
		bumpCalls++
		_, err := tx.Exec(`UPDATE t_config_revision SET revision = revision + 1 WHERE id = 1`)
		return err
	})
	var savedHookCalled atomic.Int32
	SetConfigSavedHook(func() { savedHookCalled.Add(1) })

	SaveAuditConfigToDB(&AuditConfig{
		Enabled: true, RecordQuery: true, RecordWrite: false, RecordDangerous: true,
		RecordAgentTools: false, RecordSQLEditor: true, RetentionDays: 30, MinRiskLevel: "medium",
	})

	if bumpCalls != 1 {
		t.Fatalf("审计配置保存应递增修订号一次，实际 %d", bumpCalls)
	}
	var revision uint64
	if err := db.Get(&revision, `SELECT revision FROM t_config_revision WHERE id = 1`); err != nil {
		t.Fatalf("读取修订号失败：%v", err)
	}
	if revision != 1 {
		t.Fatalf("修订号应为 1，实际 %d", revision)
	}
	var keyCount int
	if err := db.Get(&keyCount, `SELECT COUNT(*) FROM t_system_config WHERE config_type = 'audit'`); err != nil {
		t.Fatalf("统计审计配置失败：%v", err)
	}
	if keyCount != 8 {
		t.Fatalf("应写入 8 项审计配置，实际 %d", keyCount)
	}
	var minRisk, recordQuery string
	if err := db.Get(&minRisk, `SELECT config_value FROM t_system_config WHERE config_key = 'audit.minRiskLevel'`); err != nil {
		t.Fatalf("读取审计配置失败：%v", err)
	}
	if err := db.Get(&recordQuery, `SELECT config_value FROM t_system_config WHERE config_key = 'audit.recordQuery'`); err != nil {
		t.Fatalf("读取审计配置失败：%v", err)
	}
	if minRisk != "medium" || recordQuery != "true" {
		t.Fatalf("审计配置值错误：minRisk=%q recordQuery=%q", minRisk, recordQuery)
	}
	if savedHookCalled.Load() != 1 {
		t.Fatalf("保存后刷新钩子应调用一次，实际 %d", savedHookCalled.Load())
	}
}
