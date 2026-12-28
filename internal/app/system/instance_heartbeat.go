package system

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"websql/internal/config"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/dberr"
	"websql/internal/pkg/safego"
	"websql/internal/sysmetrics"

	"github.com/jmoiron/sqlx"
)

// 多实例心跳：每个实例每 10 秒向共享管理库 UPSERT 自身快照（不含应用版本字段，仅含 Go 运行时版本），
// 在线判定阈值 30 秒；心跳写入与在线判定统一使用管理库当前时间，避免节点时钟偏差。
// 超过 24 小时的过期行在启动时及定时清理；管理库不可用时静默跳过，不影响业务。
const (
	// HeartbeatInterval 心跳上报周期。
	HeartbeatInterval = 10 * time.Second
	// HeartbeatOnlineThreshold 在线判定阈值。
	HeartbeatOnlineThreshold = 30 * time.Second
	// HeartbeatRetention 过期心跳保留时长。
	HeartbeatRetention = 24 * time.Hour
	// instanceHeartbeatTable 心跳表名。
	instanceHeartbeatTable = "t_instance_heartbeat"
)

var (
	// processStartTime 进程启动时间（包初始化记录，供心跳与概览 uptime 使用）。
	processStartTime = time.Now()

	instanceIDOnce  sync.Once
	instanceIDValue string

	goVersionOnce  sync.Once
	goVersionValue string

	instanceAddrMu sync.RWMutex
	instanceAddr   = os.Getenv("WEBSQL_INSTANCE_ADDR")

	heartbeatStartOnce sync.Once
	heartbeatStopOnce  sync.Once
	heartbeatStopCh    chan struct{}
)

// InstanceID 返回当前进程实例 ID：hostname-pid-启动时间戳-短随机串（每次启动生成新 ID）。
func InstanceID() string {
	instanceIDOnce.Do(func() {
		host, _ := os.Hostname()
		host = strings.TrimSpace(host)
		if host == "" {
			host = "instance"
		}
		b := make([]byte, 3)
		suffix := fmt.Sprintf("%06x", time.Now().UnixNano()&0xffffff)
		if _, err := rand.Read(b); err == nil {
			suffix = hex.EncodeToString(b)
		}
		instanceIDValue = fmt.Sprintf("%s-%d-%d-%s", host, os.Getpid(), processStartTime.Unix(), suffix)
	})
	return instanceIDValue
}

// SetInstanceAddr 设置本实例监听地址（由启动入口在确定端口后调用）。
// 已通过环境变量 WEBSQL_INSTANCE_ADDR 显式指定地址时以环境变量为准，不再被监听地址覆盖。
func SetInstanceAddr(addr string) {
	if strings.TrimSpace(os.Getenv("WEBSQL_INSTANCE_ADDR")) != "" {
		return
	}
	instanceAddrMu.Lock()
	instanceAddr = strings.TrimSpace(addr)
	instanceAddrMu.Unlock()
}

func getInstanceAddr() string {
	instanceAddrMu.RLock()
	defer instanceAddrMu.RUnlock()
	return instanceAddr
}

// ProcessStartTime 返回进程启动时间。
func ProcessStartTime() time.Time {
	return processStartTime
}

// instanceGoVersion 返回本实例 Go 运行时版本。
// Go 版本为进程级静态信息，每个实例只在首次需要时采集一次，心跳与概览复用同一结果。
func instanceGoVersion() string {
	goVersionOnce.Do(func() {
		goVersionValue = runtime.Version()
	})
	return goVersionValue
}

// CurrentInstanceMode 返回当前实例部署模式：remote / local / desktop。
func CurrentInstanceMode() string {
	cfg := config.Get()
	if cfg == nil {
		return "local"
	}
	if cfg.IsDesktop {
		return "desktop"
	}
	if cfg.IsRemote {
		return "remote"
	}
	return "local"
}

