package system

import (
	"context"
	cryptorand "crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/dberr"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/response"
	"websql/internal/sysmetrics"

	"github.com/jmoiron/sqlx"
)

// 管理驾驶舱运行指标历史：心跳循环每 30 秒采样一次写入管理库，供运行状态与连接池趋势图展示。
// 采样数据最多保留 7 天（可通过 system.metricRetentionDays 在 1-7 天内配置），
// 启动时与之后每小时清理过期数据；管理库不可用或历史表缺失时静默跳过，不影响心跳与业务。
const (
	metricHistoryTable          = "t_instance_metric_history"
	poolHistoryTable            = "t_instance_pool_history"
	metricRetentionConfigKey    = "system.metricRetentionDays"
	defaultMetricRetentionDays  = 7
	minMetricRetentionDays      = 1
	maxMetricRetentionDays      = 7
	defaultMetricHistoryRange   = "1h"
	metricHistorySampleInterval = 30 * time.Second
)

type metricHistoryRangeSpec struct {
	Duration time.Duration
	Bucket   time.Duration
}

// metricHistoryRangeSpecs 支持的趋势时间范围与对应聚合桶大小（每个范围约 120-360 个点）。
var metricHistoryRangeSpecs = map[string]metricHistoryRangeSpec{
	"1h":  {Duration: time.Hour, Bucket: 30 * time.Second},
	"6h":  {Duration: 6 * time.Hour, Bucket: 2 * time.Minute},
	"24h": {Duration: 24 * time.Hour, Bucket: 5 * time.Minute},
	"7d":  {Duration: 7 * 24 * time.Hour, Bucket: 30 * time.Minute},
}

type overviewHistoryMetricsPoint struct {
	T                   int64    `json:"t"`
	CPUPercent          float64  `json:"cpuPercent"`
	SystemCPUPercent    float64  `json:"systemCpuPercent"`
	Load1               *float64 `json:"load1"`
	Load5               *float64 `json:"load5"`
	Load15              *float64 `json:"load15"`
	MemAllocBytes       float64  `json:"memAllocBytes"`
	MemSysBytes         float64  `json:"memSysBytes"`
	SystemMemUsedBytes  *float64 `json:"systemMemUsedBytes"`
	SystemMemTotalBytes *float64 `json:"systemMemTotalBytes"`
	Goroutines          float64  `json:"goroutines"`
	IOReadBps           *float64 `json:"ioReadBps"`
	IOWriteBps          *float64 `json:"ioWriteBps"`
	NetRxUtilPercent    *float64 `json:"netRxUtilPercent"`
	NetTxUtilPercent    *float64 `json:"netTxUtilPercent"`
	// CPULimitCores 容器有效 CPU 上限核数（旧版本采样缺失为 null）。
	CPULimitCores *float64 `json:"cpuLimitCores"`
	// CPUThrottledCount/CPUThrottledMs 时间桶内被限流次数与时长合计（毫秒）。
	CPUThrottledCount float64 `json:"cpuThrottledCount"`
	CPUThrottledMs    float64 `json:"cpuThrottledMs"`
	// NetRxBps/NetTxBps 网络收发字节速率均值（字节/秒）。
	NetRxBps *float64 `json:"netRxBps"`
	NetTxBps *float64 `json:"netTxBps"`
}

type overviewHistoryPoolPoint struct {
	T              int64   `json:"t"`
	InUse          float64 `json:"inUse"`
	Idle           float64 `json:"idle"`
	Open           float64 `json:"open"`
	MaxOpen        float64 `json:"maxOpen"`
	WaitCount      float64 `json:"waitCount"`
	WaitDurationMs float64 `json:"waitDurationMs"`
}

type overviewHistoryPoolSeries struct {
	ID        string                     `json:"id"`
	Name      string                     `json:"name"`
	DbType    string                     `json:"dbType"`
	DbVersion string                     `json:"dbVersion,omitempty"`
	DirName   string                     `json:"dirName,omitempty"`
	Points    []overviewHistoryPoolPoint `json:"points"`
}

