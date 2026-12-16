package permission

import (
	"testing"
	"websql/internal/pkg/dbaccess"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

// setupMoveConnDB 构造「连接归属调整」测试库。
func setupMoveConnDB(t *testing.T) *sqlx.DB {
	t.Helper()
	db, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() {
		dbaccess.Init(nil)
		_ = db.Close()
	})
	stmts := []string{
		`create table t_tree (id text primary key, label text, parent text)`,
		`create table t_conn (id text primary key, name text, db_type text, parent_id text, sort_no integer not null default 0)`,
		`insert into t_tree (id, label, parent) values ('d1', '目录一', '')`,
		`insert into t_conn (id, name, db_type, parent_id) values ('c1', '连接一', 'mysql', '')`,
		`insert into t_conn (id, name, db_type, parent_id) values ('c2', '重名连接', 'mysql', 'd1')`,
		`insert into t_conn (id, name, db_type, parent_id) values ('c3', '重名连接', 'mysql', '')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("初始化测试库失败：%v", err)
		}
	}
	dbaccess.Init(db)
	return db
}

func connParentOf(t *testing.T, db *sqlx.DB, id string) string {
	t.Helper()
	parent := ""
	if err := db.Get(&parent, "select coalesce(parent_id, '') from t_conn where id = ?", id); err != nil {
		t.Fatalf("查询连接 %s 的 parent_id 失败：%v", id, err)
	}
	return parent
}

func connSortOf(t *testing.T, db *sqlx.DB, id string) int {
	t.Helper()
	sortNo := 0
	if err := db.Get(&sortNo, "select sort_no from t_conn where id = ?", id); err != nil {
		t.Fatalf("查询连接 %s 的 sort_no 失败：%v", id, err)
	}
	return sortNo
}

// TestMoveConnParent 冻结拖动连接改变所属目录的落库规则：
// 目录必须已落库（否则 parent_id 悬空，经典视图看不到该连接），同目录不允许重名。
func TestMoveConnParent(t *testing.T) {
	db := setupMoveConnDB(t)

	if err := moveConnParent([]*connParentItem{{Id: "c1", ParentId: "d1"}}); err != nil {
		t.Fatalf("调整所属目录失败：%v", err)
	}
	if got := connParentOf(t, db, "c1"); got != "d1" {
		t.Fatalf("父目录应更新为 d1，实际 %q", got)
	}

	// 拖到「未指定」等于移出目录
	if err := moveConnParent([]*connParentItem{{Id: "c1", ParentId: ""}}); err != nil {
		t.Fatalf("移出目录失败：%v", err)
	}
	if got := connParentOf(t, db, "c1"); got != "" {
		t.Fatalf("父目录应清空，实际 %q", got)
	}

	// 目标目录未落库（如前端新建未保存）：拒绝，避免 parent_id 悬空
	if err := moveConnParent([]*connParentItem{{Id: "c1", ParentId: "d-not-exist"}}); err == nil {
		t.Fatal("目标目录不存在时应返回错误")
	}
	if got := connParentOf(t, db, "c1"); got != "" {
		t.Fatalf("校验失败不应改动父目录，实际 %q", got)
	}

	// 同目录同名连接无法区分，与 SaveConn 的约束保持一致
	if err := moveConnParent([]*connParentItem{{Id: "c3", ParentId: "d1"}}); err == nil {
		t.Fatal("目标目录已存在同名连接时应返回错误")
	}

	// 连接已被删除：跳过，不让整批调整失败
	if err := moveConnParent([]*connParentItem{{Id: "c-missing", ParentId: "d1"}}); err != nil {
		t.Fatalf("连接不存在时应跳过而不是报错：%v", err)
	}

	// 同目录排序：带 sortNo 时落库，不带时保留原顺序
	sortNo := 2
	if err := moveConnParent([]*connParentItem{{Id: "c1", ParentId: "d1", SortNo: &sortNo}}); err != nil {
		t.Fatalf("调整顺序失败：%v", err)
	}
	if got := connSortOf(t, db, "c1"); got != 2 {
		t.Fatalf("sort_no 应为 2，实际 %d", got)
	}
	if err := moveConnParent([]*connParentItem{{Id: "c1", ParentId: "d1"}}); err != nil {
		t.Fatalf("只改归属失败：%v", err)
	}
	if got := connSortOf(t, db, "c1"); got != 2 {
		t.Fatalf("未传 sortNo 时应保留原顺序，实际 %d", got)
	}
}
