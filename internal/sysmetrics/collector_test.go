package sysmetrics

import (
	"sync"
	"testing"
	"time"
)

func floatPtr(v float64) *float64 { return &v }

// TestCollector_FirstSampleAndDelta 首次采样速率返回 0，第二次按差值计算 CPU/IO 吞吐与网络带宽利用率。
func TestCollector_FirstSampleAndDelta(t *testing.T) {
	samples := []RawCounters{
		{
			ProcCPUSeconds:    2.0,
			ProcCPUOK:         true,
			HostIdleSeconds:   100,
			HostTotalSeconds:  200,
			HostCPUOK:         true,
			HostMemUsedBytes:  6 << 30,
			HostMemTotalBytes: 16 << 30,
			HostMemOK:         true,
			IOReadBytes:       10000,
			IOWriteBytes:      20000,
			IOOK:              true,
			NetNICs:           []NetNIC{{Name: "eth0", RxBytes: 1_000_000, TxBytes: 2_000_000, SpeedBps: 1_000_000_000}},
			Load1:             floatPtr(0.42),
			Load5:             floatPtr(0.35),
			Load15:            floatPtr(0.30),
		},
		{
			ProcCPUSeconds:   3.0,
			ProcCPUOK:        true,
			HostIdleSeconds:  104,
			HostTotalSeconds: 205,
			HostCPUOK:        true,
			IOReadBytes:      10000 + 51200,
			IOWriteBytes:     20000 + 102400,
			IOOK:             true,
			NetNICs:          []NetNIC{{Name: "eth0", RxBytes: 1_000_000 + 5_000_000, TxBytes: 2_000_000 + 12_500_000, SpeedBps: 1_000_000_000}},
			Load1:            floatPtr(0.50),
			Load5:            floatPtr(0.40),
			Load15:           floatPtr(0.33),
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
	if first.CPUPercent != 0 || first.SystemCPUPercent != 0 {
		t.Fatalf("首次采样 CPU 应为 0，实际进程=%v 宿主=%v", first.CPUPercent, first.SystemCPUPercent)
	}
	if first.IOReadBps == nil || first.IOWriteBps == nil || *first.IOReadBps != 0 || *first.IOWriteBps != 0 {
		t.Fatalf("首次采样 IO 应为 0，实际读=%v 写=%v", first.IOReadBps, first.IOWriteBps)
	}
	if first.NetRxUtilPercent == nil || first.NetTxUtilPercent == nil ||
		*first.NetRxUtilPercent != 0 || *first.NetTxUtilPercent != 0 {
		t.Fatalf("首次采样网络利用率应为 0，实际收=%v 发=%v", first.NetRxUtilPercent, first.NetTxUtilPercent)
	}
	if first.Load1 == nil || *first.Load1 != 0.42 {
		t.Fatalf("load1 应透传采样值，实际 %v", first.Load1)
	}
	if first.Goroutines <= 0 || first.MemSysBytes == 0 {
		t.Fatalf("运行时指标应被采集：goroutines=%d memSys=%d", first.Goroutines, first.MemSysBytes)
	}
	if first.SystemMemUsedBytes == nil || *first.SystemMemUsedBytes != 6<<30 ||
		first.SystemMemTotalBytes == nil || *first.SystemMemTotalBytes != 16<<30 {
		t.Fatalf("宿主内存应透传采样值，实际已用=%v 总量=%v", first.SystemMemUsedBytes, first.SystemMemTotalBytes)
	}

	// 5 秒后：进程 CPU 增量 1s → 20%；宿主空闲增量 4/5 → 使用率 20%；读 51200/5=10240；写 102400/5=20480
	c.collectAt(t0.Add(5 * time.Second))
	second := c.Snapshot()
	if second.CPUPercent != 20 {
		t.Fatalf("进程 CPU%% 应为 20，实际 %v", second.CPUPercent)
	}
	if second.SystemCPUPercent != 20 {
		t.Fatalf("宿主 CPU%% 应为 20，实际 %v", second.SystemCPUPercent)
	}
	if second.IOReadBps == nil || *second.IOReadBps != 10240 {
		t.Fatalf("IO 读吞吐应为 10240，实际 %v", second.IOReadBps)
	}
	if second.IOWriteBps == nil || *second.IOWriteBps != 20480 {
		t.Fatalf("IO 写吞吐应为 20480，实际 %v", second.IOWriteBps)
	}
	// 收 5MB*8/5s=8Mbps → 1Gbps 的 0.8%；发 12.5MB*8/5s=20Mbps → 2%
	if second.NetRxUtilPercent == nil || *second.NetRxUtilPercent != 0.8 {
		t.Fatalf("网络接收利用率应为 0.8，实际 %v", second.NetRxUtilPercent)
	}
	if second.NetTxUtilPercent == nil || *second.NetTxUtilPercent != 2 {
		t.Fatalf("网络发送利用率应为 2，实际 %v", second.NetTxUtilPercent)
	}
}

// TestCollector_NetUtilizationMultiNIC 校验多网卡取各方向负载最高值、忽略未知速率网卡并封顶 100%。
func TestCollector_NetUtilizationMultiNIC(t *testing.T) {
	prev := []NetNIC{
		{Name: "eth0", SpeedBps: 1_000_000_000},
		{Name: "eth1", SpeedBps: 100_000_000},
		{Name: "veth0", SpeedBps: 0},
	}
	cur := []NetNIC{
		// 5s 接收 6.25MB → 10Mbps → 1Gbps 的 1%
		{Name: "eth0", RxBytes: 6_250_000, TxBytes: 500, SpeedBps: 1_000_000_000},
		// 5s 发送 6.25MB → 10Mbps → 100Mbps 的 10%，发送方向应取该值
		{Name: "eth1", RxBytes: 0, TxBytes: 6_250_000, SpeedBps: 100_000_000},
		// 速率未知，即使流量巨大也不参与计算
		{Name: "veth0", RxBytes: 1_000_000_000, TxBytes: 1_000_000_000, SpeedBps: 0},
	}
	rx, tx, ok := netUtilization(prev, cur, 5)
	if !ok || rx != 1 || tx != 10 {
		t.Fatalf("多网卡利用率应为收 1%% / 发 10%%，实际 ok=%v 收=%v 发=%v", ok, rx, tx)
	}

	// 超过链路速率时封顶 100%
	rx, tx, ok = netUtilization(
		[]NetNIC{{Name: "eth0", SpeedBps: 1_000_000_000}},
		[]NetNIC{{Name: "eth0", RxBytes: 10_000_000_000, TxBytes: 10_000_000_000, SpeedBps: 1_000_000_000}},
		1,
	)
	if !ok || rx != 100 || tx != 100 {
		t.Fatalf("超限利用率应封顶 100%%，实际 ok=%v 收=%v 发=%v", ok, rx, tx)
	}

	// 无匹配网卡时不可计算
	if _, _, ok := netUtilization(prev, []NetNIC{{Name: "eth9", SpeedBps: 1_000_000_000}}, 5); ok {
		t.Fatalf("无匹配网卡时不应返回有效利用率")
	}
}

// TestCollector_UnsupportedPlatformReturnsNull 平台不支持时对应指标返回 null，不影响其他字段。
func TestCollector_UnsupportedPlatformReturnsNull(t *testing.T) {
	c := NewWithOptions(func() RawCounters {
		return RawCounters{ProcCPUOK: false, HostCPUOK: false, IOOK: false}
	}, time.Second)

	t0 := time.Now()
	c.collectAt(t0)
	c.collectAt(t0.Add(time.Second))
	snap := c.Snapshot()

	if snap.IOReadBps != nil || snap.IOWriteBps != nil {
		t.Fatalf("IO 不支持时应返回 null，实际读=%v 写=%v", snap.IOReadBps, snap.IOWriteBps)
	}
	if snap.NetRxUtilPercent != nil || snap.NetTxUtilPercent != nil {
		t.Fatalf("网卡速率不支持时应返回 null，实际收=%v 发=%v", snap.NetRxUtilPercent, snap.NetTxUtilPercent)
	}
	if snap.Load1 != nil || snap.Load5 != nil || snap.Load15 != nil {
		t.Fatalf("负载不支持时应返回 null，实际 %v/%v/%v", snap.Load1, snap.Load5, snap.Load15)
	}
	if snap.CPUPercent != 0 || snap.SystemCPUPercent != 0 {
		t.Fatalf("CPU 不支持时应为 0，实际 %v/%v", snap.CPUPercent, snap.SystemCPUPercent)
	}
	if snap.Goroutines <= 0 {
		t.Fatalf("运行时指标仍应可用，goroutines=%d", snap.Goroutines)
	}
	if snap.SystemMemUsedBytes != nil || snap.SystemMemTotalBytes != nil {
		t.Fatalf("宿主内存不支持时应返回 null，实际已用=%v 总量=%v", snap.SystemMemUsedBytes, snap.SystemMemTotalBytes)
	}
}

// TestCachedHostMemTotal 校验宿主物理内存总量仅首次采集生效，后续采样值不覆盖缓存。
func TestCachedHostMemTotal(t *testing.T) {
	reset := func() {
		hostMemTotalMu.Lock()
		hostMemTotalValue = 0
		hostMemTotalMu.Unlock()
	}
	reset()
	t.Cleanup(reset)

	if got := cachedHostMemTotal(16 << 30); got != 16<<30 {
		t.Fatalf("首次应缓存传入总量，实际 %d", got)
	}
	if got := cachedHostMemTotal(32 << 30); got != 16<<30 {
		t.Fatalf("后续应复用首次缓存总量，实际 %d", got)
	}
	if got := cachedHostMemTotal(0); got != 16<<30 {
		t.Fatalf("传入 0 不应覆盖缓存，实际 %d", got)
	}
}

// TestCollector_GoroutinePeak 校验 Goroutine 峰值只增不减，瞬时值回落时仍保留历史峰值。
func TestCollector_GoroutinePeak(t *testing.T) {
	c := NewWithOptions(func() RawCounters { return RawCounters{} }, time.Second)

	t0 := time.Now()
	c.collectAt(t0)
	first := c.Snapshot()
	if first.Goroutines <= 0 || first.GoroutinesPeak != first.Goroutines {
		t.Fatalf("首次采样峰值应等于当前值：当前=%d 峰值=%d", first.Goroutines, first.GoroutinesPeak)
	}

	// 阻塞一批 goroutine 抬高采样时刻的瞬时数量
	block := make(chan struct{})
	var wg sync.WaitGroup
	const extra = 64
	wg.Add(extra)
	for i := 0; i < extra; i++ {
		go func() {
			defer wg.Done()
			<-block
		}()
	}
	c.collectAt(t0.Add(time.Second))
	high := c.Snapshot()
	if high.GoroutinesPeak < high.Goroutines || high.GoroutinesPeak < first.Goroutines {
		t.Fatalf("峰值不应低于当前值：当前=%d 峰值=%d", high.Goroutines, high.GoroutinesPeak)
	}

	close(block)
	wg.Wait()
	c.collectAt(t0.Add(2 * time.Second))
	last := c.Snapshot()
	if last.GoroutinesPeak < high.GoroutinesPeak {
		t.Fatalf("峰值不应回落：之前=%d 之后=%d", high.GoroutinesPeak, last.GoroutinesPeak)
	}
	if last.Goroutines > last.GoroutinesPeak {
		t.Fatalf("当前值不应大于峰值：当前=%d 峰值=%d", last.Goroutines, last.GoroutinesPeak)
	}
}

// TestCollector_ConcurrentReadWrite 并发采集与读取安全（配合 -race 验证）。
func TestCollector_ConcurrentReadWrite(t *testing.T) {
	c := NewWithOptions(func() RawCounters {
		return RawCounters{
			ProcCPUSeconds:   1,
			ProcCPUOK:        true,
			HostIdleSeconds:  2,
			HostTotalSeconds: 4,
			HostCPUOK:        true,
			IOReadBytes:      100,
			IOWriteBytes:     200,
			IOOK:             true,
			Load1:            floatPtr(0.1),
		}
	}, time.Second)

	base := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				c.collectAt(base.Add(time.Duration(n*50+j) * time.Millisecond))
			}
		}(i)
	}
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				s := c.Snapshot()
				_ = s
			}
		}()
	}
	wg.Wait()
}
