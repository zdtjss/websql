package system

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"websql/internal/config"
	"websql/internal/pkg/dbaccess"

	"github.com/jmoiron/sqlx"
)

func setupConfigRevisionDB(t *testing.T) *sqlx.DB {
	t.Helper()
	db, err := sqlx.Open("sqlite", filepath.Join(t.TempDir(), "config_revision.db"))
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
			t.Fatalf("建表失败：%v\n%s", err, s)
		}
	}
	dbaccess.Init(db)
	t.Cleanup(func() {
		dbaccess.Init(nil)
		_ = db.Close()
	})
	return db
}

func resetConfigRevisionState() {
	configRevisionMu.Lock()
	configRevisionKnown = 0
	configRevisionLoaded = false
	configRevisionMu.Unlock()
	configRevisionWatcherOnce = sync.Once{}
	configRevisionStopCh = nil
	configRevisionStopOnce = sync.Once{}
	SetConfigRefreshHook(nil)
}

func withTestConfig(t *testing.T, cfg *config.Config) {
	t.Helper()
	old := config.Get()
	config.SetActive(cfg)
	t.Cleanup(func() {
		config.SetActive(old)
		SetConfigRefreshHook(nil)
	})
}

// TestSaveSystemConfigs_BumpsRevisionOnceAndRefreshesLocal 批量保存只递增一次修订号并立即刷新本实例内存。
func TestSaveSystemConfigs_BumpsRevisionOnceAndRefreshesLocal(t *testing.T) {
	db := setupConfigRevisionDB(t)
	resetConfigRevisionState()
	cfg := &config.Config{}
	withTestConfig(t, cfg)

	err := SaveSystemConfigs([]*SystemConfigSave{
		{ConfigKey: "system.outterUser", ConfigValue: "http://external", ConfigType: "system"},
		{ConfigKey: "system.allowedIP", ConfigValue: `["10.0.0.1"]`, ConfigType: "system"},
	})
	if err != nil {
		t.Fatalf("保存配置失败：%v", err)
	}

	var revision uint64
	if err := db.Get(&revision, `SELECT revision FROM t_config_revision WHERE id = 1`); err != nil {
		t.Fatalf("读取修订号失败：%v", err)
	}
	if revision != 1 {
		t.Fatalf("批量保存应只递增一次修订号，实际 %d", revision)
	}
	if cfg.OutterUser != "http://external" {
		t.Errorf("保存后本实例应立即可见 OutterUser，实际 %q", cfg.OutterUser)
	}
	if len(cfg.AllowedIP) != 1 || cfg.AllowedIP[0] != "10.0.0.1" {
		t.Errorf("保存后本实例应立即可见 AllowedIP，实际 %v", cfg.AllowedIP)
	}

	// 再次保存单条配置：修订号继续递增
	if err := SaveSystemConfigs([]*SystemConfigSave{
		{ConfigKey: "system.defaultHomepage", ConfigValue: "classical", ConfigType: "system"},
	}); err != nil {
		t.Fatalf("第二次保存失败：%v", err)
	}
	if err := db.Get(&revision, `SELECT revision FROM t_config_revision WHERE id = 1`); err != nil {
		t.Fatalf("读取修订号失败：%v", err)
	}
	if revision != 2 {
		t.Fatalf("第二次保存后修订号应为 2，实际 %d", revision)
	}
}

