package dbops

import (
	"context"
	"sync"
	"time"

	"websql/internal/app/conn"
	"websql/internal/pkg/safego"
)

var (
	lifecycleMu     sync.Mutex
	lifecycleCancel context.CancelFunc
	lifecycleDone   chan struct{}
)

// StartLifecycle 注册连接配置变更回调并启动元数据缓存清理任务（幂等）。
func StartLifecycle() {
	lifecycleMu.Lock()
	if lifecycleCancel != nil {
		lifecycleMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lifecycleCancel = cancel
	lifecycleDone = done
	lifecycleMu.Unlock()

	// 连接配置变更后由 conn 包回调失效元数据缓存（conn → dbops 直引会形成循环依赖）
	conn.SetMetaCacheInvalidator(InvalidateCacheByConn)

	safego.GoWithName("dbops-metacache-cleanup", func() {
		defer close(done)
		ticker := time.NewTicker(2 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tableMetaCache.cleanup()
			}
		}
	})
}

// ShutdownLifecycle 停止元数据缓存清理任务。
func ShutdownLifecycle() {
	lifecycleMu.Lock()
	cancel, done := lifecycleCancel, lifecycleDone
	lifecycleCancel, lifecycleDone = nil, nil
	lifecycleMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}
