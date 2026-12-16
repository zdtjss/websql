package permission

import (
	"testing"
	"websql/internal/pkg/dbaccess"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

// setupDirSortDB 构造「目录拖动排序」测试库。
func setupDirSortDB(t *testing.T) *sqlx.DB {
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
	if _, err := db.Exec(`create table t_tree (id text primary key, label text, parent text, sort_no integer not null default 0)`); err != nil {
		t.Fatalf("初始化测试库失败：%v", err)
	}
	dbaccess.Init(db)
	return db
}

// TestDoTreeInsertSortNo 冻结目录拖动排序的落库规则：
// 保存目录结构时按提交数组的先后写入同级 sort_no，读取顺序与拖拽后的界面一致。
func TestDoTreeInsertSortNo(t *testing.T) {
	db := setupDirSortDB(t)

	// 界面顺序：B（下含 B2、B1）、A —— 拖动后数组顺序即保存后的显示顺序
	if err := doTreeInsert([]*DirTree{
		{Id: "d-b", Label: "B", Children: []*DirTree{
			{Id: "d-b2", Label: "B2"},
			{Id: "d-b1", Label: "B1"},
		}},
		{Id: "d-a", Label: "A"},
	}); err != nil {
		t.Fatalf("保存目录树失败：%v", err)
	}

	type row struct {
		Id     string `db:"id"`
		Parent string `db:"parent"`
		SortNo int    `db:"sort_no"`
	}
	rows := []row{}
	if err := db.Select(&rows, "select id, coalesce(parent, '') as parent, sort_no from t_tree order by parent, sort_no"); err != nil {
		t.Fatalf("查询目录失败：%v", err)
	}
	want := []row{
		{Id: "d-b", Parent: "", SortNo: 0},
		{Id: "d-a", Parent: "", SortNo: 1},
		{Id: "d-b2", Parent: "d-b", SortNo: 0},
		{Id: "d-b1", Parent: "d-b", SortNo: 1},
	}
	if len(rows) != len(want) {
		t.Fatalf("目录条数应为 %d，实际 %d：%+v", len(want), len(rows), rows)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Fatalf("第 %d 条应为 %+v，实际 %+v", i+1, want[i], rows[i])
		}
	}

	// 读取侧按 sort_no 还原顺序
	got := findByParent("", nil)
	if len(got) != 2 || got[0].Id != "d-b" || got[1].Id != "d-a" {
		t.Fatalf("一级目录顺序应为 [d-b d-a]，实际 %+v", got)
	}
}