type overviewHistoryResponse struct {
	InstanceID     string                        `json:"instanceId"`
	Range          string                        `json:"range"`
	From           int64                         `json:"from"`
	To             int64                         `json:"to"`
	BucketMs       int64                         `json:"bucketMs"`
	Metrics        []overviewHistoryMetricsPoint `json:"metrics"`
	PoolSeries     []overviewHistoryPoolSeries   `json:"poolSeries"`
	ManagementPool []overviewHistoryPoolPoint    `json:"managementPool"`
}

// GetAdminOverviewHistoryHandler 管理驾驶舱运行趋势历史接口（注册在 requireAdmin 路由组内）。
func GetAdminOverviewHistoryHandler(w http.ResponseWriter, r *http.Request) {
	instanceID := strings.TrimSpace(httpx.Query(r, "instanceId"))
	if len(instanceID) > 128 {
		response.WriteErr(w, http.StatusOK, 400, "实例 ID 过长")
		return
	}
	if instanceID == "" {
		instanceID = InstanceID()
	}
	rangeKey := strings.TrimSpace(httpx.Query(r, "range"))
	if rangeKey == "" {
		rangeKey = defaultMetricHistoryRange
	}
	if _, ok := metricHistoryRangeSpecs[rangeKey]; !ok {
		response.WriteErr(w, http.StatusOK, 400, "不支持的时间范围")
		return
	}
	response.WriteOK(w, buildAdminOverviewHistory(instanceID, rangeKey, time.Now()))
}

func buildAdminOverviewHistory(instanceID, rangeKey string, now time.Time) overviewHistoryResponse {
	spec, ok := metricHistoryRangeSpecs[rangeKey]
	if !ok {
		rangeKey = defaultMetricHistoryRange
		spec = metricHistoryRangeSpecs[rangeKey]
	}
	bucketMs := spec.Bucket.Milliseconds()
	if bucketMs <= 0 {
		bucketMs = (30 * time.Second).Milliseconds()
	}
	to := now.UnixMilli()
	from := now.Add(-spec.Duration).UnixMilli()
	resp := overviewHistoryResponse{
		InstanceID:     instanceID,
		Range:          rangeKey,
		From:           from,
		To:             to,
		BucketMs:       bucketMs,
		Metrics:        []overviewHistoryMetricsPoint{},
		PoolSeries:     []overviewHistoryPoolSeries{},
		ManagementPool: []overviewHistoryPoolPoint{},
	}
	db := dbaccess.GetOrNil()
	if db == nil || instanceID == "" {
		return resp
	}

	rows := loadMetricHistoryRows(db, instanceID, from, to)
	if len(rows) > 0 {
		resp.Metrics, resp.ManagementPool = aggregateMetricHistoryRows(rows, bucketMs)
	}
	poolRows := loadPoolHistoryRows(db, instanceID, from, to)
	if len(poolRows) > 0 {
		resp.PoolSeries = aggregatePoolHistoryRows(poolRows, bucketMs)
	}

	// 管理库连接池为共享资源，趋势固定取当前响应实例视角，与概览 runtime.dbPool 保持一致
	currentID := InstanceID()
	if currentID != instanceID {
		mgmtRows := loadMetricHistoryRows(db, currentID, from, to)
		if len(mgmtRows) > 0 {
			_, resp.ManagementPool = aggregateMetricHistoryRows(mgmtRows, bucketMs)
		}
	}
	return resp
}