// StartInstanceHeartbeat 启动心跳上报循环（幂等）：立即上报一次并清理过期行。
func StartInstanceHeartbeat() {
	heartbeatStartOnce.Do(func() {
		stopCh := make(chan struct{})
		heartbeatStopCh = stopCh
		safego.GoWithName("instance-heartbeat", func() {
			// 首次清理与上报在后台执行，避免管理库慢或不可达时阻塞启动关键路径
			cleanupExpiredHeartbeats()
			cleanupExpiredMetricHistory()
			select {
			case <-stopCh:
				return
			default:
			}
			writeInstanceHeartbeat()
			ticker := time.NewTicker(HeartbeatInterval)
			defer ticker.Stop()
			cleanupTicker := time.NewTicker(time.Hour)
			defer cleanupTicker.Stop()
			for {
				select {
				case <-stopCh:
					return
				case <-ticker.C:
					writeInstanceHeartbeat()
				case <-cleanupTicker.C:
					cleanupExpiredHeartbeats()
					cleanupExpiredMetricHistory()
				}
			}
		})
	})
}

// StopInstanceHeartbeat 停止心跳上报并尽力删除本实例记录（退出时调用）。
func StopInstanceHeartbeat() {
	heartbeatStopOnce.Do(func() {
		if heartbeatStopCh != nil {
			close(heartbeatStopCh)
		}
	})
	removeInstanceHeartbeat()
}

// heartbeatMetrics 心跳 metrics 字段的 JSON 结构：实例运行指标 + 连接池快照 + 单实例运行环境。
// 内嵌 sysmetrics.Snapshot 使原有字段保持扁平，旧版本实例读取时忽略新增字段；
// goVersion 为 Go 运行时版本（每实例只采集一次）；管理库为多实例共用，
// 其连通状态与连接池不按实例上报，由概览接口统一采集。
type heartbeatMetrics struct {
	sysmetrics.Snapshot
	Pools     *PoolSnapshot `json:"pools,omitempty"`
	GoVersion string        `json:"goVersion,omitempty"`
}

