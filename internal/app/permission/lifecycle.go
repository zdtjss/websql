package permission

import (
	"context"
	"sync"
	"time"

	"websql/internal/app/admin"
	"websql/internal/pkg/safego"
)

var (
	lifecycleMu     sync.Mutex
	lifecycleCancel context.CancelFunc
	lifecycleDone   chan struct{}
)

// StartLifecycle 注册权限变更回调并启动决策缓存清理任务（幂等）。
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

	// 注册权限变更回调：角色/权限变更时清空全部决策缓存
	admin.OnPermissionChanged(func() {
		InvalidateAllPermissionCache()
	})

	safego.GoWithName("permdecision-cache-cleanup", func() {
		defer close(done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				globalDecisionCache.cleanup()
			}
		}
	})
}

// ShutdownLifecycle 停止决策缓存清理任务。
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