type metricHistoryRow struct {
	SampledAt              int64           `db:"sampled_at"`
	CPUPercent             sql.NullFloat64 `db:"cpu_percent"`
	SystemCPUPercent       sql.NullFloat64 `db:"system_cpu_percent"`
	Load1                  sql.NullFloat64 `db:"load1"`
	Load5                  sql.NullFloat64 `db:"load5"`
	Load15                 sql.NullFloat64 `db:"load15"`
	MemAllocBytes          sql.NullInt64   `db:"mem_alloc_bytes"`
	MemSysBytes            sql.NullInt64   `db:"mem_sys_bytes"`
	SystemMemUsedBytes     sql.NullInt64   `db:"system_mem_used_bytes"`
	SystemMemTotalBytes    sql.NullInt64   `db:"system_mem_total_bytes"`
	Goroutines             sql.NullInt64   `db:"goroutines"`
	IOReadBps              sql.NullFloat64 `db:"io_read_bps"`
	IOWriteBps             sql.NullFloat64 `db:"io_write_bps"`
	NetRxUtilPercent       sql.NullFloat64 `db:"net_rx_util_percent"`
	NetTxUtilPercent       sql.NullFloat64 `db:"net_tx_util_percent"`
	CPULimitCores          sql.NullFloat64 `db:"cpu_limit_cores"`
	CPUThrottledCount      sql.NullInt64   `db:"cpu_throttled_count"`
	CPUThrottledMs         sql.NullFloat64 `db:"cpu_throttled_ms"`
	NetRxBps               sql.NullFloat64 `db:"net_rx_bps"`
	NetTxBps               sql.NullFloat64 `db:"net_tx_bps"`
	MgmtPoolMaxOpen        sql.NullInt64   `db:"mgmt_pool_max_open"`
	MgmtPoolOpen           sql.NullInt64   `db:"mgmt_pool_open"`
	MgmtPoolInUse          sql.NullInt64   `db:"mgmt_pool_in_use"`
	MgmtPoolIdle           sql.NullInt64   `db:"mgmt_pool_idle"`
	MgmtPoolWaitCount      sql.NullInt64   `db:"mgmt_pool_wait_count"`
	MgmtPoolWaitDurationMs sql.NullInt64   `db:"mgmt_pool_wait_duration_ms"`
}

func loadMetricHistoryRows(db *sqlx.DB, instanceID string, from, to int64) []metricHistoryRow {
	if db == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	query := `SELECT sampled_at, cpu_percent, system_cpu_percent, load1, load5, load15,
		mem_alloc_bytes, mem_sys_bytes, system_mem_used_bytes, system_mem_total_bytes,
		goroutines, io_read_bps, io_write_bps,
		net_rx_util_percent, net_tx_util_percent,
		cpu_limit_cores, cpu_throttled_count, cpu_throttled_ms, net_rx_bps, net_tx_bps,
		mgmt_pool_max_open, mgmt_pool_open, mgmt_pool_in_use, mgmt_pool_idle,
		mgmt_pool_wait_count, mgmt_pool_wait_duration_ms
		FROM ` + metricHistoryTable + `
		WHERE instance_id = ? AND sampled_at >= ? AND sampled_at <= ?
		ORDER BY sampled_at ASC`
	var rows []metricHistoryRow
	if err := db.SelectContext(ctx, &rows, query, instanceID, from, to); err != nil {
		if !dberr.IsTableNotExist(err) {
			logMetricHistoryError("[OverviewHistory] 查询运行指标历史失败: %v", err)
		}
		return nil
	}
	return rows
}

type avgAcc struct {
	sum float64
	n   int
}

func (a *avgAcc) addFloat(v sql.NullFloat64) {
	if v.Valid {
		a.sum += v.Float64
		a.n++
	}
}

func (a *avgAcc) addInt(v sql.NullInt64) {
	if v.Valid {
		a.sum += float64(v.Int64)
		a.n++
	}
}

func (a *avgAcc) avg() (float64, bool) {
	if a.n == 0 {
		return 0, false
	}
	return a.sum / float64(a.n), true
}

func (a *avgAcc) total() float64 {
	return a.sum
}

func avgOrZero(a *avgAcc) float64 {
	v, _ := a.avg()
	return v
}

func avgPtr(a *avgAcc, digits int) *float64 {
	v, ok := a.avg()
	if !ok {
		return nil
	}
	rounded := roundTo(v, digits)
	return &rounded
}

// nullableUint64 将可空字节数转换为可写入 NULL 的参数。
func nullableUint64(v *uint64) any {
	if v == nil {
		return nil
	}
	return int64(*v)
}

func roundTo(v float64, digits int) float64 {
	if digits <= 0 {
		return math.Round(v)
	}
	p := math.Pow10(digits)
	return math.Round(v*p) / p
}

type metricBucketAcc struct {
	bucket int64

	cpu, sysCPU, load1, load5, load15          avgAcc
	memAlloc, memSys, goroutines               avgAcc
	sysMemUsed, sysMemTotal                    avgAcc
	ioRead, ioWrite, netRx, netTx              avgAcc
	cpuLimit, throttledMs                      avgAcc
	throttledCount                             avgAcc
	netRxBps, netTxBps                         avgAcc
	mgmtMaxOpen, mgmtOpen, mgmtInUse, mgmtIdle avgAcc
	mgmtWaitCount, mgmtWaitDuration            avgAcc
}