// pingManagementDB 探测管理库连通性与耗时，供概览当前实例与心跳上报共用。
func pingManagementDB(db *sqlx.DB) (string, int64) {
	if db == nil {
		return "error", 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	if err := db.PingContext(ctx); err != nil {
		return "error", 0
	}
	return "ok", time.Since(start).Milliseconds()
}

func writeInstanceHeartbeat() {
	// 无论管理库是否可用都刷新一次连接池快照缓存，供概览接口降级展示使用
	pools := refreshPoolSnapshot()
	mgmtPool := refreshManagementPoolSnapshot()
	db := dbaccess.GetOrNil()
	if db == nil {
		return
	}
	snapshot := sysmetrics.Current()
	metricsJSON, err := json.Marshal(heartbeatMetrics{
		Snapshot:  snapshot,
		Pools:     pools,
		GoVersion: instanceGoVersion(),
	})
	if err != nil {
		return
	}
	// 运行指标历史采样：供管理驾驶舱趋势图使用（每 30 秒一次），失败静默跳过不影响心跳
	if shouldSampleMetricHistory(time.Now()) {
		writeMetricHistorySample(db, snapshot, pools, mgmtPool)
	}
	host, _ := os.Hostname()
	if host == "" {
		host = "instance"
	}
	addr := getInstanceAddr()
	mode := CurrentInstanceMode()
	uptimeSec := int64(time.Since(processStartTime).Seconds())
	if uptimeSec < 0 {
		uptimeSec = 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	driver := db.DriverName()
	var execErr error
	switch driver {
	case "mysql", "mariadb":
		_, execErr = db.ExecContext(ctx, `
			INSERT INTO t_instance_heartbeat (instance_id, hostname, addr, pid, mode, started_at, last_seen_at, metrics)
			VALUES (?, ?, ?, ?, ?, DATE_SUB(NOW(), INTERVAL ? SECOND), NOW(), ?)
			ON DUPLICATE KEY UPDATE hostname=VALUES(hostname), addr=VALUES(addr), pid=VALUES(pid),
				mode=VALUES(mode), last_seen_at=NOW(), metrics=VALUES(metrics)`,
			InstanceID(), host, addr, os.Getpid(), mode, uptimeSec, string(metricsJSON))
	case "oracle":
		_, execErr = db.ExecContext(ctx, `
			MERGE INTO t_instance_heartbeat t
			USING (SELECT ? AS instance_id FROM dual) s ON (t.instance_id = s.instance_id)
			WHEN MATCHED THEN UPDATE SET hostname=?, addr=?, pid=?, mode=?, last_seen_at=SYSTIMESTAMP, metrics=?
			WHEN NOT MATCHED THEN INSERT (instance_id, hostname, addr, pid, mode, started_at, last_seen_at, metrics)
			VALUES (?, ?, ?, ?, ?, SYSTIMESTAMP - NUMTODSINTERVAL(?, 'SECOND'), SYSTIMESTAMP, ?)`,
			InstanceID(), host, addr, os.Getpid(), mode, string(metricsJSON),
			InstanceID(), host, addr, os.Getpid(), mode, uptimeSec, string(metricsJSON))
	default: // sqlite / sqlite3
		_, execErr = db.ExecContext(ctx, `
			INSERT INTO t_instance_heartbeat (instance_id, hostname, addr, pid, mode, started_at, last_seen_at, metrics)
			VALUES (?, ?, ?, ?, ?, datetime(CURRENT_TIMESTAMP, ?), CURRENT_TIMESTAMP, ?)
			ON CONFLICT(instance_id) DO UPDATE SET hostname=excluded.hostname, addr=excluded.addr,
				pid=excluded.pid, mode=excluded.mode, last_seen_at=CURRENT_TIMESTAMP, metrics=excluded.metrics`,
			InstanceID(), host, addr, os.Getpid(), mode, fmt.Sprintf("-%d seconds", uptimeSec), string(metricsJSON))
	}
	if execErr != nil {
		// 管理库不可用或表缺失时静默跳过，不影响主流程
		return
	}
}

func removeInstanceHeartbeat() {
	db := dbaccess.GetOrNil()
	if db == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _ = db.ExecContext(ctx, "DELETE FROM t_instance_heartbeat WHERE instance_id = ?", InstanceID())
}

func cleanupExpiredHeartbeats() {
	db := dbaccess.GetOrNil()
	if db == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var query string
	switch db.DriverName() {
	case "mysql", "mariadb":
		query = "DELETE FROM t_instance_heartbeat WHERE last_seen_at < DATE_SUB(NOW(), INTERVAL 24 HOUR)"
	case "oracle":
		query = "DELETE FROM t_instance_heartbeat WHERE last_seen_at < SYSTIMESTAMP - INTERVAL '24' HOUR"
	default:
		query = "DELETE FROM t_instance_heartbeat WHERE last_seen_at < datetime(CURRENT_TIMESTAMP, '-24 hours')"
	}
	if _, err := db.ExecContext(ctx, query); err != nil && !dberr.IsTableNotExist(err) {
		return
	}
}

// flexTime 兼容扫描各驱动返回的 time.Time / string / []byte 时间值。
// 无时区字符串按 UTC 解析（SQLite CURRENT_TIMESTAMP 为 UTC）；对同一管理库同一驱动的
// 时间值比较（dbNow/lastSeen/started）使用一致解析口径即可得到正确差值。
type flexTime struct {
	Time  time.Time
	Valid bool
}

func (t *flexTime) Scan(src any) error {
	t.Time = time.Time{}
	t.Valid = false
	if src == nil {
		return nil
	}
	switch v := src.(type) {
	case time.Time:
		t.Time = v
		t.Valid = true
		return nil
	case string:
		return t.parse(v)
	case []byte:
		return t.parse(string(v))
	default:
		return fmt.Errorf("flexTime: unsupported type %T", src)
	}
}

func (t *flexTime) parse(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if tm, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			t.Time = tm
			t.Valid = true
			return nil
		}
	}
	return nil
}

