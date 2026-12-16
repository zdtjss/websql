package admin

import (
	"context"
	"net/http"
	"sync"
	"time"

	"websql/internal/audit"
	"websql/internal/pkg/safego"
)

var (
	lifecycleMu     sync.Mutex
	lifecycleCancel context.CancelFunc
	lifecycleDone   chan struct{}
)

// StartLifecycle 启动 admin 包的后台缓存清理任务并注册静态回调（幂等）。
// 由应用启动阶段显式调用；单元测试不调用时不会产生后台 goroutine。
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

	// 注入管理员权限校验函数，打破 admin ↔ audit 循环依赖
	audit.SetAdminChecker(func(w http.ResponseWriter, r *http.Request) bool { return CheckAdminPower(w, r) })

	safego.GoWithName("admin-cache-cleanup", func() {
		defer close(done)
		authTicker := time.NewTicker(30 * time.Second)
		defer authTicker.Stop()
		tokenTicker := time.NewTicker(5 * time.Minute)
		defer tokenTicker.Stop()
		powerTicker := time.NewTicker(time.Minute)
		defer powerTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-authTicker.C:
				authCache.cleanup()
			case <-tokenTicker.C:
				tokenCache.cleanup()
			case <-powerTicker.C:
				powerCache.cleanup()
			}
		}
	})
}

// ShutdownLifecycle 停止 admin 包的后台缓存清理任务。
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