func (b *metricBucketAcc) add(r metricHistoryRow) {
	b.cpu.addFloat(r.CPUPercent)
	b.sysCPU.addFloat(r.SystemCPUPercent)
	b.load1.addFloat(r.Load1)
	b.load5.addFloat(r.Load5)
	b.load15.addFloat(r.Load15)
	b.memAlloc.addInt(r.MemAllocBytes)
	b.memSys.addInt(r.MemSysBytes)
	b.sysMemUsed.addInt(r.SystemMemUsedBytes)
	b.sysMemTotal.addInt(r.SystemMemTotalBytes)
	b.goroutines.addInt(r.Goroutines)
	b.ioRead.addFloat(r.IOReadBps)
	b.ioWrite.addFloat(r.IOWriteBps)
	b.netRx.addFloat(r.NetRxUtilPercent)
	b.netTx.addFloat(r.NetTxUtilPercent)
	b.cpuLimit.addFloat(r.CPULimitCores)
	b.throttledCount.addInt(r.CPUThrottledCount)
	b.throttledMs.addFloat(r.CPUThrottledMs)
	b.netRxBps.addFloat(r.NetRxBps)
	b.netTxBps.addFloat(r.NetTxBps)

	b.mgmtMaxOpen.addInt(r.MgmtPoolMaxOpen)
	b.mgmtOpen.addInt(r.MgmtPoolOpen)
	b.mgmtInUse.addInt(r.MgmtPoolInUse)
	b.mgmtIdle.addInt(r.MgmtPoolIdle)
	b.mgmtWaitCount.addInt(r.MgmtPoolWaitCount)
	b.mgmtWaitDuration.addInt(r.MgmtPoolWaitDurationMs)
}

func (b *metricBucketAcc) metricsPoint() overviewHistoryMetricsPoint {
	return overviewHistoryMetricsPoint{
		T:                   b.bucket,
		CPUPercent:          roundTo(avgOrZero(&b.cpu), 1),
		SystemCPUPercent:    roundTo(avgOrZero(&b.sysCPU), 1),
		Load1:               avgPtr(&b.load1, 2),
		Load5:               avgPtr(&b.load5, 2),
		Load15:              avgPtr(&b.load15, 2),
		MemAllocBytes:       roundTo(avgOrZero(&b.memAlloc), 0),
		MemSysBytes:         roundTo(avgOrZero(&b.memSys), 0),
		SystemMemUsedBytes:  avgPtr(&b.sysMemUsed, 0),
		SystemMemTotalBytes: avgPtr(&b.sysMemTotal, 0),
		Goroutines:          roundTo(avgOrZero(&b.goroutines), 1),
		IOReadBps:           avgPtr(&b.ioRead, 0),
		IOWriteBps:          avgPtr(&b.ioWrite, 0),
		NetRxUtilPercent:    avgPtr(&b.netRx, 1),
		NetTxUtilPercent:    avgPtr(&b.netTx, 1),
		CPULimitCores:       avgPtr(&b.cpuLimit, 4),
		CPUThrottledCount:   roundTo(b.throttledCount.total(), 0),
		CPUThrottledMs:      roundTo(b.throttledMs.total(), 1),
		NetRxBps:            avgPtr(&b.netRxBps, 0),
		NetTxBps:            avgPtr(&b.netTxBps, 0),
	}
}

func (b *metricBucketAcc) mgmtPoolPoint() overviewHistoryPoolPoint {
	return overviewHistoryPoolPoint{
		T:              b.bucket,
		InUse:          roundTo(avgOrZero(&b.mgmtInUse), 1),
		Idle:           roundTo(avgOrZero(&b.mgmtIdle), 1),
		Open:           roundTo(avgOrZero(&b.mgmtOpen), 1),
		MaxOpen:        roundTo(avgOrZero(&b.mgmtMaxOpen), 1),
		WaitCount:      roundTo(b.mgmtWaitCount.total(), 0),
		WaitDurationMs: roundTo(b.mgmtWaitDuration.total(), 0),
	}
}

