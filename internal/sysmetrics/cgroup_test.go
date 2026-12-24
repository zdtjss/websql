package sysmetrics

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建目录失败：%v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写入测试文件失败：%v", err)
	}
}

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-6
}

// TestReadCgroupV2 校验 cgroup v2 目录下 CPU 配额/用量/限流、内存工作集与 IO 统计解析。
func TestReadCgroupV2(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "cpu.stat"),
		"usage_usec 1234567\nuser_usec 1000000\nsystem_usec 234567\nnr_periods 50\nnr_throttled 7\nthrottled_usec 86000\n")
	writeTestFile(t, filepath.Join(dir, "cpu.max"), "5000 100000\n")
	writeTestFile(t, filepath.Join(dir, "memory.current"), "2147483648\n")
	writeTestFile(t, filepath.Join(dir, "memory.max"), "2147483648\n")
	writeTestFile(t, filepath.Join(dir, "memory.stat"),
		"anon 1073741824\nfile 536870912\ninactive_file 536870912\nactive_file 0\n")
	writeTestFile(t, filepath.Join(dir, "io.stat"), "8:0 rbytes=1000 wbytes=2000 rios=10 wios=20\n8:16 rbytes=300 wbytes=400 rios=1 wios=1\n")

	s := readCgroupV2(dir)
	if !s.anyOK() {
		t.Fatal("cgroup v2 采样应可用")
	}
	if !s.CPUOK || !almostEqual(s.CPUUsageSeconds, 1.234567) {
		t.Errorf("CPU 累计用量错误：ok=%v usage=%v", s.CPUOK, s.CPUUsageSeconds)
	}
	if !s.CPULimited || !almostEqual(s.CPULimitCores, 0.05) {
		t.Errorf("CPU 配额解析错误：limited=%v cores=%v", s.CPULimited, s.CPULimitCores)
	}
	if !s.ThrottledOK || s.ThrottledCount != 7 || !almostEqual(s.ThrottledMs, 86) {
		t.Errorf("CPU 限流解析错误：ok=%v count=%d ms=%v", s.ThrottledOK, s.ThrottledCount, s.ThrottledMs)
	}
	if !s.MemOK || s.MemUsedBytes != (2<<30)-(512<<20) {
		t.Errorf("内存工作集应为 current - inactive_file，实际 ok=%v used=%d", s.MemOK, s.MemUsedBytes)
	}
	if !s.MemLimited || s.MemLimitBytes != 2<<30 {
		t.Errorf("内存上限解析错误：limited=%v limit=%d", s.MemLimited, s.MemLimitBytes)
	}
	if !s.IOOK || s.IOReadBytes != 1300 || s.IOWriteBytes != 2400 {
		t.Errorf("IO 统计解析错误：ok=%v read=%d write=%d", s.IOOK, s.IOReadBytes, s.IOWriteBytes)
	}
}

// TestReadCgroupV2Unlimited 校验无配额/无内存上限时按 cpuset 核数回退且不标记 limited。
func TestReadCgroupV2Unlimited(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "cpu.stat"), "usage_usec 5000000\nnr_throttled 0\nthrottled_usec 0\n")
	writeTestFile(t, filepath.Join(dir, "cpu.max"), "max 100000\n")
	writeTestFile(t, filepath.Join(dir, "cpuset.cpus.effective"), "0-3,6-7\n")
	writeTestFile(t, filepath.Join(dir, "memory.current"), "1073741824\n")
	writeTestFile(t, filepath.Join(dir, "memory.max"), "max\n")

	s := readCgroupV2(dir)
	if s.CPULimited {
		t.Errorf("cpu.max 为 max 时不应标记配额上限")
	}
	if !almostEqual(s.CPULimitCores, 6) {
		t.Errorf("无配额时上限应取 cpuset 核数 6，实际 %v", s.CPULimitCores)
	}
	if !s.MemOK || s.MemUsedBytes != 1<<30 {
		t.Errorf("无 memory.stat 时工作集应取 memory.current，实际 used=%d", s.MemUsedBytes)
	}
	if s.MemLimited || s.MemLimitBytes != 0 {
		t.Errorf("memory.max 为 max 时不应标记内存上限，实际 limited=%v limit=%d", s.MemLimited, s.MemLimitBytes)
	}
	if s.IOOK {
		t.Errorf("无 io.stat 时 IO 应不可用")
	}
}

