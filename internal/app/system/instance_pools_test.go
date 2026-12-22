package system

import (
	"testing"
	"time"

	"websql/internal/database"
)

// TestBuildPoolSnapshot_DeltaAndAll 校验单池等待增量、按使用率排序、全量保留与基线清理。
func TestBuildPoolSnapshot_DeltaAndAll(t *testing.T) {
	prevWait := map[string]int64{}
	prevDur := map[string]time.Duration{}

	raw := []database.PoolStat{
		{ID: "c1", Name: "生产库", DbType: "mariadb", DbVersion: "10.11.6", DirName: "生产目录", MaxOpen: 50, Open: 10, InUse: 10, WaitCount: 3, WaitDuration: 1500 * time.Millisecond},
		{ID: "c2", Name: "报表库", DbType: "mysql", MaxOpen: 50, Open: 2, InUse: 2},
		{ID: "c3", Name: "归档库", DbType: "oracle", MaxOpen: 50, Open: 45, InUse: 45},
		{ID: "c4", Name: "日志库", DbType: "mysql", MaxOpen: 50, Open: 1, InUse: 1},
		{ID: "c5", Name: "分析库", DbType: "mysql", MaxOpen: 50, Open: 30, InUse: 30},
		{ID: "mgmt", Name: "管理库", DbType: "sqlite", MaxOpen: 10, Open: 2, InUse: 1, Idle: 1},
	}
	snap := buildPoolSnapshot(raw, prevWait, prevDur)
	if snap.PoolCount != 6 {
		t.Fatalf("连接池数量错误：%+v", snap)
	}
	if len(snap.Top) != len(raw) {
		t.Fatalf("快照应保留全部 %d 个连接池，实际 %d", len(raw), len(snap.Top))
	}
	// 按使用率排序：c3（90%）> c5（60%）> c1（20%）> 管理库（10%）> c2（4%）> c4（2%）
	if snap.Top[0].ID != "c3" || snap.Top[1].ID != "c5" || snap.Top[2].ID != "c1" {
		t.Fatalf("Top 排序错误：%+v", snap.Top)
	}
	c1 := findTopPool(snap, "c1")
	if c1 == nil {
		t.Fatalf("Top 列表应包含 c1：%+v", snap.Top)
	}
	if c1.WaitCount != 3 || c1.WaitDurationMs != 1500 {
		t.Fatalf("等待增量错误：%+v", c1)
	}
	if c1.DbType != "mariadb" || c1.DbVersion != "10.11.6" || c1.DirName != "生产目录" {
		t.Fatalf("连接池应携带数据库官方类型版本与所属目录：%+v", c1)
	}

	// 第二次采样累计计数未变 → 增量为 0
	snap2 := buildPoolSnapshot(raw, prevWait, prevDur)
	c1 = findTopPool(snap2, "c1")
	if c1 == nil || c1.WaitCount != 0 || c1.WaitDurationMs != 0 {
		t.Fatalf("累计计数未变时增量应为 0：%+v", c1)
	}

	// 计数器回落（池重建）按 0 处理并重设基线，同时清理已下线连接池的基线
	rebuilt := []database.PoolStat{{ID: "c1", Name: "生产库", MaxOpen: 50, WaitCount: 1}}
	snap3 := buildPoolSnapshot(rebuilt, prevWait, prevDur)
	if snap3.PoolCount != 1 || len(snap3.Top) != 1 || snap3.Top[0].WaitCount != 0 {
		t.Fatalf("计数回落时增量应按 0 处理：%+v", snap3)
	}
	if prevWait["c1"] != 1 {
		t.Fatalf("基线应重设为回落后的累计值，实际 %d", prevWait["c1"])
	}
	if _, ok := prevWait["c2"]; ok {
		t.Fatalf("下线连接池的等待基线应被清理")
	}
	if _, ok := prevDur["c2"]; ok {
		t.Fatalf("下线连接池的等待耗时基线应被清理")
	}
}

func findTopPool(snap *PoolSnapshot, id string) *PoolStat {
	for i := range snap.Top {
		if snap.Top[i].ID == id {
			return &snap.Top[i]
		}
	}
	return nil
}