func aggregateMetricHistoryRows(rows []metricHistoryRow, bucketMs int64) (
	[]overviewHistoryMetricsPoint,
	[]overviewHistoryPoolPoint,
) {
	metrics := []overviewHistoryMetricsPoint{}
	mgmtPools := []overviewHistoryPoolPoint{}
	if len(rows) == 0 || bucketMs <= 0 {
		return metrics, mgmtPools
	}

	var cur *metricBucketAcc
	flush := func() {
		if cur == nil {
			return
		}
		metrics = append(metrics, cur.metricsPoint())
		mgmtPools = append(mgmtPools, cur.mgmtPoolPoint())
	}
	for _, row := range rows {
		bucket := (row.SampledAt / bucketMs) * bucketMs
		if cur == nil || cur.bucket != bucket {
			flush()
			cur = &metricBucketAcc{bucket: bucket}
		}
		cur.add(row)
	}
	flush()
	return metrics, mgmtPools
}

type poolHistoryRow struct {
	SampledAt      int64         `db:"sampled_at"`
	PoolID         string        `db:"pool_id"`
	Name           string        `db:"name"`
	DbType         string        `db:"db_type"`
	DbVersion      string        `db:"db_version"`
	DirName        string        `db:"dir_name"`
	MaxOpen        sql.NullInt64 `db:"max_open"`
	Open           sql.NullInt64 `db:"open_count"`
	InUse          sql.NullInt64 `db:"in_use"`
	Idle           sql.NullInt64 `db:"idle"`
	WaitCount      sql.NullInt64 `db:"wait_count"`
	WaitDurationMs sql.NullInt64 `db:"wait_duration_ms"`
}

type poolHistoryConnMeta struct {
	Name      string
	DbType    string
	DbVersion string
	DirName   string
}

func loadPoolHistoryRows(db *sqlx.DB, instanceID string, from, to int64) []poolHistoryRow {
	if db == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// 名称/类型/版本/所属目录为连接固定信息，不随采样重复落库；
	// 连接关联放在 Go 侧完成，避免管理库不同表默认排序规则不一致时 JOIN 触发
	// Illegal mix of collations 导致整个连接池趋势查询失败。
	query := `SELECT sampled_at, pool_id, max_open, open_count, in_use, idle, wait_count, wait_duration_ms
		FROM ` + poolHistoryTable + `
		WHERE instance_id = ? AND sampled_at >= ? AND sampled_at <= ?
		ORDER BY sampled_at ASC`
	var rows []poolHistoryRow
	if err := db.SelectContext(ctx, &rows, query, instanceID, from, to); err != nil {
		if !dberr.IsTableNotExist(err) {
			logMetricHistoryError("[OverviewHistory] 查询连接池历史失败: %v", err)
		}
		return nil
	}
	if len(rows) == 0 {
		return rows
	}
	meta := loadPoolConnMeta(ctx, db)
	for i := range rows {
		m, ok := meta[rows[i].PoolID]
		if !ok {
			continue
		}
		rows[i].Name = m.Name
		rows[i].DbType = m.DbType
		rows[i].DbVersion = m.DbVersion
		rows[i].DirName = m.DirName
	}
	return rows
}

// loadPoolConnMeta 读取连接与目录展示信息并在内存中建立连接 ID → 元数据映射。
func loadPoolConnMeta(ctx context.Context, db *sqlx.DB) map[string]poolHistoryConnMeta {
	result := make(map[string]poolHistoryConnMeta)
	if db == nil {
		return result
	}
	var conns []struct {
		ID        string `db:"id"`
		Name      string `db:"name"`
		DbType    string `db:"db_type"`
		DbVersion string `db:"db_version"`
		ParentID  string `db:"parent_id"`
	}
	if err := db.SelectContext(ctx, &conns, `SELECT id, COALESCE(name, '') AS name, COALESCE(db_type, '') AS db_type,
		COALESCE(db_version, '') AS db_version, COALESCE(parent_id, '') AS parent_id
		FROM t_conn`); err != nil {
		if !dberr.IsTableNotExist(err) {
			logMetricHistoryError("[OverviewHistory] 查询连接信息失败: %v", err)
		}
		return result
	}
	dirs := make(map[string]string)
	var trees []struct {
		ID    string `db:"id"`
		Label string `db:"label"`
	}
	if err := db.SelectContext(ctx, &trees, `SELECT id, COALESCE(label, '') AS label FROM t_tree`); err != nil {
		if !dberr.IsTableNotExist(err) {
			logMetricHistoryError("[OverviewHistory] 查询目录信息失败: %v", err)
		}
	}
	for _, t := range trees {
		dirs[t.ID] = t.Label
	}
	for _, c := range conns {
		result[c.ID] = poolHistoryConnMeta{
			Name:      c.Name,
			DbType:    c.DbType,
			DbVersion: c.DbVersion,
			DirName:   dirs[c.ParentID],
		}
	}
	return result
}

