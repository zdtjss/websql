package permission

import (
	"testing"
	"websql/internal/pkg/dbaccess"

	"websql/internal/app/admin"
	"websql/internal/app/conn"
	"websql/internal/config"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

// setupTreeDB 构造连接/目录测试库。
func setupTreeDB(t *testing.T) *sqlx.DB {
	t.Helper()
	db, err := sqlx.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	t.Cleanup(func() {
		dbaccess.Init(nil)
		_ = db.Close()
	})
	stmts := []string{
		`create table t_tree (id text primary key, label text, parent text, sort_no integer not null default 0)`,
		`create table t_conn (id text primary key, name text, db_type text, parent_id text, sort_no integer not null default 0)`,
		`insert into t_tree (id, label, parent) values ('d1', '目录一', '')`,
		// 一级连接
		`insert into t_conn (id, name, db_type, parent_id) values ('c-root', '一级连接', 'mysql', '')`,
		// 正常挂在已落库目录下的连接
		`insert into t_conn (id, name, db_type, parent_id) values ('c-dir', '目录连接', 'mysql', 'd1')`,
		// 父目录未落库（前端 temp_node_*）或已被删除的连接：属于“未指定”分组
		`insert into t_conn (id, name, db_type, parent_id) values ('c-orphan', '悬空连接', 'mariadb', 'temp_node_1797312551594_0')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("初始化测试库失败：%v", err)
		}
	}
	dbaccess.Init(db)
	return db
}

func treeIDs(list []*conn.Tree) map[string]bool {
	ids := make(map[string]bool, len(list))
	for _, node := range list {
		ids[node.Id] = true
	}
	return ids
}

// TestFilterConnsWithPermission_OrphanParentVisible 冻结「父目录缺失的连接不能从经典视图消失」：
// 连接的 parent_id 指向未落库/已删除的目录时，一级节点必须按「未指定」返回；
// 否则 showTree 一级结果为空，表现为经典模式看不到任何连接。
func TestFilterConnsWithPermission_OrphanParentVisible(t *testing.T) {
	setupTreeDB(t)

	original := config.Get()
	t.Cleanup(func() { config.SetActive(original) })

	power := &admin.UserPower{UserId: "u1", Power: []string{"c-root", "c-dir", "c-orphan"}}

	t.Run("远程模式（带权限过滤）", func(t *testing.T) {
		config.SetActive(&config.Config{IsRemote: true})
		ids := treeIDs(FilterConnsWithPermission("noneParent", power))
		if !ids["c-root"] {
			t.Fatal("一级连接应出现在一级节点中")
		}
		if !ids["c-orphan"] {
			t.Fatal("父目录缺失的连接应按「未指定」出现在一级节点中")
		}
		if ids["c-dir"] {
			t.Fatal("挂在有效目录下的连接不应出现在一级节点中")
		}
	})

	t.Run("本地模式（跳过权限过滤）", func(t *testing.T) {
		config.SetActive(&config.Config{IsRemote: false})
		ids := treeIDs(FilterConnsWithPermission("noneParent", power))
		if !ids["c-orphan"] || !ids["c-root"] {
			t.Fatalf("本地模式同样应按「未指定」返回父目录缺失的连接，实际=%v", ids)
		}
		if ids["c-dir"] {
			t.Fatal("挂在有效目录下的连接不应出现在一级节点中")
		}
	})
}

// TestFilterTablesWithPermission_UnavailableConn 冻结「连接不可用时表列举不得 panic」：
// conn.GetConn 在连接无权限、配置缺失或库不可达时返回 nil，直接解引用会被恢复中间件
// 转成 500（showTree 返回 runtime error: invalid memory address or nil pointer dereference）。
func TestFilterTablesWithPermission_UnavailableConn(t *testing.T) {
	db := setupTreeDB(t)
	dbaccess.Init(db)
	t.Cleanup(func() { dbaccess.Init(nil) })

	original := config.Get()
	t.Cleanup(func() { config.SetActive(original) })
	config.SetActive(&config.Config{IsRemote: false})

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("连接不可用时不应 panic：%v", r)
		}
	}()

	got := FilterTablesWithPermission("not-exists", "websql", "token")
	if len(got) != 0 {
		t.Fatalf("连接不可用应返回空列表，实际=%d 条", len(got))
	}
}