// TestReadCgroupV1 校验 cgroup v1 各控制器目录的 CPU/内存/IO 解析。
func TestReadCgroupV1(t *testing.T) {
	root := t.TempDir()
	cpuDir := filepath.Join(root, "cpu")
	memDir := filepath.Join(root, "memory")
	blkioDir := filepath.Join(root, "blkio")
	writeTestFile(t, filepath.Join(cpuDir, "cpuacct.usage"), "1500000000\n")
	writeTestFile(t, filepath.Join(cpuDir, "cpu.cfs_quota_us"), "1000\n")
	writeTestFile(t, filepath.Join(cpuDir, "cpu.cfs_period_us"), "100000\n")
	writeTestFile(t, filepath.Join(cpuDir, "cpu.stat"), "nr_periods 30\nnr_throttled 5\nthrottled_time 250000000\n")
	writeTestFile(t, filepath.Join(memDir, "memory.usage_in_bytes"), "1073741824\n")
	writeTestFile(t, filepath.Join(memDir, "memory.stat"), "cache 268435456\ntotal_inactive_file 268435456\n")
	writeTestFile(t, filepath.Join(memDir, "memory.limit_in_bytes"), "2147483648\n")
	writeTestFile(t, filepath.Join(blkioDir, "blkio.throttle.io_service_bytes"),
		"8:0 Read 4096\n8:0 Write 8192\n8:0 Total 12288\n")

	s := readCgroupV1(cpuDir, "", memDir, blkioDir, "")
	if !s.CPUOK || !almostEqual(s.CPUUsageSeconds, 1.5) {
		t.Errorf("v1 CPU 用量错误：ok=%v usage=%v", s.CPUOK, s.CPUUsageSeconds)
	}
	if !s.CPULimited || !almostEqual(s.CPULimitCores, 0.01) {
		t.Errorf("v1 CPU 配额错误：limited=%v cores=%v", s.CPULimited, s.CPULimitCores)
	}
	if !s.ThrottledOK || s.ThrottledCount != 5 || !almostEqual(s.ThrottledMs, 250) {
		t.Errorf("v1 限流解析错误：ok=%v count=%d ms=%v", s.ThrottledOK, s.ThrottledCount, s.ThrottledMs)
	}
	if !s.MemOK || s.MemUsedBytes != (1<<30)-(256<<20) {
		t.Errorf("v1 内存工作集错误：ok=%v used=%d", s.MemOK, s.MemUsedBytes)
	}
	if !s.MemLimited || s.MemLimitBytes != 2<<30 {
		t.Errorf("v1 内存上限错误：limited=%v limit=%d", s.MemLimited, s.MemLimitBytes)
	}
	if !s.IOOK || s.IOReadBytes != 4096 || s.IOWriteBytes != 8192 {
		t.Errorf("v1 IO 统计错误：ok=%v read=%d write=%d", s.IOOK, s.IOReadBytes, s.IOWriteBytes)
	}
}

