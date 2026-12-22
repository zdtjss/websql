package database

import (
	"os"
	"strings"
	"testing"

	"websql/internal/config"

	"github.com/jmoiron/sqlx"
)

// TestMain 注入空配置：GetConn 会读 config.Get().DB 的连接池参数，
// 而单测环境不会加载 config.json（未注入时 Get() 返回 nil）。
func TestMain(m *testing.M) {
	config.SetActive(&config.Config{})
	os.Exit(m.Run())
}

// TestCreateKey_TempConnIsolated 复现 D1：未保存的连接（Id 为空）不能共用同一个池 key，
// 否则「测完 A 库再测 B 库」会复用 A 的连接。
func TestCreateKey_TempConnIsolated(t *testing.T) {
	a := &DBParam{DbType: "mysql", User: "root", Pwd: "p1", Url: "tcp(10.0.0.1:3306)/db_a"}
	b := &DBParam{DbType: "mysql", User: "root", Pwd: "p2", Url: "tcp(10.0.0.2:3306)/db_b"}

	keyA, keyB := createKey(a), createKey(b)
	if keyA == keyB {
		t.Fatalf("不同目标的临时连接不应共用池 key: %q", keyA)
	}
	if keyA == "" || keyB == "" {
		t.Fatalf("临时连接必须生成非空 key，实际: %q / %q", keyA, keyB)
	}
	if !strings.HasPrefix(keyA, "tmp:") {
		t.Errorf("临时连接 key 应以 tmp: 前缀标识，实际 %q", keyA)
	}

	// 完全相同的目标应命中同一个池（避免重复建池）
	sameAsA := &DBParam{DbType: "mysql", User: "root", Pwd: "p1", Url: "tcp(10.0.0.1:3306)/db_a"}
	if createKey(sameAsA) != keyA {
		t.Errorf("相同目标应复用同一个池 key")
	}

	// 口令不同也必须视为不同目标
	diffPwd := *a
	diffPwd.Pwd = "p1-changed"
	if createKey(&diffPwd) == keyA {
		t.Errorf("口令不同应生成不同的池 key")
	}
}

// TestCreateKey_SavedConnUsesId 已保存连接仍以 Id 为 key，保持既有行为不变。
func TestCreateKey_SavedConnUsesId(t *testing.T) {
	p := &DBParam{Id: "1234567890", DbType: "mysql", Url: "tcp(127.0.0.1:3306)/db"}
	if got := createKey(p); got != "1234567890" {
		t.Fatalf("已保存连接应以 Id 为 key，实际 %q", got)
	}
}

// TestTempConnKey_NoPlaintextPwd key 会被写入日志，禁止包含明文口令。
func TestTempConnKey_NoPlaintextPwd(t *testing.T) {
	secret := "Sup3rSecretPwd!"
	key := createKey(&DBParam{DbType: "mysql", User: "root", Pwd: secret, Url: "tcp(127.0.0.1:3306)/db"})
	if strings.Contains(key, secret) {
		t.Fatalf("临时连接 key 不得包含明文口令: %q", key)
	}
}