type poolBucketAcc struct {
	bucket int64

	maxOpen, open, inUse, idle avgAcc
	waitCount, waitDuration    avgAcc
}

func (b *poolBucketAcc) add(r poolHistoryRow) {
	b.maxOpen.addInt(r.MaxOpen)
	b.open.addInt(r.Open)
	b.inUse.addInt(r.InUse)
	b.idle.addInt(r.Idle)
	b.waitCount.addInt(r.WaitCount)
	b.waitDuration.addInt(r.WaitDurationMs)
}

func (b *poolBucketAcc) point() overviewHistoryPoolPoint {
	return overviewHistoryPoolPoint{
		T:              b.bucket,
		InUse:          roundTo(avgOrZero(&b.inUse), 1),
		Idle:           roundTo(avgOrZero(&b.idle), 1),
		Open:           roundTo(avgOrZero(&b.open), 1),
		MaxOpen:        roundTo(avgOrZero(&b.maxOpen), 1),
		WaitCount:      roundTo(b.waitCount.total(), 0),
		WaitDurationMs: roundTo(b.waitDuration.total(), 0),
	}
}

// aggregatePoolHistoryRows 按连接池与时间桶聚合采样，返回全部连接池并按平均使用率降序排列。
func aggregatePoolHistoryRows(rows []poolHistoryRow, bucketMs int64) []overviewHistoryPoolSeries {
	result := []overviewHistoryPoolSeries{}
	if len(rows) == 0 || bucketMs <= 0 {
		return result
	}

	type seriesAcc struct {
		series overviewHistoryPoolSeries
		cur    *poolBucketAcc
	}
	byPool := make(map[string]*seriesAcc)
	order := make([]string, 0)
	for _, row := range rows {
		if row.PoolID == "" {
			continue
		}
		acc, ok := byPool[row.PoolID]
		if !ok {
			acc = &seriesAcc{series: overviewHistoryPoolSeries{
				ID:     row.PoolID,
				Points: []overviewHistoryPoolPoint{},
			}}
			byPool[row.PoolID] = acc
			order = append(order, row.PoolID)
		}
		if row.Name != "" {
			acc.series.Name = row.Name
		}
		if row.DbType != "" {
			acc.series.DbType = row.DbType
		}
		if row.DbVersion != "" {
			acc.series.DbVersion = row.DbVersion
		}
		if row.DirName != "" {
			acc.series.DirName = row.DirName
		}
		bucket := (row.SampledAt / bucketMs) * bucketMs
		if acc.cur == nil || acc.cur.bucket != bucket {
			if acc.cur != nil {
				acc.series.Points = append(acc.series.Points, acc.cur.point())
			}
			acc.cur = &poolBucketAcc{bucket: bucket}
		}
		acc.cur.add(row)
	}

	seriesList := make([]overviewHistoryPoolSeries, 0, len(order))
	for _, id := range order {
		acc := byPool[id]
		if acc.cur != nil {
			acc.series.Points = append(acc.series.Points, acc.cur.point())
		}
		seriesList = append(seriesList, acc.series)
	}

	// 高占比优先：平均使用率降序 → 平均使用中连接降序 → 累计等待降序 → 名称/ID 稳定排序
	sort.SliceStable(seriesList, func(i, j int) bool {
		ri, ii, wi := poolSeriesUsage(seriesList[i])
		rj, ij, wj := poolSeriesUsage(seriesList[j])
		if ri != rj {
			return ri > rj
		}
		if ii != ij {
			return ii > ij
		}
		if wi != wj {
			return wi > wj
		}
		if seriesList[i].Name != seriesList[j].Name {
			return seriesList[i].Name < seriesList[j].Name
		}
		return seriesList[i].ID < seriesList[j].ID
	})
	return seriesList
}