// TestReadCgroupV1Unlimited 校验 v1 无配额（-1）与无内存上限（超大 limit_in_bytes）的处理。
func TestReadCgroupV1Unlimited(t *testing.T) {
	root := t.TempDir()
	cpuDir := filepath.Join(root, "cpu")
	memDir := filepath.Join(root, "memory")
	cpusetDir := filepath.Join(root, "cpuset")
	writeTestFile(t, filepath.Join(cpuDir, "cpuacct.usage"), "1000000000\n")
	writeTestFile(t, filepath.Join(cpuDir, "cpu.cfs_quota_us"), "-1\n")
	writeTestFile(t, filepath.Join(cpuDir, "cpu.cfs_period_us"), "100000\n")
	writeTestFile(t, filepath.Join(cpusetDir, "cpuset.effective_cpus"), "0-1\n")
	writeTestFile(t, filepath.Join(memDir, "memory.usage_in_bytes"), "104857600\n")
	writeTestFile(t, filepath.Join(memDir, "memory.limit_in_bytes"), "9223372036854771712\n")

	s := readCgroupV1(cpuDir, "", memDir, "", cpusetDir)
	if s.CPULimited {
		t.Errorf("v1 quota=-1 不应标记配额上限")
	}
	if !almostEqual(s.CPULimitCores, 2) {
		t.Errorf("v1 无配额时上限应取 cpuset 核数 2，实际 %v", s.CPULimitCores)
	}
	if s.MemLimited || s.MemLimitBytes != 0 {
		t.Errorf("v1 超大内存上限应视为未限制，实际 limited=%v limit=%d", s.MemLimited, s.MemLimitBytes)
	}
}

// TestResolveCgroupDirs 校验私有/宿主 cgroupns 与 cgroup v1 多控制器挂载下的自身 cgroup 目录解析。
func TestResolveCgroupDirs(t *testing.T) {
	v2Mount := "29 24 0:26 / /sys/fs/cgroup rw,nosuid,nodev,noexec,relatime shared:4 - cgroup2 cgroup2 rw,nsdelegate,memory_recursiveprot\n"

	v2Dir, _ := resolveCgroupDirs("0::/\n", v2Mount)
	if v2Dir != "/sys/fs/cgroup" {
		t.Errorf("v2 私有 cgroupns 目录应为 /sys/fs/cgroup，实际 %q", v2Dir)
	}

	v2Dir, _ = resolveCgroupDirs("0::/kubepods/burstable/pod1/abc\n", v2Mount)
	if v2Dir != "/sys/fs/cgroup/kubepods/burstable/pod1/abc" {
		t.Errorf("v2 host cgroupns 目录解析错误，实际 %q", v2Dir)
	}

	v1Cgroup := "12:memory:/docker/abc\n11:blkio:/docker/abc\n3:cpu,cpuacct:/docker/abc\n"
	v1Mounts := "" +
		"40 30 0:35 / /sys/fs/cgroup/memory rw,nosuid,nodev,noexec,relatime - cgroup cgroup rw,memory\n" +
		"41 30 0:36 / /sys/fs/cgroup/cpu,cpuacct rw,nosuid,nodev,noexec,relatime - cgroup cgroup rw,cpu,cpuacct\n" +
		"42 30 0:37 / /sys/fs/cgroup/blkio rw,nosuid,nodev,noexec,relatime - cgroup cgroup rw,blkio\n"
	v2Dir, v1Dirs := resolveCgroupDirs(v1Cgroup, v1Mounts)
	if v2Dir != "" {
		t.Errorf("v1 场景不应解析出 v2 目录，实际 %q", v2Dir)
	}
	if v1Dirs["memory"] != "/sys/fs/cgroup/memory/docker/abc" {
		t.Errorf("v1 memory 目录解析错误：%q", v1Dirs["memory"])
	}
	if v1Dirs["cpu"] != "/sys/fs/cgroup/cpu,cpuacct/docker/abc" || v1Dirs["cpuacct"] != "/sys/fs/cgroup/cpu,cpuacct/docker/abc" {
		t.Errorf("v1 cpu/cpuacct 目录解析错误：%q / %q", v1Dirs["cpu"], v1Dirs["cpuacct"])
	}
	if v1Dirs["blkio"] != "/sys/fs/cgroup/blkio/docker/abc" {
		t.Errorf("v1 blkio 目录解析错误：%q", v1Dirs["blkio"])
	}
}

