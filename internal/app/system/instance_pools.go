package system

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"websql/internal/database"
	"websql/internal/pkg/dbaccess"
)

// 本文件提供实例级用户连接池与管理库连接池的监控快照：
// 心跳循环每个周期采样一次（refreshPoolSnapshot），概览接口读取最近快照缓存；
// 实例快照只汇总用户连接池；管理库为多实例共用，不混入实例连接池聚合，
// 单独采样（refreshManagementPoolSnapshot）由概览接口作为共享资源返回。
// WaitCount / WaitDuration 为累计计数器，这里按相邻两次采样差值（约一个心跳周期）输出，
// 累计值随池存活时间单调增长，没有趋势判断意义。

// poolTopLimit Top 列表最多保留的连接池数量：连接很多时只上报最值得关注的少量池，
// 避免心跳 JSON 与前端展示随连接数线性膨胀。
const poolTopLimit = 5

// PoolStat 单个连接池的运行状态快照（等待次数/耗时为最近一个采样周期的增量）。
// DbType / DbVersion 为数据库官方类型与版本（如 mariadb / 10.11.6），DirName 为连接所属目录。
type PoolStat struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	DbType         string `json:"dbType"`
	DbVersion      string `json:"dbVersion,omitempty"`
	DirName        string `json:"dirName,omitempty"`
	MaxOpen        int    `json:"maxOpen"`
	Open           int    `json:"open"`
	InUse          int    `json:"inUse"`
	Idle           int    `json:"idle"`
	WaitCount      int64  `json:"waitCount"`
	WaitDurationMs int64  `json:"waitDurationMs"`
}

// PoolSnapshot 本实例数据库连接池聚合指标：汇总全部连接池，Top 仅保留最值得关注的少量池。
type PoolSnapshot struct {
	PoolCount      int        `json:"poolCount"`
	MaxOpen        int        `json:"maxOpen"`
	Open           int        `json:"open"`
	InUse          int        `json:"inUse"`
	Idle           int        `json:"idle"`
	WaitCount      int64      `json:"waitCount"`
	WaitDurationMs int64      `json:"waitDurationMs"`
	Top            []PoolStat `json:"top"`
}

var (
	poolSampleMu        sync.Mutex
	poolPrevWait        = make(map[string]int64)
	poolPrevWaitDur     = make(map[string]time.Duration)
	poolSnapshotCache   atomic.Pointer[PoolSnapshot]
	mgmtPoolSampleMu    sync.Mutex
	mgmtPoolPrevWait    = make(map[string]int64)
	mgmtPoolPrevWaitDur = make(map[string]time.Duration)
	mgmtPoolCache       atomic.Pointer[PoolSnapshot]
)

// refreshPoolSnapshot 采样本实例用户连接池状态并刷新缓存；等待计数按相邻采样求增量。
// 串行调用（心跳循环）时增量对应一个心跳周期；概览接口只读缓存，避免并发请求互相消费增量。
// 连接展示元数据（类型/版本/所属目录）在连接池创建时写入 poolMeta，采样不再重复查库。
func refreshPoolSnapshot() *PoolSnapshot {
	raw := database.PoolStats()

	poolSampleMu.Lock()
	snap := buildPoolSnapshot(raw, poolPrevWait, poolPrevWaitDur)
	poolSampleMu.Unlock()

	poolSnapshotCache.Store(snap)
	return snap
}

// currentPoolSnapshot 返回最近一次连接池快照；尚未采样时立即采样一次。
func currentPoolSnapshot() *PoolSnapshot {
	if snap := poolSnapshotCache.Load(); snap != nil {
		return snap
	}
	return refreshPoolSnapshot()
}

// refreshManagementPoolSnapshot 单独采样管理库连接池状态，不混入实例连接池聚合。
func refreshManagementPoolSnapshot() *PoolSnapshot {
	var raw []database.PoolStat
	if mgmt := managementPoolStat(); mgmt != nil {
		raw = append(raw, *mgmt)
	}

	mgmtPoolSampleMu.Lock()
	snap := buildPoolSnapshot(raw, mgmtPoolPrevWait, mgmtPoolPrevWaitDur)
	mgmtPoolSampleMu.Unlock()

	mgmtPoolCache.Store(snap)
	return snap
}

