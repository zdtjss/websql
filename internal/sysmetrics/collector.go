// Package sysmetrics 采集实例级运行指标（进程/宿主 CPU、系统负载、内存、IO 吞吐、网络负载）。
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
	"github.com/shirou/gopsutil/v4/process"

	"websql/internal/pkg/safego"
)

const (
	// DefaultInterval 默认采样周期（5 秒）。
	DefaultInterval = 5 * time.Second
	// cgroupV2IOStatPath 容器 cgroup v2 IO 统计文件路径。
	cgroupV2IOStatPath = "/sys/fs/cgroup/io.stat"
	// procDiskStatsPath Linux 块设备 IO 统计文件路径。
	procDiskStatsPath = "/proc/diskstats"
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
	Goroutines       int      `json:"goroutines"`
	GoroutinesPeak   int      `json:"goroutinesPeak"`
	GCCount          uint32   `json:"gcCount"`
	IOReadBps        *float64 `json:"ioReadBps"`
	IOWriteBps       *float64 `json:"ioWriteBps"`
	NetRxUtilPercent *float64 `json:"netRxUtilPercent"`
	NetTxUtilPercent *float64 `json:"netTxUtilPercent"`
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
	ProcCPUSeconds   float64
	ProcCPUOK        bool
	HostIdleSeconds  float64
	HostTotalSeconds float64
	HostCPUOK        bool
	IOReadBytes      uint64
	IOWriteBytes     uint64
	IOOK             bool
	NetNICs          []NetNIC
	Load1            *float64
	Load5            *float64
	Load15           *float64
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

	cpuPercent := 0.0
	sysCPUPercent := 0.0
	if c.hasPrev && wall > 0 {
		if cur.ProcCPUOK && c.prev.ProcCPUOK {
			delta := cur.ProcCPUSeconds - c.prev.ProcCPUSeconds
			if delta > 0 {
				cpuPercent = round1(delta / wall * 100)
			}
		}
		if cur.HostCPUOK && c.prev.HostCPUOK {
			totalDelta := cur.HostTotalSeconds - c.prev.HostTotalSeconds
			idleDelta := cur.HostIdleSeconds - c.prev.HostIdleSeconds
			if totalDelta > 0 {
				usage := (1 - idleDelta/totalDelta) * 100
				if usage < 0 {
					usage = 0
				}
				if usage > 100 {
					usage = 100
				}
				sysCPUPercent = round1(usage)
			}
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

	// Goroutine 仅看瞬时值无法识别泄漏：同时记录进程启动以来的峰值，
	// 当前值贴近峰值且峰值持续抬升才是泄漏信号。
	goroutines := runtime.NumGoroutine()
	goroutinesPeak := c.snapshot.GoroutinesPeak
	if goroutines > goroutinesPeak {
		goroutinesPeak = goroutines
	}

	c.snapshot = Snapshot{
		CPUPercent:       cpuPercent,
		SystemCPUPercent: sysCPUPercent,
		Load1:            cur.Load1,
		Load5:            cur.Load5,
		Load15:           cur.Load15,
		MemAllocBytes:    mem.Alloc,
		MemSysBytes:      mem.Sys,
		Goroutines:       goroutines,
		GoroutinesPeak:   goroutinesPeak,
		GCCount:          mem.NumGC,
		IOReadBps:        ioRead,
		IOWriteBps:       ioWrite,
		NetRxUtilPercent: netRx,
		NetTxUtilPercent: netTx,
	}
	c.prev = cur
	c.prevAt = now
	c.hasPrev = true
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
	return out
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

// defaultSampler 采集当前进程的原始计数器（失败时单项降级，不影响其他字段）。
func defaultSampler() RawCounters {
	var rc RawCounters

	// 进程 CPU 时间（秒）
	if sec, ok := sampleProcCPUSeconds(); ok {
		rc.ProcCPUSeconds = sec
		rc.ProcCPUOK = true
	}

	// 宿主 CPU 时间（秒）：idle + iowait 视为空闲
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

	// 系统负载：Windows 不支持，返回 null
	if runtime.GOOS != "windows" {
		if avg, err := load.Avg(); err == nil && avg != nil {
			l1, l5, l15 := avg.Load1, avg.Load5, avg.Load15
			rc.Load1, rc.Load5, rc.Load15 = &l1, &l5, &l15
		}
	}

	// IO 吞吐：优先 cgroup/diskstats，回退 gopsutil
	if read, write, ok := sampleIOCounters(); ok {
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
		if read, write, ok := readCgroupV2IOStat(); ok {
			return read, write, true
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

// readCgroupV2IOStat 解析 cgroup v2 io.stat：每行形如 "8:0 rbytes=123 wbytes=456 rios=... wios=..."。
func readCgroupV2IOStat() (uint64, uint64, bool) {
	data, err := os.ReadFile(cgroupV2IOStatPath)
	if err != nil || len(data) == 0 {
		return 0, 0, false
	}
	var read, write uint64
	found := false
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		for _, f := range fields[1:] {
			kv := strings.SplitN(f, "=", 2)
			if len(kv) != 2 {
				continue
			}
			v, err := strconv.ParseUint(kv[1], 10, 64)
			if err != nil {
				continue
			}
			switch kv[0] {
			case "rbytes":
				read += v
				found = true
			case "wbytes":
				write += v
				found = true
			}
		}
	}
	return read, write, found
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
