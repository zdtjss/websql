// Package sysmetrics 采集实例级运行指标（进程/宿主 CPU、系统负载、进程/宿主内存、IO 吞吐、网络负载）。
//
// 后台 goroutine 每 5 秒采样一次，将最近快照保存在内存中；接口请求只读取内存快照，
// 不触发阻塞式系统调用。采集失败或平台不支持时对应指标为 null，不影响其他字段。
package sysmetrics

import (
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/process"

	"websql/internal/pkg/safego"
)

const (
	// DefaultInterval 默认采样周期（5 秒）。
	DefaultInterval = 5 * time.Second
	// cgroupV2IOStatPath 宿主 cgroup v2 IO 统计文件路径。
	cgroupV2IOStatPath = "/sys/fs/cgroup/io.stat"
	// procDiskStatsPath Linux 块设备 IO 统计文件路径。
	procDiskStatsPath = "/proc/diskstats"

	// ScopeHost 宿主（操作系统）口径。
	ScopeHost = "host"
	// ScopeContainer 容器 cgroup 口径。
	ScopeContainer = "container"
)

// Snapshot 最近一次采样的实例运行指标。
// Load*、IO*、Net* 为指针：平台不支持或无权限时为 nil（JSON null）。
type Snapshot struct {
	CPUPercent       float64  `json:"cpuPercent"`
	SystemCPUPercent float64  `json:"systemCpuPercent"`
	Load1            *float64 `json:"load1"`
	Load5            *float64 `json:"load5"`
	Load15           *float64 `json:"load15"`
	MemAllocBytes    uint64   `json:"memAllocBytes"`
	MemSysBytes      uint64   `json:"memSysBytes"`
	// SystemMemUsedBytes/SystemMemTotalBytes 为宿主（操作系统）或容器 cgroup 内存已用与总量，采集失败时为 nil。
	SystemMemUsedBytes  *uint64  `json:"systemMemUsedBytes"`
	SystemMemTotalBytes *uint64  `json:"systemMemTotalBytes"`
	Goroutines          int      `json:"goroutines"`
	GoroutinesPeak      int      `json:"goroutinesPeak"`
	GCCount             uint32   `json:"gcCount"`
	IOReadBps           *float64 `json:"ioReadBps"`
	IOWriteBps          *float64 `json:"ioWriteBps"`
	NetRxUtilPercent    *float64 `json:"netRxUtilPercent"`
	NetTxUtilPercent    *float64 `json:"netTxUtilPercent"`
	// Scope 指标采集口径：host 为宿主机，container 为容器 cgroup（旧版本心跳缺失按 host 处理）。
	Scope string `json:"scope"`
	// CPUUsageCores 容器实际消耗 CPU 核数（容器口径）。
	CPUUsageCores float64 `json:"cpuUsageCores"`
	// CPULimitCores 容器有效 CPU 上限核数（quota/period；无 quota 时为可用核数）。
	CPULimitCores float64 `json:"cpuLimitCores"`
	// CPULimited 是否设置了 CPU 配额硬上限。
	CPULimited bool `json:"cpuLimited"`
	// CPUThrottledCount/CPUThrottledMs 最近一个采样周期内被限流次数与时长（毫秒）。
	CPUThrottledCount uint64  `json:"cpuThrottledCount"`
	CPUThrottledMs    float64 `json:"cpuThrottledMs"`
	// MemLimited 内存总量是否为容器内存上限（false 表示无上限，总量取宿主总量）。
	MemLimited bool `json:"memLimited"`
	// NetRxBps/NetTxBps 网络收发字节速率（字节/秒）。
	NetRxBps *float64 `json:"netRxBps"`
	NetTxBps *float64 `json:"netTxBps"`
}