// TestSyncConfigRevision_RefreshesWhenRemoteInstanceSaved 模拟实例 A 保存后实例 B 对账刷新。
func TestSyncConfigRevision_RefreshesWhenRemoteInstanceSaved(t *testing.T) {
	db := setupConfigRevisionDB(t)
	resetConfigRevisionState()
	cfg := &config.Config{}
	withTestConfig(t, cfg)

	// 初次基线同步：只记录修订号不刷新
	if changed, err := SyncConfigRevision(); err != nil || changed {
		t.Fatalf("首次基线同步应成功且 changed=false，实际 changed=%v err=%v", changed, err)
	}

	// 模拟实例 A：直接写库并递增修订号（不触发本实例内存刷新）
	if _, err := db.Exec(`INSERT INTO t_system_config (id, config_key, config_value, config_type, remark) VALUES ('1','system.outterUser','http://from-a','system','外部用户认证接口 URL')`); err != nil {
		t.Fatalf("写入配置失败：%v", err)
	}
	tx, err := db.Beginx()
	if err != nil {
		t.Fatalf("开启事务失败：%v", err)
	}
	if err := BumpConfigRevisionTx(tx); err != nil {
		t.Fatalf("递增修订号失败：%v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("提交失败：%v", err)
	}
	if cfg.OutterUser == "http://from-a" {
		t.Fatal("对账前本实例内存不应变化")
	}

	hookCalled := 0
	SetConfigRefreshHook(func() { hookCalled++ })

	changed, err := SyncConfigRevision()
	if err != nil {
		t.Fatalf("对账失败：%v", err)
	}
	if !changed {
		t.Fatal("修订号变化后应返回 changed=true")
	}
	if cfg.OutterUser != "http://from-a" {
		t.Errorf("对账后应刷新 OutterUser，实际 %q", cfg.OutterUser)
	}
	if hookCalled != 1 {
		t.Errorf("统一刷新钩子应被调用一次，实际 %d", hookCalled)
	}

	// 再次对账：修订号未变化，不重复刷新
	changed, err = SyncConfigRevision()
	if err != nil || changed {
		t.Fatalf("修订号未变化时不应刷新：changed=%v err=%v", changed, err)
	}
}

// TestSaveAllSystemConfigHandler_PartialUpdate 部分保存只更新提交的字段，不覆盖其他配置。
func TestSaveAllSystemConfigHandler_PartialUpdate(t *testing.T) {
	db := setupConfigRevisionDB(t)
	resetConfigRevisionState()
	withTestConfig(t, &config.Config{})

	if err := SaveSystemConfigs([]*SystemConfigSave{
		{ConfigKey: "system.outterUser", ConfigValue: "http://keep", ConfigType: "system", Remark: "外部认证"},
		{ConfigKey: "system.maxContext", ConfigValue: "100", ConfigType: "system", Remark: "其他配置"},
	}); err != nil {
		t.Fatalf("准备配置失败：%v", err)
	}

	req := httptest.NewRequest("POST", "/api/system/config/all/save", strings.NewReader(`{"defaultHomepage":"classical"}`))
	rec := httptest.NewRecorder()
	SaveAllSystemConfigHandler(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"code":200`) {
		t.Fatalf("保存接口失败：code=%d body=%s", rec.Code, rec.Body.String())
	}

	vals := map[string]string{}
	rows, err := db.Query(`SELECT config_key, config_value FROM t_system_config`)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatalf("扫描失败：%v", err)
		}
		vals[k] = v
	}
	if vals["system.outterUser"] != "http://keep" || vals["system.maxContext"] != "100" {
		t.Errorf("未提交字段被覆盖：%v", vals)
	}
	if vals["system.defaultHomepage"] != "classical" {
		t.Errorf("提交字段未保存：%v", vals)
	}
	var revision uint64
	if err := db.Get(&revision, `SELECT revision FROM t_config_revision WHERE id = 1`); err != nil {
		t.Fatalf("读取修订号失败：%v", err)
	}
	if revision != 2 {
		t.Errorf("部分保存应再递增一次修订号（准备 + 保存 = 2），实际 %d", revision)
	}
}

// TestStartConfigRevisionWatcher_LocalModeSkipped 本地/桌面模式不启动对账循环。
func TestStartConfigRevisionWatcher_LocalModeSkipped(t *testing.T) {
	resetConfigRevisionState()
	cfg := &config.Config{IsRemote: false}
	withTestConfig(t, cfg)
	t.Cleanup(resetConfigRevisionState)

	StartConfigRevisionWatcher()
	if configRevisionStopCh != nil {
		t.Fatal("本地模式不应启动配置修订号对账循环")
	}
}

// TestBumpConfigRevisionTx_EnsuresRow 存量库缺行时自动补建并递增；空事务必须报错。
func TestBumpConfigRevisionTx_EnsuresRow(t *testing.T) {
	db := setupConfigRevisionDB(t)
	if _, err := db.Exec(`DELETE FROM t_config_revision`); err != nil {
		t.Fatalf("清理单行失败：%v", err)
	}
	if err := BumpConfigRevisionTx(nil); err == nil {
		t.Fatal("空事务必须报错")
	}

	tx, err := db.Beginx()
	if err != nil {
		t.Fatalf("开启事务失败：%v", err)
	}
	if err := BumpConfigRevisionTx(tx); err != nil {
		t.Fatalf("缺行时递增失败：%v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("提交失败：%v", err)
	}
	var revision uint64
	if err := db.Get(&revision, `SELECT revision FROM t_config_revision WHERE id = 1`); err != nil {
		t.Fatalf("读取修订号失败：%v", err)
	}
	if revision != 1 {
		t.Fatalf("补建后修订号应为 1，实际 %d", revision)
	}
}