// TestCollector_ContainerDelta 校验容器口径下 CPU 配额占用率、核数、限流、内存、IO 与网络速率差分。
func TestCollector_ContainerDelta(t *testing.T) {
	samples := []RawCounters{
		{
			Scope: ScopeContainer,
			Cgroup: cgroupSample{
				CPUOK: true, CPUUsageSeconds: 10, CPULimitCores: 0.01, CPULimited: true,
				ThrottledOK: true, ThrottledCount: 100, ThrottledMs: 1000,
				MemOK: true, MemUsedBytes: 512 << 20, MemLimitBytes: 2 << 30, MemLimited: true,
			},
			IOOK: true, IOReadBytes: 10000, IOWriteBytes: 20000,
			NetNICs: []NetNIC{{Name: "eth0", RxBytes: 1_000_000, TxBytes: 2_000_000}},
		},
		{
			Scope: ScopeContainer,
			Cgroup: cgroupSample{
				CPUOK: true, CPUUsageSeconds: 10.04, CPULimitCores: 0.01, CPULimited: true,
				ThrottledOK: true, ThrottledCount: 112, ThrottledMs: 1086,
				MemOK: true, MemUsedBytes: 1 << 30, MemLimitBytes: 2 << 30, MemLimited: true,
			},
			IOOK: true, IOReadBytes: 10000 + 51200, IOWriteBytes: 20000 + 102400,
			NetNICs: []NetNIC{{Name: "eth0", RxBytes: 1_000_000 + 5_000_000, TxBytes: 2_000_000 + 12_500_000}},
		},
		{
			Scope: ScopeContainer,
			Cgroup: cgroupSample{
				CPUOK: true, CPUUsageSeconds: 10.14, CPULimitCores: 0.01, CPULimited: true,
				ThrottledOK: true, ThrottledCount: 112, ThrottledMs: 1086,
				MemOK: true, MemUsedBytes: 1 << 30, MemLimitBytes: 2 << 30, MemLimited: true,
			},
			IOOK: true, IOReadBytes: 10000 + 51200, IOWriteBytes: 20000 + 102400,
			NetNICs: []NetNIC{{Name: "eth0", RxBytes: 1_000_000 + 5_000_000, TxBytes: 2_000_000 + 12_500_000}},
		},
	}
	idx := 0
	c := NewWithOptions(func() RawCounters {
		v := samples[idx]
		if idx < len(samples)-1 {
			idx++
		}
		return v
	}, time.Second)

	t0 := time.Now()
	c.collectAt(t0)
	first := c.Snapshot()
	if first.Scope != ScopeContainer {
		t.Fatalf("Scope 应为 container，实际 %q", first.Scope)
	}
	if first.SystemCPUPercent != 0 || first.CPUUsageCores != 0 || first.CPUThrottledCount != 0 {
		t.Errorf("首次采样容器 CPU/限流应为 0，实际 pct=%v cores=%v throttled=%d",
			first.SystemCPUPercent, first.CPUUsageCores, first.CPUThrottledCount)
	}
	if first.NetRxBps == nil || *first.NetRxBps != 0 || first.NetTxBps == nil || *first.NetTxBps != 0 {
		t.Errorf("首次采样网络速率应为 0，实际收=%v 发=%v", first.NetRxBps, first.NetTxBps)
	}
	if first.NetRxUtilPercent != nil || first.NetTxUtilPercent != nil {
		t.Errorf("虚拟网卡无速率时带宽利用率应为 null，实际收=%v 发=%v", first.NetRxUtilPercent, first.NetTxUtilPercent)
	}

	// 5 秒后：CPU 用量增量 0.04s → 0.008 核，占 0.01 配额 80%；限流 +12 次 / +86ms
	c.collectAt(t0.Add(5 * time.Second))
	second := c.Snapshot()
	if !almostEqual(second.CPUUsageCores, 0.008) {
		t.Errorf("容器实际核数应为 0.008，实际 %v", second.CPUUsageCores)
	}
	if second.SystemCPUPercent != 80 {
		t.Errorf("容器配额占用率应为 80，实际 %v", second.SystemCPUPercent)
	}
	if !almostEqual(second.CPULimitCores, 0.01) || !second.CPULimited {
		t.Errorf("CPU 上限元信息错误：cores=%v limited=%v", second.CPULimitCores, second.CPULimited)
	}
	if second.CPUThrottledCount != 12 || !almostEqual(second.CPUThrottledMs, 86) {
		t.Errorf("限流增量错误：次数=%d 时长=%v", second.CPUThrottledCount, second.CPUThrottledMs)
	}
	if second.SystemMemUsedBytes == nil || *second.SystemMemUsedBytes != 1<<30 ||
		second.SystemMemTotalBytes == nil || *second.SystemMemTotalBytes != 2<<30 || !second.MemLimited {
		t.Errorf("容器内存应为工作集/上限 1GiB/2GiB 且标记上限，实际 used=%v total=%v limited=%v",
			second.SystemMemUsedBytes, second.SystemMemTotalBytes, second.MemLimited)
	}
	if second.IOReadBps == nil || *second.IOReadBps != 10240 || second.IOWriteBps == nil || *second.IOWriteBps != 20480 {
		t.Errorf("容器 IO 吞吐错误：读=%v 写=%v", second.IOReadBps, second.IOWriteBps)
	}
	if second.NetRxBps == nil || *second.NetRxBps != 1_000_000 || second.NetTxBps == nil || *second.NetTxBps != 2_500_000 {
		t.Errorf("网络速率错误：收=%v 发=%v", second.NetRxBps, second.NetTxBps)
	}

	// 第三段：CPU 增量 0.1s/5s = 0.02 核，超出 0.01 配额，占用率应封顶 100%
	c.collectAt(t0.Add(10 * time.Second))
	third := c.Snapshot()
	if third.SystemCPUPercent != 100 {
		t.Errorf("超出配额时应封顶 100%%，实际 %v", third.SystemCPUPercent)
	}
	if third.CPUThrottledCount != 0 || third.CPUThrottledMs != 0 {
		t.Errorf("无新增限流时应为 0，实际 %d/%v", third.CPUThrottledCount, third.CPUThrottledMs)
	}
}