// currentManagementPoolStat 返回最近一次管理库连接池快照；尚未采样时立即采样一次。
func currentManagementPoolStat() *PoolStat {
	snap := mgmtPoolCache.Load()
	if snap == nil {
		snap = refreshManagementPoolSnapshot()
	}
	if len(snap.Top) == 0 {
		return nil
	}
	stat := snap.Top[0]
	return &stat
}

// managementPoolStat 管理库连接池状态：管理库不在用户连接池表中，单独以「管理库」展示。
func managementPoolStat() *database.PoolStat {
	db := dbaccess.GetOrNil()
	if db == nil {
		return nil
	}
	s := db.Stats()
	return &database.PoolStat{
		ID:           "mgmt",
		Name:         "管理库",
		DbType:       db.DriverName(),
		MaxOpen:      s.MaxOpenConnections,
		Open:         s.OpenConnections,
		InUse:        s.InUse,
		Idle:         s.Idle,
		WaitCount:    s.WaitCount,
		WaitDuration: s.WaitDuration,
	}
}

// buildPoolSnapshot 将原始累计计数转换为聚合快照，并更新传入的基线映射（调用方持锁）。
// 连接池被重建（或序号复用）时累计计数可能回落，按 0 增量处理并重设基线。
func buildPoolSnapshot(raw []database.PoolStat, prevWait map[string]int64, prevWaitDur map[string]time.Duration) *PoolSnapshot {
	snap := &PoolSnapshot{Top: []PoolStat{}}
	stats := make([]PoolStat, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))

	for _, r := range raw {
		seen[r.ID] = struct{}{}

		waitDelta := r.WaitCount - prevWait[r.ID]
		if waitDelta < 0 {
			waitDelta = 0
		}
		durDelta := r.WaitDuration - prevWaitDur[r.ID]
		if durDelta < 0 {
			durDelta = 0
		}
		prevWait[r.ID] = r.WaitCount
		prevWaitDur[r.ID] = r.WaitDuration

		stat := PoolStat{
			ID:             r.ID,
			Name:           r.Name,
			DbType:         r.DbType,
			DbVersion:      r.DbVersion,
			DirName:        r.DirName,
			MaxOpen:        r.MaxOpen,
			Open:           r.Open,
			InUse:          r.InUse,
			Idle:           r.Idle,
			WaitCount:      waitDelta,
			WaitDurationMs: durDelta.Milliseconds(),
		}
		stats = append(stats, stat)
		snap.PoolCount++
		snap.MaxOpen += stat.MaxOpen
		snap.Open += stat.Open
		snap.InUse += stat.InUse
		snap.Idle += stat.Idle
		snap.WaitCount += stat.WaitCount
		snap.WaitDurationMs += stat.WaitDurationMs
	}

	// 清理已下线连接池的基线，避免映射随连接增删无限增长
	for id := range prevWait {
		if _, ok := seen[id]; !ok {
			delete(prevWait, id)
			delete(prevWaitDur, id)
		}
	}

	// 排序优先级：本周期出现等待 → 使用率更高 → 使用中连接更多 → 打开更多 → 名称稳定排序
	sort.Slice(stats, func(i, j int) bool {
		a, b := stats[i], stats[j]
		if a.WaitCount != b.WaitCount {
			return a.WaitCount > b.WaitCount
		}
		ra, rb := poolUsagePercent(a.InUse, a.MaxOpen), poolUsagePercent(b.InUse, b.MaxOpen)
		if ra != rb {
			return ra > rb
		}
		if a.InUse != b.InUse {
			return a.InUse > b.InUse
		}
		if a.Open != b.Open {
			return a.Open > b.Open
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	if len(stats) > poolTopLimit {
		stats = stats[:poolTopLimit]
	}
	snap.Top = append(snap.Top, stats...)
	return snap
}

// poolUsagePercent 计算连接池使用率（使用中连接 / 上限），上限未知时返回 0。
func poolUsagePercent(inUse, maxOpen int) int {
	if maxOpen <= 0 || inUse <= 0 {
		return 0
	}
	pct := inUse * 100 / maxOpen
	if pct > 100 {
		pct = 100
	}
	return pct
}
