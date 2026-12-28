package monitor

import (
	"sync"
	"time"

	"websql/internal/app/system"
	"websql/internal/pkg/safego"
)

// 监控指标后台任务的生命周期控制：由 app.Init 启动、app.Close 停止。
// 远程多实例部署共享管理库时，指标采集与过期清理仅由主实例执行（system.IsPrimaryInstance），
// 避免多实例重复写入 t_monitor_metric 与并发清理。
var (
	lifecycleMu   sync.Mutex
	lifecycleStop chan struct{}
)

// StartLifecycle 启动监控指标清理与采集后台任务（幂等）。
// 启动后立即执行一次清理与采集，之后按各自周期执行。
func StartLifecycle() {
	lifecycleMu.Lock()
	if lifecycleStop != nil {
		lifecycleMu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	lifecycleStop = stopCh
	lifecycleMu.Unlock()

	// 自动清理：每 24 小时删除 collected_at 早于 30 天前的数据
	safego.GoWithName("monitor-metric-cleaner", func() {
		cleanIfPrimary()
		ticker := time.NewTicker(metricCleanInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				cleanIfPrimary()
			}
		}
	})

	// 后台采集：每 60 秒遍历所有数据库连接，采集核心指标并持久化到 t_monitor_metric
	safego.GoWithName("monitor-metric-collector", func() {
		collectIfPrimary()
		ticker := time.NewTicker(metricCollectorInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				collectIfPrimary()
			}
		}
	})
}

// ShutdownLifecycle 停止监控指标后台任务（幂等）。
// 不等待在途采集结束：单轮采集可能阻塞在慢连接上，不拖慢进程退出。
func ShutdownLifecycle() {
	lifecycleMu.Lock()
	stopCh := lifecycleStop
	lifecycleStop = nil
	lifecycleMu.Unlock()
	if stopCh != nil {
		close(stopCh)
	}
}

func cleanIfPrimary() {
	if system.IsPrimaryInstance() {
		cleanExpiredMetrics()
	}
}

func collectIfPrimary() {
	if system.IsPrimaryInstance() {
		collectAllMetrics()
	}
}