// TestWithTempConn_ReleasesPool 一次性连接执行完必须从池中移除，不留 goroutine/连接。
func TestWithTempConn_ReleasesPool(t *testing.T) {
	param := &DBParam{DbType: "sqlite", Url: ":memory:"}

	called := false
	err := WithTempConn(param, func(db *sqlx.DB) error {
		called = true
		if db == nil {
			t.Fatal("回调收到 nil 连接")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("一次性连接执行失败: %v", err)
	}
	if !called {
		t.Fatal("回调未被调用")
	}

	dbMapMu.RLock()
	remaining := len(DBMap)
	dbMapMu.RUnlock()
	if remaining != 0 {
		t.Fatalf("一次性连接应从池中释放，实际仍有 %d 个池", remaining)
	}
}

// TestPoolStats_ExcludesTempPools 监控快照只包含正式连接池（带连接名称），排除一次性临时连接池。
func TestPoolStats_ExcludesTempPools(t *testing.T) {
	userDB, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("打开用户连接池失败: %v", err)
	}
	userDB.SetMaxOpenConns(7)
	tempDB, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("打开临时连接池失败: %v", err)
	}
	tempDB.SetMaxOpenConns(3)

	dbMapMu.Lock()
	DBMap["conn-1"] = userDB
	dbMeta["conn-1"] = poolMeta{Name: "生产库", DbType: "mysql", DbVersion: "8.0.36", DirName: "生产目录"}
	DBMap["tmp:test"] = tempDB
	dbMeta["tmp:test"] = poolMeta{Name: "临时连接", DbType: "mysql", Temp: true}
	dbMapMu.Unlock()
	t.Cleanup(func() {
		dbMapMu.Lock()
		delete(DBMap, "conn-1")
		delete(dbMeta, "conn-1")
		delete(DBMap, "tmp:test")
		delete(dbMeta, "tmp:test")
		dbMapMu.Unlock()
		_ = userDB.Close()
		_ = tempDB.Close()
	})

	stats := PoolStats()
	if len(stats) != 1 {
		t.Fatalf("应仅返回正式连接池，实际 %d 个: %+v", len(stats), stats)
	}
	s := stats[0]
	if s.ID != "conn-1" || s.Name != "生产库" || s.DbType != "mysql" || s.MaxOpen != 7 {
		t.Fatalf("连接池快照字段错误: %+v", s)
	}
	if s.DbVersion != "8.0.36" || s.DirName != "生产目录" {
		t.Fatalf("连接池应携带连接建立时缓存的版本与所属目录: %+v", s)
	}
}

// TestGetConn_PerConnMaxOpenConns 连接级最大连接数应覆盖全局配置，且对已存在的连接池动态生效。
func TestGetConn_PerConnMaxOpenConns(t *testing.T) {
	param := &DBParam{Id: "conn-maxopen-test", DbType: "sqlite", Url: ":memory:", MaxOpenConns: 3}
	db, err := GetConn(param)
	if err != nil {
		t.Fatalf("创建连接池失败: %v", err)
	}
	t.Cleanup(func() { ReleaseConn(param) })
	if got := db.Stats().MaxOpenConnections; got != 3 {
		t.Fatalf("连接级最大连接数应生效为 3，实际 %d", got)
	}

	// 修改连接级上限后再次获取同一个池，应直接应用新上限
	updated := *param
	updated.MaxOpenConns = 7
	same, err := GetConn(&updated)
	if err != nil {
		t.Fatalf("复用连接池失败: %v", err)
	}
	if same != db {
		t.Fatal("相同 key 应复用同一个连接池")
	}
	if got := db.Stats().MaxOpenConnections; got != 7 {
		t.Fatalf("连接级最大连接数修改后应生效为 7，实际 %d", got)
	}

	// 未携带连接级上限的调用方（MaxOpenConns=0）复用已有池时不得把上限重置为全局默认
	plain := &DBParam{Id: "conn-maxopen-test", DbType: "sqlite", Url: ":memory:"}
	if _, err := GetConn(plain); err != nil {
		t.Fatalf("不带连接级上限复用连接池失败: %v", err)
	}
	if got := db.Stats().MaxOpenConnections; got != 7 {
		t.Fatalf("MaxOpenConns=0 的调用方不应重置连接级上限，实际 %d", got)
	}
}

// TestWithTempConn_ConvertsPanicToError 连接失败必须返回 error 而不是 panic 到 HTTP 层。
func TestWithTempConn_ConvertsPanicToError(t *testing.T) {
	param := &DBParam{DbType: "mysql", Url: "tcp(127.0.0.1:1)/not_exists"}
	err := WithTempConn(param, func(db *sqlx.DB) error { return nil })
	if err == nil {
		t.Fatal("不可达的数据库应返回 error")
	}
}