// parseAnyDBTime 将查询返回的数据库当前时间值解析为 time.Time。
func parseAnyDBTime(v any) (time.Time, bool) {
	var ft flexTime
	if err := ft.Scan(v); err != nil {
		return time.Time{}, false
	}
	return ft.Time, ft.Valid
}

type heartbeatRow struct {
	InstanceID string   `db:"instance_id"`
	Hostname   string   `db:"hostname"`
	Addr       string   `db:"addr"`
	PID        int      `db:"pid"`
	Mode       string   `db:"mode"`
	StartedAt  flexTime `db:"started_at"`
	LastSeenAt flexTime `db:"last_seen_at"`
	Metrics    string   `db:"metrics"`
	Online     int      `db:"online"`
}

// SnapshotInstance 概览接口返回的实例信息（不含应用版本字段，仅含 Go 运行时版本）。
// GoVersion 为单实例运行环境，旧版本心跳可能缺失。
type SnapshotInstance struct {
	InstanceID    string              `json:"instanceId"`
	Hostname      string              `json:"hostname"`
	Addr          string              `json:"addr"`
	PID           int                 `json:"pid"`
	Mode          string              `json:"mode"`
	IsCurrent     bool                `json:"isCurrent"`
	Online        bool                `json:"online"`
	StartedAt     string              `json:"startedAt"`
	LastSeenAt    string              `json:"lastSeenAt"`
	UptimeSeconds int64               `json:"uptimeSeconds"`
	Metrics       sysmetrics.Snapshot `json:"metrics"`
	Pools         *PoolSnapshot       `json:"pools,omitempty"`
	GoVersion     string              `json:"goVersion,omitempty"`
}

func dbNowAndThreshold(driver string) (nowExpr, thresholdExpr string) {
	switch driver {
	case "mysql", "mariadb":
		return "NOW()", "DATE_SUB(NOW(), INTERVAL 30 SECOND)"
	case "oracle":
		return "SYSTIMESTAMP", "SYSTIMESTAMP - INTERVAL '30' SECOND"
	default:
		return "CURRENT_TIMESTAMP", "datetime(CURRENT_TIMESTAMP, '-30 seconds')"
	}
}

