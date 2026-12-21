package system

import (
	"testing"
	"time"

	"websql/internal/database"
)

// TestBuildPoolSnapshot_DeltaAndTop 校验连接池聚合、等待增量、Top 截断排序与基线清理。
func TestBuildPoolSnapshot_DeltaAndTop(t *testing.T) {
	prevWait := map[string]int64{}
	prevDur := map[string]time.Duration{}

	raw := []database.PoolStat{
		{ID: "c1", Name: "生产库", DbType: "mariadb", DbVersion: "10.11.6", DirName: "生产目录", MaxOpen: 50, Open: 10, InUse: 10, WaitCount: 3, WaitDuration: 1500 * time.Millisecond},
		{ID: "c2", Name: "报表库", DbType: "mysql", MaxOpen: 50, Open: 2, InUse: 2},
		{ID: "c3", Name: "归档库", DbType: "oracle", MaxOpen: 50, Open: 45, InUse: 45},
		{ID: "c4", Name: "日志库", DbType: "mysql", MaxOpen: 50, Open: 1, InUse: 1},
		{ID: "mgmt", Name: "管理库", DbType: "sqlite", MaxOpen: 10, Open: 2, InUse: 1, Idle: 1},
	}
	snap := buildPoolSnapshot(raw, prevWait, prevDur)
	if snap.PoolCount != 5 || snap.MaxOpen != 210 || snap.Open != 60 || snap.InUse != 59 || snap.Idle != 1 {
		t.Fatalf("聚合值错误：%+v", snap)
	}
	if snap.WaitCount != 3 || snap.WaitDurationMs != 1500 {
		t.Fatalf("等待增量错误：%+v", snap)
	}
	if len(snap.Top) != poolTopLimit {
		t.Fatalf("Top 应截断为 %d 个，实际 %d", poolTopLimit, len(snap.Top))
	}
	// 本周期有等待的 c1 排第一；其余按使用率：c3（90%）高于管理库（10%）与 c2（4%）
	if snap.Top[0].ID != "c1" || snap.Top[1].ID != "c3" {
		t.Fatalf("Top 排序错误：%+v", snap.Top)
	}
	if snap.Top[0].DbType != "mariadb" || snap.Top[0].DbVersion != "10.11.6" || snap.Top[0].DirName != "生产目录" {
		t.Fatalf("连接池应携带数据库官方类型版本与所属目录：%+v", snap.Top[0])
	}

	// 第二次采样累计计数未变 → 增量为 0
	snap2 := buildPoolSnapshot(raw, prevWait, prevDur)
	if snap2.WaitCount != 0 || snap2.WaitDurationMs != 0 {
		t.Fatalf("累计计数未变时增量应为 0：%+v", snap2)
	}

	// 计数器回落（池重建）按 0 处理并重设基线，同时清理已下线连接池的基线
	rebuilt := []database.PoolStat{{ID: "c1", Name: "生产库", MaxOpen: 50, WaitCount: 1}}
	snap3 := buildPoolSnapshot(rebuilt, prevWait, prevDur)
	if snap3.PoolCount != 1 || snap3.WaitCount != 0 {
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