func poolSeriesUsage(s overviewHistoryPoolSeries) (usageRatio, avgInUse, waitTotal float64) {
	if len(s.Points) == 0 {
		return 0, 0, 0
	}
	ratioSum := 0.0
	ratioN := 0
	inUseSum := 0.0
	for _, p := range s.Points {
		inUseSum += p.InUse
		waitTotal += p.WaitCount
		if p.MaxOpen > 0 {
			r := p.InUse / p.MaxOpen
			if r > 1 {
				r = 1
			}
			ratioSum += r
			ratioN++
		}
	}
	if ratioN > 0 {
		usageRatio = ratioSum / float64(ratioN)
	}
	avgInUse = inUseSum / float64(len(s.Points))
	return usageRatio, avgInUse, waitTotal
}

var (
	metricHistoryIDSeq      atomic.Uint64
	metricHistoryLogAt      atomic.Int64
	metricHistoryLastSample atomic.Int64
)

// shouldSampleMetricHistory 按固定采样间隔节流（心跳 10s，历史每 30s 写一次），
// 在保留趋势平滑度的同时降低管理库写入与存储压力。
func shouldSampleMetricHistory(now time.Time) bool {
	nowMs := now.UnixMilli()
	intervalMs := metricHistorySampleInterval.Milliseconds()
	last := metricHistoryLastSample.Load()
	if last != 0 && nowMs >= last && nowMs-last < intervalMs {
		return false
	}
	if metricHistoryLastSample.CompareAndSwap(last, nowMs) {
		return true
	}
	last = metricHistoryLastSample.Load()
	return nowMs < last || nowMs-last >= intervalMs
}

// logMetricHistoryError 限制采样读写异常日志频率（每分钟最多一条），避免管理库抖动时刷屏。
func logMetricHistoryError(format string, args ...any) {
	now := time.Now().UnixMilli()
	last := metricHistoryLogAt.Load()
	if now-last < 60_000 {
		return
	}
	if metricHistoryLogAt.CompareAndSwap(last, now) {
		log.Printf(format, args...)
	}
}

func newMetricHistoryID(now time.Time) string {
	var b [4]byte
	if _, err := cryptorand.Read(b[:]); err == nil {
		return fmt.Sprintf("%d-%s", now.UnixNano(), hex.EncodeToString(b[:]))
	}
	return fmt.Sprintf("%d-%d", now.UnixNano(), metricHistoryIDSeq.Add(1))
}