// TestCollector_ContainerMemUnlimitedFallback 校验容器无内存上限时总量回退宿主物理内存。
func TestCollector_ContainerMemUnlimitedFallback(t *testing.T) {
	c := NewWithOptions(func() RawCounters {
		return RawCounters{
			Scope: ScopeContainer,
			Cgroup: cgroupSample{
				MemOK: true, MemUsedBytes: 500 << 20, MemLimitBytes: 0, MemLimited: false,
			},
			HostMemUsedBytes:  8 << 30,
			HostMemTotalBytes: 16 << 30,
			HostMemOK:         true,
		}
	}, time.Second)

	c.collectAt(time.Now())
	snap := c.Snapshot()
	if snap.MemLimited {
		t.Errorf("无内存上限时不应标记 MemLimited")
	}
	if snap.SystemMemUsedBytes == nil || *snap.SystemMemUsedBytes != 500<<20 {
		t.Errorf("内存已用应为容器工作集 500MiB，实际 %v", snap.SystemMemUsedBytes)
	}
	if snap.SystemMemTotalBytes == nil || *snap.SystemMemTotalBytes != 16<<30 {
		t.Errorf("无上限时内存总量应回退宿主 16GiB，实际 %v", snap.SystemMemTotalBytes)
	}
}

// TestCollector_HostScopeDefault 校验空 Scope 按宿主口径处理并输出 scope=host。
func TestCollector_HostScopeDefault(t *testing.T) {
	c := NewWithOptions(func() RawCounters {
		return RawCounters{
			HostIdleSeconds:   100,
			HostTotalSeconds:  200,
			HostCPUOK:         true,
			HostMemUsedBytes:  6 << 30,
			HostMemTotalBytes: 16 << 30,
			HostMemOK:         true,
		}
	}, time.Second)
	t0 := time.Now()
	c.collectAt(t0)
	c.collectAt(t0.Add(5 * time.Second))
	snap := c.Snapshot()
	if snap.Scope != ScopeHost {
		t.Errorf("空 Scope 应输出 host，实际 %q", snap.Scope)
	}
	if snap.CPUUsageCores != 0 || snap.CPULimitCores != 0 || snap.CPULimited {
		t.Errorf("宿主模式不应带容器 CPU 字段：%+v", snap)
	}
}