// loadHeartbeatInstances 读取全部心跳行并换算为本地时间视角的快照（在线判定在 SQL 侧按管理库时间完成）。
func loadHeartbeatInstances() []SnapshotInstance {
	db := dbaccess.GetOrNil()
	if db == nil {
		return nil
	}
	driver := db.DriverName()
	nowExpr, thresholdExpr := dbNowAndThreshold(driver)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var nowVal any
	if err := db.GetContext(ctx, &nowVal, "SELECT "+nowExpr); err != nil {
		return nil
	}
	dbNow, ok := parseAnyDBTime(nowVal)
	if !ok {
		dbNow = time.Now()
	}

	query := fmt.Sprintf(`SELECT instance_id, COALESCE(hostname, '') AS hostname, COALESCE(addr, '') AS addr,
		COALESCE(pid, 0) AS pid, COALESCE(mode, '') AS mode, started_at, last_seen_at,
		COALESCE(metrics, '') AS metrics,
		CASE WHEN last_seen_at >= %s THEN 1 ELSE 0 END AS online
		FROM %s`, thresholdExpr, instanceHeartbeatTable)
	var rows []heartbeatRow
	if err := db.SelectContext(ctx, &rows, query); err != nil {
		return nil
	}

	localNow := time.Now()
	instances := make([]SnapshotInstance, 0, len(rows))
	for _, row := range rows {
		online := row.Online > 0
		lastSeen := row.LastSeenAt.Time
		if !row.LastSeenAt.Valid {
			lastSeen = dbNow
		}
		started := row.StartedAt.Time
		if !row.StartedAt.Valid {
			started = lastSeen
		}
		age := dbNow.Sub(lastSeen)
		if age < 0 {
			age = 0
		}
		baseUptime := lastSeen.Sub(started)
		if baseUptime < 0 {
			baseUptime = 0
		}
		uptime := baseUptime
		lastSeenLocal := localNow.Add(-age)
		if online {
			uptime = baseUptime + age
			lastSeenLocal = localNow
		}
		startedLocal := localNow.Add(-uptime)

		var hm heartbeatMetrics
		if row.Metrics != "" {
			_ = json.Unmarshal([]byte(row.Metrics), &hm)
		}

		instances = append(instances, SnapshotInstance{
			InstanceID:    row.InstanceID,
			Hostname:      row.Hostname,
			Addr:          row.Addr,
			PID:           row.PID,
			Mode:          row.Mode,
			IsCurrent:     false,
			Online:        online,
			StartedAt:     startedLocal.Format(time.RFC3339),
			LastSeenAt:    lastSeenLocal.Format(time.RFC3339),
			UptimeSeconds: int64(uptime.Seconds()),
			Metrics:       hm.Snapshot,
			Pools:         hm.Pools,
			GoVersion:     hm.GoVersion,
		})
	}
	return instances
}

// IsPrimaryInstance 判断当前实例是否为多实例部署中的主实例，负责全局唯一的后台任务
// （如监控指标采集与过期数据清理），避免共享管理库被多实例重复写入与并发清理。
// 本地/桌面模式为单实例，恒返回 true；远程多实例模式以心跳表中在线实例里运行时间最长
// （uptime 最大）者为主，运行时间相同则取 instance_id 最小者：各实例读取同一份心跳表得到
// 一致结论，主实例下线超过 30 秒心跳阈值后由下一个在线实例自动接替，新实例启动不会抢占
// 健康的主实例。心跳表尚无在线实例（如首次启动尚未写入心跳）或不可用时由当前实例自行承担，
// 避免后台任务整体停摆（心跳表不可用时采集本身也会失败）。
func IsPrimaryInstance() bool {
	cfg := config.Get()
	if cfg == nil || !cfg.IsRemote {
		return true
	}
	self := InstanceID()
	primaryID := ""
	var primaryUptime int64
	for _, ins := range loadHeartbeatInstances() {
		if !ins.Online {
			continue
		}
		if primaryID == "" || ins.UptimeSeconds > primaryUptime ||
			(ins.UptimeSeconds == primaryUptime && ins.InstanceID < primaryID) {
			primaryID = ins.InstanceID
			primaryUptime = ins.UptimeSeconds
		}
	}
	if primaryID == "" {
		return true
	}
	return primaryID == self
}

// buildCurrentInstanceSnapshot 基于本进程内存构造当前实例快照（管理库不可用时仍可返回）。
func buildCurrentInstanceSnapshot() SnapshotInstance {
	now := time.Now()
	host, _ := os.Hostname()
	if host == "" {
		host = "instance"
	}
	uptime := int64(time.Since(processStartTime).Seconds())
	if uptime < 0 {
		uptime = 0
	}
	return SnapshotInstance{
		InstanceID:    InstanceID(),
		Hostname:      host,
		Addr:          getInstanceAddr(),
		PID:           os.Getpid(),
		Mode:          CurrentInstanceMode(),
		IsCurrent:     true,
		Online:        true,
		StartedAt:     processStartTime.Format(time.RFC3339),
		LastSeenAt:    now.Format(time.RFC3339),
		UptimeSeconds: uptime,
		Metrics:       sysmetrics.Current(),
		Pools:         currentPoolSnapshot(),
		GoVersion:     instanceGoVersion(),
	}
}