// NetNIC 单个网卡的累计收发字节数与链路速率（bit/s）。
// SpeedBps 为 0 表示无法读取链路速率（如虚拟网卡），该网卡不参与带宽利用率计算。
type NetNIC struct {
	Name     string
	RxBytes  uint64
	TxBytes  uint64
	SpeedBps uint64
}

// RawCounters 单次采样得到的原始计数器，用于相邻两次采样求差值。
type RawCounters struct {
	// Scope 采集口径：host（默认，空值等价）或 container。
	Scope string
	// Cgroup 容器 cgroup 原始计数（仅 Scope=container 时有效）。
	Cgroup            cgroupSample
	ProcCPUSeconds    float64
	ProcCPUOK         bool
	HostIdleSeconds   float64
	HostTotalSeconds  float64
	HostCPUOK         bool
	HostMemUsedBytes  uint64
	HostMemTotalBytes uint64
	HostMemOK         bool
	IOReadBytes       uint64
	IOWriteBytes      uint64
	IOOK              bool
	NetNICs           []NetNIC
	Load1             *float64
	Load5             *float64
	Load15            *float64
}

// Sampler 可替换的计数器采样函数（便于单测注入）。
type Sampler func() RawCounters

// Collector 指标采集器：持有最近快照与上一次原始计数，并发安全。
type Collector struct {
	mu        sync.RWMutex
	snapshot  Snapshot
	prev      RawCounters
	prevAt    time.Time
	hasPrev   bool
	startedAt time.Time

	sampler  Sampler
	interval time.Duration

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
}

// New 创建使用默认采样器的采集器（5 秒周期）。
func New() *Collector {
	return NewWithOptions(defaultSampler, DefaultInterval)
}

// NewWithOptions 创建采集器；测试可注入自定义采样器与周期。
func NewWithOptions(sampler Sampler, interval time.Duration) *Collector {
	if sampler == nil {
		sampler = defaultSampler
	}
	if interval <= 0 {
		interval = DefaultInterval
	}
	return &Collector{sampler: sampler, interval: interval}
}

// Start 启动后台采样循环（幂等）。首次采样立即执行，使首个请求即可读到内存/运行时指标。
func (c *Collector) Start() {
	c.startOnce.Do(func() {
		c.stopCh = make(chan struct{})
		stopCh := c.stopCh
		c.collectAt(time.Now())
		safego.GoWithName("sysmetrics-collector", func() {
			ticker := time.NewTicker(c.interval)
			defer ticker.Stop()
			for {
				select {
				case <-stopCh:
					return
				case now := <-ticker.C:
					c.collectAt(now)
				}
			}
		})
	})
}

// Stop 停止后台采样循环（幂等）。
func (c *Collector) Stop() {
	c.stopOnce.Do(func() {
		if c.stopCh != nil {
			close(c.stopCh)
		}
	})
}

// Snapshot 返回最近一次快照副本（并发安全，不阻塞）。
func (c *Collector) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return cloneSnapshot(c.snapshot)
}

