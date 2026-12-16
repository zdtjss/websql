package agent

import (
	"log"
	"sync"

	"websql/internal/ai/agent/guard"
	admin "websql/internal/app/admin"
)

var lifecycleOnce sync.Once

// StartLifecycle 注册 agent 依赖的全局变更回调（幂等）。
// 由应用启动阶段显式调用，不再在 init() 中隐式注册。
func StartLifecycle() {
	lifecycleOnce.Do(func() {
		// 注册权限变更回调。
		//
		// 不再全量清空 SQLAgent / PermissionAgent 缓存：
		//   - SQLAgent 缓存 key 已包含 ScopeDigest（含权限修订号），权限变化后的新请求
		//     自然命中新 key，旧实例在 TTL 内不会被复用；
		//   - PermissionAgent 的权限视图由工具实时查询（get_user_permissions），
		//     不在实例内烘焙权限快照。
		// 全量重建会让一次角色变更触发所有在线用户重新建 Agent，形成风暴。
		admin.OnPermissionChanged(func() {
			globalPermDecisionCache.Clear()
		})

		// 规则变更后立即刷新本地快照：脱敏规则失效窗口直接影响数据出域方式，
		// 不能等待 Get() 的周期刷新（默认 5s）。
		admin.OnMaskRulesChanged(func() {
			if err := guard.GetMaskerProvider().Refresh(); err != nil {
				log.Printf("[Masker] 规则变更后刷新失败（保留上一已验证快照） - err=%v", err)
			}
		})
	})
}

// ShutdownLifecycle 停止 agent 包的后台清理任务。
func ShutdownLifecycle() {
	GetPermissionAgentCache().Close()
}