// writeMetricHistorySample 写入一次运行指标、管理库连接池与各用户连接池采样；
// 表缺失或管理库异常时静默跳过。
func writeMetricHistorySample(db *sqlx.DB, snapshot sysmetrics.Snapshot, pools, mgmt *PoolSnapshot) {
	if db == nil {
		return
	}
	now := time.Now()

	var mgmtMaxOpen, mgmtOpen, mgmtInUse, mgmtIdle int
	var mgmtWaitCount, mgmtWaitDurationMs int64
	if mgmt != nil && len(mgmt.Top) > 0 {
		stat := mgmt.Top[0]
		mgmtMaxOpen = stat.MaxOpen
		mgmtOpen = stat.Open
		mgmtInUse = stat.InUse
		mgmtIdle = stat.Idle
		mgmtWaitCount = stat.WaitCount
		mgmtWaitDurationMs = stat.WaitDurationMs
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var cpuLimitCores any
	if snapshot.CPULimitCores > 0 {
		cpuLimitCores = snapshot.CPULimitCores
	}
	_, err := db.ExecContext(ctx, `INSERT INTO `+metricHistoryTable+` (
		id, instance_id, sampled_at,
		cpu_percent, system_cpu_percent, load1, load5, load15,
		mem_alloc_bytes, mem_sys_bytes, system_mem_used_bytes, system_mem_total_bytes, goroutines,
		io_read_bps, io_write_bps, net_rx_util_percent, net_tx_util_percent,
		cpu_limit_cores, cpu_throttled_count, cpu_throttled_ms, net_rx_bps, net_tx_bps,
		mgmt_pool_max_open, mgmt_pool_open, mgmt_pool_in_use, mgmt_pool_idle,
		mgmt_pool_wait_count, mgmt_pool_wait_duration_ms
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		newMetricHistoryID(now), InstanceID(), now.UnixMilli(),
		snapshot.CPUPercent, snapshot.SystemCPUPercent,
		snapshot.Load1, snapshot.Load5, snapshot.Load15,
		int64(snapshot.MemAllocBytes), int64(snapshot.MemSysBytes),
		nullableUint64(snapshot.SystemMemUsedBytes), nullableUint64(snapshot.SystemMemTotalBytes), snapshot.Goroutines,
		snapshot.IOReadBps, snapshot.IOWriteBps,
		snapshot.NetRxUtilPercent, snapshot.NetTxUtilPercent,
		cpuLimitCores, int64(snapshot.CPUThrottledCount), snapshot.CPUThrottledMs,
		snapshot.NetRxBps, snapshot.NetTxBps,
		mgmtMaxOpen, mgmtOpen, mgmtInUse, mgmtIdle, mgmtWaitCount, mgmtWaitDurationMs,
	)
	if err != nil && !dberr.IsTableNotExist(err) {
		logMetricHistoryError("[OverviewHistory] 写入运行指标采样失败: %v", err)
	}
	writePoolHistorySamples(db, now, pools)
}

// writePoolHistorySamples 按连接池写入采样，每个池一行，便于按连接展示独立趋势。
func writePoolHistorySamples(db *sqlx.DB, now time.Time, pools *PoolSnapshot) {
	if db == nil || pools == nil || len(pools.Top) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	instanceID := InstanceID()
	sampledAt := now.UnixMilli()
	for _, p := range pools.Top {
		_, err := db.ExecContext(ctx, `INSERT INTO `+poolHistoryTable+` (
			id, instance_id, pool_id, sampled_at,
			max_open, open_count, in_use, idle, wait_count, wait_duration_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			newMetricHistoryID(now), instanceID, p.ID, sampledAt,
			p.MaxOpen, p.Open, p.InUse, p.Idle, p.WaitCount, p.WaitDurationMs,
		)
		if err != nil {
			if !dberr.IsTableNotExist(err) {
				logMetricHistoryError("[OverviewHistory] 写入连接池采样失败: %v", err)
			}
			return
		}
	}
}

// cleanupExpiredMetricHistory 清理超过保留期的历史采样，保留天数读取配置（1-7 天，默认 7 天）。
func cleanupExpiredMetricHistory() {
	db := dbaccess.GetOrNil()
	if db == nil {
		return
	}
	days := metricRetentionDays(db)
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	deleteExpired := func(table string) int64 {
		res, err := db.ExecContext(ctx, "DELETE FROM "+table+" WHERE sampled_at < ?", cutoff)
		if err != nil {
			if !dberr.IsTableNotExist(err) {
				log.Printf("[OverviewHistory] 清理过期采样失败(%s): %v", table, err)
			}
			return 0
		}
		n, _ := res.RowsAffected()
		return n
	}
	cleaned := deleteExpired(metricHistoryTable) + deleteExpired(poolHistoryTable)
	if cleaned > 0 {
		log.Printf("[OverviewHistory] 已清理 %d 条过期运行指标与连接池采样（保留 %d 天）", cleaned, days)
	}
}

func metricRetentionDays(db *sqlx.DB) int {
	if db == nil {
		return defaultMetricRetentionDays
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var raw string
	if err := db.GetContext(ctx, &raw, "SELECT config_value FROM t_system_config WHERE config_key = ?", metricRetentionConfigKey); err != nil {
		return defaultMetricRetentionDays
	}
	days, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return defaultMetricRetentionDays
	}
	return normalizeMetricRetentionDays(days)
}

func normalizeMetricRetentionDays(days int) int {
	if days <= 0 {
		return defaultMetricRetentionDays
	}
	if days < minMetricRetentionDays {
		return minMetricRetentionDays
	}
	if days > maxMetricRetentionDays {
		return maxMetricRetentionDays
	}
	return days
}

// GetMetricRetentionDays 返回当前生效的运行指标历史保留天数（1-7，默认 7）。
func GetMetricRetentionDays() int {
	return metricRetentionDays(dbaccess.GetOrNil())
}
