package app

import (
	"sync"

	"websql/internal/ai/agent"
	"websql/internal/ai/agent/export"
	admin "websql/internal/app/admin"
	"websql/internal/app/conn"
	"websql/internal/app/dbops"
	"websql/internal/app/monitor"
	"websql/internal/app/permission"
	"websql/internal/app/sqleditor"
	"websql/internal/app/system"
	"websql/internal/audit"
	"websql/internal/config"
	"websql/internal/database"
	"websql/internal/middleware"
	"websql/internal/pkg/dbaccess"
	"websql/internal/store"
	"websql/internal/sysmetrics"

	"github.com/jmoiron/sqlx"
)

// Init 初始化应用级基础设施：注入管理库、配置导出根目录、启动后台生命周期任务与监听器。
// 依赖通过共享的 dbaccess 单例访问，不再维护半成品 Container 门面。
func Init(db *sqlx.DB) {
	cfg := config.Get()
	if cfg == nil {
		cfg = config.ReadConfig()
		config.SetActive(cfg)
	}

	// 导出根目录：集中从配置读取绝对路径，避免依赖进程 CWD。
	// 默认空值保持 ./exports（相对当前工作目录），存量部署无需迁移。
	export.SetRoot(config.ResolvePath(cfg.Export.Dir))

	// 过渡期兼容：LoadConfigFromDB 等仍读取 database.Mngtdb
	if database.Mngtdb == nil {
		database.Mngtdb = db
	}
	dbaccess.Init(db)

	// 显式生命周期：替代原各包 init() 中隐式启动的清理协程与回调注册
	store.StartCacheCleanup()
	middleware.StartRateLimitCleanup()
	admin.StartLifecycle()
	permission.StartLifecycle()
	dbops.StartLifecycle()
	monitor.StartLifecycle()
	sqleditor.StartHistoryWriter()
	agent.StartLifecycle()

	// 权限修订号对账：远程模式启动 500ms 轮询（桌面/本地模式内部自动跳过）。
	// 必须在管理库与 config 就绪后启动，否则无法判断运行时 Profile。
	admin.StartPermissionRevisionWatcher()
	// Oracle 连接版本回填：方言选择（12c 前后 FETCH/ROWNUM）依赖 db_version。
	conn.StartOracleVersionBackfill()
	registerAIConfigChangeHooks()
	registerUnifiedConfigRefresh()
	// 配置修订号对账：远程模式启动短周期轮询（本地/桌面模式内部自动跳过）。
	system.StartConfigRevisionWatcher()
}

// Close 停止后台任务并释放连接池与容器外资源。
func Close() {
	system.StopConfigRevisionWatcher()
	system.StopInstanceHeartbeat()
	sysmetrics.Stop()
	admin.StopPermissionRevisionWatcher()
	agent.ShutdownLifecycle()
	dbops.ShutdownLifecycle()
	monitor.ShutdownLifecycle()
	permission.ShutdownLifecycle()
	admin.ShutdownLifecycle()
	store.ShutdownCacheCleanup()
	middleware.ShutdownRateLimitCleanup()
	if database.Mngtdb != nil {
		database.Mngtdb.Close()
	}
	database.CloseAllConns()
}

// aiConfigHooksOnce 避免多次初始化时重复注册配置变更钩子。
var aiConfigHooksOnce sync.Once

// unifiedConfigRefreshOnce 避免多次初始化时重复注册统一刷新钩子。
var unifiedConfigRefreshOnce sync.Once

// registerUnifiedConfigRefresh 注册统一配置刷新编排（保存与多实例修订号对账共用）：
// 刷新系统配置内存快照、AI 策略缓存、灰度缓存、审计配置，并注入审计配置保存的修订号递增钩子。
// 由 bootstrap 统一编排，避免 system/audit/agent/admin 之间的循环依赖。
func registerUnifiedConfigRefresh() {
	unifiedConfigRefreshOnce.Do(func() {
		system.SetConfigRefreshHook(func() {
			admin.InvalidateAIPolicyCache()
			agent.InvalidateRolloutCache()
			audit.GetAuditService().ReloadConfig()
		})
		audit.SetConfigRevisionBumper(system.BumpConfigRevisionTx)
		audit.SetConfigSavedHook(system.RefreshLocalConfig)
	})
}

// registerAIConfigChangeHooks 在系统配置保存后失效 AI 安全相关的进程内缓存。
//
// 灰度配置与脱敏密钥均存放于 t_system_config：保存后必须立即失效，
// 否则最长会有一个刷新周期（5s）的旧配置窗口。
func registerAIConfigChangeHooks() {
	aiConfigHooksOnce.Do(func() {
		system.OnSystemConfigChanged(func(key string) {
			switch key {
			case agent.PolicyRolloutConfigKey, admin.AIPolicyEnforceKey, admin.RoleCapabilityVersionKey, "ai.deploymentSalt":
				agent.InvalidateRolloutCache()
				admin.InvalidateAIPolicyCache()
			}
		})
	})
}