// collectAt 执行一次采样并计算速率指标。
func (c *Collector) collectAt(now time.Time) {
	cur := c.sampler()

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.startedAt.IsZero() {
		c.startedAt = now
	}

	wall := 0.0
	if c.hasPrev {
		wall = now.Sub(c.prevAt).Seconds()
	}
	scope := normalizeScope(cur.Scope)
	sameScope := c.hasPrev && wall > 0 && scope == normalizeScope(c.prev.Scope)

	cpuPercent := 0.0
	if c.hasPrev && wall > 0 {
		if cur.ProcCPUOK && c.prev.ProcCPUOK {
			delta := cur.ProcCPUSeconds - c.prev.ProcCPUSeconds
			if delta > 0 {
				cpuPercent = round1(delta / wall * 100)
			}
		}
	}

	sysCPUPercent := 0.0
	cpuUsageCores := 0.0
	cpuLimitCores := 0.0
	cpuLimited := false
	var throttledCount uint64
	throttledMs := 0.0
	if scope == ScopeContainer {
		cpuLimitCores = cur.Cgroup.CPULimitCores
		if cpuLimitCores <= 0 {
			cpuLimitCores = float64(runtime.NumCPU())
		}
		cpuLimited = cur.Cgroup.CPULimited
		if sameScope {
			if cur.Cgroup.CPUOK && c.prev.Cgroup.CPUOK {
				delta := cur.Cgroup.CPUUsageSeconds - c.prev.Cgroup.CPUUsageSeconds
				if delta >= 0 {
					cores := delta / wall
					cpuUsageCores = round4(cores)
					if cpuLimitCores > 0 {
						sysCPUPercent = round1(clampPercent(cores / cpuLimitCores * 100))
					}
				}
			}
			if cur.Cgroup.ThrottledOK && c.prev.Cgroup.ThrottledOK {
				if cur.Cgroup.ThrottledCount >= c.prev.Cgroup.ThrottledCount {
					throttledCount = cur.Cgroup.ThrottledCount - c.prev.Cgroup.ThrottledCount
				}
				if cur.Cgroup.ThrottledMs >= c.prev.Cgroup.ThrottledMs {
					throttledMs = round1(cur.Cgroup.ThrottledMs - c.prev.Cgroup.ThrottledMs)
				}
			}
		}
	} else if sameScope && cur.HostCPUOK && c.prev.HostCPUOK {
		totalDelta := cur.HostTotalSeconds - c.prev.HostTotalSeconds
		idleDelta := cur.HostIdleSeconds - c.prev.HostIdleSeconds
		if totalDelta > 0 {
			sysCPUPercent = round1(clampPercent((1 - idleDelta/totalDelta) * 100))
		}
	}

	var ioRead, ioWrite *float64
	if cur.IOOK {
		readVal := 0.0
		writeVal := 0.0
		if c.hasPrev && c.prev.IOOK && wall > 0 {
			if cur.IOReadBytes >= c.prev.IOReadBytes {
				readVal = math.Round(float64(cur.IOReadBytes-c.prev.IOReadBytes) / wall)
			}
			if cur.IOWriteBytes >= c.prev.IOWriteBytes {
				writeVal = math.Round(float64(cur.IOWriteBytes-c.prev.IOWriteBytes) / wall)
			}
		}
		ioRead, ioWrite = &readVal, &writeVal
	}

	var netRx, netTx *float64
	if hasKnownNetSpeed(cur.NetNICs) {
		if c.hasPrev && wall > 0 {
			if rx, tx, ok := netUtilization(c.prev.NetNICs, cur.NetNICs, wall); ok {
				netRx, netTx = &rx, &tx
			}
		}
		if netRx == nil {
			rxZero, txZero := 0.0, 0.0
			netRx, netTx = &rxZero, &txZero
		}
	}

	var netRxBps, netTxBps *float64
	if len(cur.NetNICs) > 0 {
		rxBps, txBps := 0.0, 0.0
		if c.hasPrev && wall > 0 {
			rxBps, txBps = netByteRate(c.prev.NetNICs, cur.NetNICs, wall)
		}
		netRxBps, netTxBps = &rxBps, &txBps
	}

	var sysMemUsed, sysMemTotal *uint64
	memLimited := false
	if scope == ScopeContainer && cur.Cgroup.MemOK {
		used := cur.Cgroup.MemUsedBytes
		total := cur.Cgroup.MemLimitBytes
		if cur.Cgroup.MemLimited && total > 0 {
			memLimited = true
		} else if cur.HostMemTotalBytes > 0 {
			// 容器未设置内存上限时，总量按宿主物理内存展示
			total = cur.HostMemTotalBytes
		}
		if total > 0 {
			if used > total {
				used = total
			}
			sysMemUsed, sysMemTotal = &used, &total
		}
	} else if cur.HostMemOK && cur.HostMemTotalBytes > 0 {
		used := cur.HostMemUsedBytes
		if used > cur.HostMemTotalBytes {
			used = cur.HostMemTotalBytes
		}
		total := cur.HostMemTotalBytes
		sysMemUsed, sysMemTotal = &used, &total
	}

	// Goroutine 仅看瞬时值无法识别泄漏：同时记录进程启动以来的峰值，
	// 当前值贴近峰值且峰值持续抬升才是泄漏信号。
	goroutines := runtime.NumGoroutine()
	goroutinesPeak := c.snapshot.GoroutinesPeak
	if goroutines > goroutinesPeak {
		goroutinesPeak = goroutines
	}

	c.snapshot = Snapshot{
		CPUPercent:          cpuPercent,
		SystemCPUPercent:    sysCPUPercent,
		Load1:               cur.Load1,
		Load5:               cur.Load5,
		Load15:              cur.Load15,
		MemAllocBytes:       mem.Alloc,
		MemSysBytes:         mem.Sys,
		SystemMemUsedBytes:  sysMemUsed,
		SystemMemTotalBytes: sysMemTotal,
		Goroutines:          goroutines,
		GoroutinesPeak:      goroutinesPeak,
		GCCount:             mem.NumGC,
		IOReadBps:           ioRead,
		IOWriteBps:          ioWrite,
		NetRxUtilPercent:    netRx,
		NetTxUtilPercent:    netTx,
		Scope:               scope,
		CPUUsageCores:       cpuUsageCores,
		CPULimitCores:       cpuLimitCores,
		CPULimited:          cpuLimited,
		CPUThrottledCount:   throttledCount,
		CPUThrottledMs:      throttledMs,
		MemLimited:          memLimited,
		NetRxBps:            netRxBps,
		NetTxBps:            netTxBps,
	}
	c.prev = cur
	c.prevAt = now
	c.hasPrev = true
}

