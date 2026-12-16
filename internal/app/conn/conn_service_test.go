package conn

import (
	"errors"
	"testing"

	"websql/internal/pkg/crypto"
)

// TestSaveConn_RejectsMissingParentDir 冻结「连接不能挂到未落库的临时目录」：
// 连接管理页新增目录时前端先用 temp_node_* 占位，若目录未保存就直接保存连接，
// t_conn.parent_id 会悬空，经典视图按目录精确匹配将看不到该连接。
func TestSaveConn_RejectsMissingParentDir(t *testing.T) {
	db := setupConnRepoDB(t)
	repo := NewConnRepo(db)
	svc := NewConnService(repo)

	// 目录存在性校验：已落库目录命中 1 条，临时目录 0 条
	if n, err := repo.CountDirById("d1"); err != nil || n != 1 {
		t.Fatalf("已落库目录应命中 1 条：n=%d err=%v", n, err)
	}
	if n, err := repo.CountDirById("temp_node_1797312551594_0"); err != nil || n != 0 {
		t.Fatalf("未落库目录不应命中：n=%d err=%v", n, err)
	}

	name := "新连接"
	cfg := &ConnCfg{Name: &name, ParentId: NullStr("temp_node_1797312551594_0"), DbType: "mysql"}
	if _, err := svc.SaveConn(cfg); !errors.Is(err, ErrConnParentNotFound) {
		t.Fatalf("目录不存在时应返回 ErrConnParentNotFound，实际 %v", err)
	}
}

// TestFillSecretsFromStore_LegacyPwd 冻结「口令不下发前端」前提下的测试/保存链路：
// 前端提交的已有连接不带口令，服务端必须按 id 回查并解密库内口令，
// 否则会用空口令连库，被数据库拒绝成「用户名或口令错误」。
func TestFillSecretsFromStore_LegacyPwd(t *testing.T) {
	db := setupConnRepoDB(t)
	enc, err := crypto.AESEncode("s3cret")
	if err != nil {
		t.Fatalf("加密测试口令失败：%v", err)
	}
	if _, err := db.Exec("update t_conn set user = 'root', pwd = ? where id = 'c-dir'", enc); err != nil {
		t.Fatalf("写入测试口令失败：%v", err)
	}
	svc := &connService{repo: NewConnRepo(db)}

	// 请求不带口令（浏览器侧已置空）：回填库内明文
	cfg := &ConnCfg{Id: "c-dir", DbType: "mysql"}
	svc.fillSecretsFromStore(cfg)
	if cfg.Pwd == nil || *cfg.Pwd != "s3cret" {
		t.Fatalf("应回填库内口令 s3cret，实际 %v", cfg.Pwd)
	}

	// 请求自带口令（用户重新输入）：以请求为准，不被库内值覆盖
	typed := "typed-pwd"
	typedCfg := &ConnCfg{Id: "c-dir", DbType: "mysql", Pwd: &typed}
	svc.fillSecretsFromStore(typedCfg)
	if *typedCfg.Pwd != "typed-pwd" {
		t.Fatalf("请求自带口令时不应被覆盖，实际 %s", *typedCfg.Pwd)
	}

	// 新建连接（无 id）：不做任何回填
	newCfg := &ConnCfg{DbType: "mysql"}
	svc.fillSecretsFromStore(newCfg)
	if newCfg.Pwd != nil {
		t.Fatalf("新建连接不应回填口令，实际 %v", *newCfg.Pwd)
	}
}