// normalizeScope 规范化采集口径，空值等价于宿主口径。
func normalizeScope(scope string) string {
	if scope == ScopeContainer {
		return ScopeContainer
	}
	return ScopeHost
}

// netByteRate 按相邻两次采样差分计算网卡总收发字节速率（字节/秒），按网卡名匹配累加。
func netByteRate(prev, cur []NetNIC, wall float64) (rxBps, txBps float64) {
	if wall <= 0 {
		return 0, 0
	}
	prevByName := make(map[string]NetNIC, len(prev))
	for _, nic := range prev {
		prevByName[nic.Name] = nic
	}
	var rx, tx float64
	for _, nic := range cur {
		old, ok := prevByName[nic.Name]
		if !ok {
			continue
		}
		if nic.RxBytes >= old.RxBytes {
			rx += float64(nic.RxBytes - old.RxBytes)
		}
		if nic.TxBytes >= old.TxBytes {
			tx += float64(nic.TxBytes - old.TxBytes)
		}
	}
	return math.Round(rx / wall), math.Round(tx / wall)
}

func hasKnownNetSpeed(nics []NetNIC) bool {
	for _, nic := range nics {
		if nic.SpeedBps > 0 {
			return true
		}
	}
	return false
}

// netUtilization 按相邻两次采样差分计算网卡带宽利用率（%）：
// 分别取接收、发送方向负载最高的已匹配网卡，避免多个空闲或虚拟网卡拉低整体占比。
func netUtilization(prev, cur []NetNIC, wall float64) (rxPercent, txPercent float64, ok bool) {
	if wall <= 0 {
		return 0, 0, false
	}
	prevByName := make(map[string]NetNIC, len(prev))
	for _, nic := range prev {
		if nic.SpeedBps > 0 {
			prevByName[nic.Name] = nic
		}
	}
	matched := false
	for _, nic := range cur {
		if nic.SpeedBps == 0 {
			continue
		}
		old, exists := prevByName[nic.Name]
		if !exists {
			continue
		}
		matched = true
		speed := float64(nic.SpeedBps)
		if nic.RxBytes >= old.RxBytes {
			util := (float64(nic.RxBytes-old.RxBytes) * 8 / wall) / speed * 100
			if util > rxPercent {
				rxPercent = util
			}
		}
		if nic.TxBytes >= old.TxBytes {
			util := (float64(nic.TxBytes-old.TxBytes) * 8 / wall) / speed * 100
			if util > txPercent {
				txPercent = util
			}
		}
	}
	if !matched {
		return 0, 0, false
	}
	return clampPercent(round1(rxPercent)), clampPercent(round1(txPercent)), true
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func cloneSnapshot(s Snapshot) Snapshot {
	out := s
	if s.Load1 != nil {
		v := *s.Load1
		out.Load1 = &v
	}
	if s.Load5 != nil {
		v := *s.Load5
		out.Load5 = &v
	}
	if s.Load15 != nil {
		v := *s.Load15
		out.Load15 = &v
	}
	if s.SystemMemUsedBytes != nil {
		v := *s.SystemMemUsedBytes
		out.SystemMemUsedBytes = &v
	}
	if s.SystemMemTotalBytes != nil {
		v := *s.SystemMemTotalBytes
		out.SystemMemTotalBytes = &v
	}
	if s.IOReadBps != nil {
		v := *s.IOReadBps
		out.IOReadBps = &v
	}
	if s.IOWriteBps != nil {
		v := *s.IOWriteBps
		out.IOWriteBps = &v
	}
	if s.NetRxUtilPercent != nil {
		v := *s.NetRxUtilPercent
		out.NetRxUtilPercent = &v
	}
	if s.NetTxUtilPercent != nil {
		v := *s.NetTxUtilPercent
		out.NetTxUtilPercent = &v
	}
	if s.NetRxBps != nil {
		v := *s.NetRxBps
		out.NetRxBps = &v
	}
	if s.NetTxBps != nil {
		v := *s.NetTxBps
		out.NetTxBps = &v
	}
	return out
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

var (
	hostMemTotalMu    sync.RWMutex
	hostMemTotalValue uint64
)

// cachedHostMemTotal 缓存宿主物理内存总量：物理内存固定，仅首次成功采集后复用，后续采样不再覆盖。
func cachedHostMemTotal(vmTotal uint64) uint64 {
	hostMemTotalMu.RLock()
	total := hostMemTotalValue
	hostMemTotalMu.RUnlock()
	if total > 0 {
		return total
	}
	if vmTotal == 0 {
		return 0
	}
	hostMemTotalMu.Lock()
	if hostMemTotalValue == 0 {
		hostMemTotalValue = vmTotal
	}
	total = hostMemTotalValue
	hostMemTotalMu.Unlock()
	return total
}

// defaultSampler 采集当前进程的原始计数器（失败时单项降级，不影响其他字段）。
// 容器内优先使用容器自身 cgroup 口径；cgroup 不可用时降级为宿主口径。
func defaultSampler() RawCounters {
	var rc RawCounters
	rc.Scope = ScopeHost
	if inContainer() {
		if cg := sampleCgroup(); cg.anyOK() {
			rc.Scope = ScopeContainer
			rc.Cgroup = cg
		}
	}

	// 进程 CPU 时间（秒）
	if sec, ok := sampleProcCPUSeconds(); ok {
		rc.ProcCPUSeconds = sec
		rc.ProcCPUOK = true
	}

	// 宿主 CPU 时间（秒）：idle + iowait 视为空闲；容器模式改用 cgroup CPU 用量
	if rc.Scope == ScopeHost {
		if times, err := cpu.Times(false); err == nil && len(times) > 0 {
			t := times[0]
			idle := t.Idle + t.Iowait
			total := t.User + t.System + t.Nice + t.Idle + t.Iowait + t.Irq + t.Softirq + t.Steal
			if total > 0 {
				rc.HostIdleSeconds = idle
				rc.HostTotalSeconds = total
				rc.HostCPUOK = true
			}
		}
	}

	// 宿主（操作系统）内存：物理内存总量仅首次采集并缓存，每次采样只更新已用内存；采集失败时返回 null。
	// 容器未设置内存上限时，宿主总量作为容器内存总量的展示上限。
	if vm, err := mem.VirtualMemory(); err == nil && vm != nil {
		if total := cachedHostMemTotal(vm.Total); total > 0 {
			used := vm.Used
			if used > total {
				used = total
			}
			rc.HostMemUsedBytes = used
			rc.HostMemTotalBytes = total
			rc.HostMemOK = true
		}
	}

	// 系统负载：Windows 不支持，返回 null；容器内仍取宿主负载（前端标注为宿主负载）
	if runtime.GOOS != "windows" {
		if avg, err := load.Avg(); err == nil && avg != nil {
			l1, l5, l15 := avg.Load1, avg.Load5, avg.Load15
			rc.Load1, rc.Load5, rc.Load15 = &l1, &l5, &l15
		}
	}

	// IO 吞吐：容器内仅用自身 cgroup（不回退宿主整盘统计）；宿主优先 cgroup/diskstats，回退 gopsutil
	if rc.Scope == ScopeContainer {
		if rc.Cgroup.IOOK {
			rc.IOReadBytes = rc.Cgroup.IOReadBytes
			rc.IOWriteBytes = rc.Cgroup.IOWriteBytes
			rc.IOOK = true
		}
	} else if read, write, ok := sampleIOCounters(); ok {
		rc.IOReadBytes = read
		rc.IOWriteBytes = write
		rc.IOOK = true
	}

	// 网络负载：采集各网卡累计字节数与链路速率，平台不支持时为空
	rc.NetNICs = sampleNetNICs()

	return rc
}

func sampleProcCPUSeconds() (float64, bool) {
	p, err := process.NewProcess(int32(os.Getpid()))
	if err != nil || p == nil {
		return 0, false
	}
	ts, err := p.Times()
	if err != nil || ts == nil {
		return 0, false
	}
	return ts.User + ts.System, true
}

func sampleIOCounters() (uint64, uint64, bool) {
	if runtime.GOOS == "linux" {
		if data, err := os.ReadFile(cgroupV2IOStatPath); err == nil && len(data) > 0 {
			if read, write, ok := parseCgroupV2IOStat(data); ok {
				return read, write, true
			}
		}
		if read, write, ok := readProcDiskStats(); ok {
			return read, write, true
		}
	}
	counters, err := disk.IOCounters()
	if err != nil || len(counters) == 0 {
		return 0, 0, false
	}
	var read, write uint64
	for _, c := range counters {
		read += c.ReadBytes
		write += c.WriteBytes
	}
	return read, write, true
}

// readProcDiskStats 解析 Linux /proc/diskstats，扇区换算为字节（每扇区 512 字节）。
func readProcDiskStats() (uint64, uint64, bool) {
	data, err := os.ReadFile(procDiskStatsPath)
	if err != nil || len(data) == 0 {
		return 0, 0, false
	}
	var read, write uint64
	found := false
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}
		sectorsRead, err1 := strconv.ParseUint(fields[5], 10, 64)
		sectorsWritten, err2 := strconv.ParseUint(fields[9], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		read += sectorsRead * 512
		write += sectorsWritten * 512
		found = true
	}
	return read, write, found
}

// ─── 全局默认采集器 ───

var defaultCollector = New()

// Start 启动全局默认采集器。
func Start() {
	defaultCollector.Start()
}

// Stop 停止全局默认采集器。
func Stop() {
	defaultCollector.Stop()
}

// Current 返回全局默认采集器最近一次快照。
func Current() Snapshot {
	return defaultCollector.Snapshot()
}
