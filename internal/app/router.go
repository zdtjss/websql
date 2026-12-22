package app

import (
	"compress/gzip"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"websql/internal/ai"
	"websql/internal/ai/agent"
	"websql/internal/ai/agent/export"
	"websql/internal/ai/agent/guard"
	admin "websql/internal/app/admin"
	"websql/internal/app/backup"
	"websql/internal/app/configexport"
	"websql/internal/app/conn"
	"websql/internal/app/datadict"
	syncdb "websql/internal/app/datasync"
	"websql/internal/app/dbadmin"
	"websql/internal/app/dbops"
	"websql/internal/app/ddl"
	"websql/internal/app/modeler"
	"websql/internal/app/monitor"
	"websql/internal/app/permission"
	"websql/internal/app/search"
	"websql/internal/app/snippet"
	"websql/internal/app/sqleditor"
	"websql/internal/app/sqlopt"
	"websql/internal/app/storage"
	"websql/internal/app/system"
	tree "websql/internal/app/treehandler"
	"websql/internal/audit"
	"websql/internal/config"
	"websql/internal/middleware"
	"websql/internal/pkg/appctx"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/jsonutil"
	"websql/internal/pkg/response"
	"websql/internal/pkg/safego"
	"websql/internal/version"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
)

// exportDownloadContentTypes 导出文件下载白名单（包级只读，避免每次请求构造 map）。
var exportDownloadContentTypes = map[string]string{
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".html": "text/html; charset=utf-8",
	".htm":  "text/html; charset=utf-8",
	".pdf":  "application/pdf",
	".csv":  "text/csv; charset=utf-8",
	".md":   "text/markdown; charset=utf-8",
	".txt":  "text/plain; charset=utf-8",
	".xml":  "application/xml; charset=utf-8",
	".json": "application/json; charset=utf-8",
	".zip":  "application/zip",
	".svg":  "image/svg+xml",
}

// embeddedAssetsFS 非空时，/assets/* 和 SPA index.html 从此嵌入式文件系统服务，
// 否则回退到磁盘 ./static/ 目录。由桌面版入口通过 SetEmbeddedAssets 设置。
var (
	embeddedAssetsFS  http.FileSystem
	embeddedIndexHTML []byte
)

// SetEmbeddedAssets 配置嵌入式前端资源，供桌面版打包使用。
// assetsFS 应指向 static/assets 子目录，indexHTML 为 index.html 内容。
func SetEmbeddedAssets(assetsFS http.FileSystem, indexHTML []byte) {
	embeddedAssetsFS = assetsFS
	embeddedIndexHTML = indexHTML
}

func MainRegister(r chi.Router) {

	localMode := config.IsLocalMode()

	// chi 要求所有 Use 必须在同一 mux 注册路由之前完成。
	r.Use(clientIPMiddleware())
	r.Use(accessLogMiddleware())
	r.Use(middleware.CustomRecovery())
	if !localMode {
		r.Use(compressionMiddleware())
		r.Use(middleware.LoginRateLimitMiddleware())
		r.Use(middleware.APIRateLimitMiddleware())
	}
	r.Use(middleware.AuthMiddleware())
	r.Use(ContextMiddleware())
	r.Use(middleware.HostCheck())
	r.Use(middleware.CORSMiddleware())

	// 迁移期与现状对齐：Gin 未开启 HandleMethodNotAllowed 时，方法不匹配也走 NoRoute → SPA 回退
	r.NotFound(spaFallback)
	r.MethodNotAllowed(spaFallback)

	r.Route("/api", func(r chi.Router) {
		r.Get("/listTable", dbops.ListTableFat)
		r.Get("/exportXlsx", sqleditor.ExportXlsx)
		r.Post("/exportXlsxBySql", sqleditor.ExportXlsxBySql)
		// 文本格式（CSV/JSON/SQL）服务端流式导出：边读边写，不在内存里攒全量结果
		r.Post("/exportText", sqleditor.ExportText)
		r.Post("/importXlsx", sqleditor.ImportXlsx)
		r.Post("/execSQL", sqleditor.ExecSQL)
		// 按 requestId 终止正在执行的 SQL（服务端取消，释放数据库连接）
		r.Post("/sql/cancel", sqleditor.CancelHandler)
		// 结果集分页查询（列式返回，供前端「继续加载」）
		r.Post("/query/page", sqleditor.PageQuery)

		r.Post("/saveConn", conn.SaveConn)
		r.Post("/testDbConn", conn.TestDbConn)
		r.Post("/delConn", conn.DelConn)
		r.Get("/connBaseTree", permission.ConnBaseTree)
		r.Get("/listConn2", conn.ListConn2)
		r.Get("/listUserConn", conn.ListUserConn)
		r.Get("/listUserConnSchemasStream", tree.ListUserConnSchemasStream)
		// 只读连接：查询状态 / 临时解锁写入
		r.Get("/conn/readonly/state", conn.ReadOnlyStateHandler)
		r.Post("/conn/readonly/unlock", conn.UnlockWriteHandler)
		r.Get("/userPermissions", admin.UserPermissions)
		// 当前用户对指定表的有效访问级别（仅用于经典视图的列级权限提示）
		r.Get("/tableAccess", permission.GetTableAccess)
		r.Get("/listTableNames", tree.ListTableNames)
		r.Get("/showTree", tree.ShowTree)

		r.Post("/listTableColumns", tree.ListTableColumns)
		r.Post("/tableOptions", dbops.TableOptions)
		r.Post("/tableStatistics", dbops.TableStatistics)
		r.Post("/listIndexes", dbops.ListIndexes)

		// 数据库对象管理 - 列出对象 / 获取对象 DDL（视图、存储过程、函数、触发器、事件、表）
		r.Get("/db/objects", dbops.ListObjects)
		r.Get("/db/object/ddl", dbops.GetObjectDDL)

		// 表结构变更：先生成计划预览（/ddl/plan），确认后按计划执行（/ddl/apply）。
		// 旧 /execSQL 保持不变，前端可灰度切回。
		r.Post("/ddl/plan", ddl.PlanHandler)
		r.Post("/ddl/apply", ddl.ApplyHandler)

		// 数据库用户与库管理（仅 MySQL/MariaDB/Oracle；本地/桌面模式无限制，非本地仅管理员）
		r.Get("/db/admin/users", dbadmin.ListDbUsers)
		r.Post("/db/admin/user/save", dbadmin.SaveDbUser)
		r.Post("/db/admin/user/drop", dbadmin.DropDbUser)
		r.Get("/db/admin/schemas", dbadmin.ListAdminSchemas)
		r.Post("/db/admin/schema/create", dbadmin.CreateSchema)
		r.Post("/db/admin/schema/drop", dbadmin.DropSchema)
		r.Get("/db/admin/user/privileges", dbadmin.ListUserPrivileges)
		r.Post("/db/admin/user/privilege/grant", dbadmin.GrantPrivilege)
		r.Post("/db/admin/user/privilege/revoke", dbadmin.RevokePrivilege)

		r.Post("/saveTree", permission.SaveTree)
		r.Get("/listDirTree", permission.ListDirTree)
		r.Post("/delTreeNode", permission.DelTreeNode)
		// 拖动连接节点调整所属目录（只改 t_conn.parent_id，不建链校验）
		r.Post("/saveConnParent", permission.SaveConnParent)

		r.Post("/login", admin.Login)
		r.Post("/logout", admin.Logout)

		r.Post("/saveRole", admin.SaveRole)
		r.Post("/delRole", admin.DelRole)
		r.Get("/roleCapability", admin.GetRoleCapability)
		r.Get("/permissionTree", admin.GetPermissionTree)
		r.Get("/canUseClassicView", admin.CanUseClassicView)
		r.Get("/canModifyData", admin.CanModifyData)

		// 管理面读接口统一守卫：路由组级检查，避免新增接口漏挂 CheckAdminPower。
		r.Group(func(r chi.Router) {
			r.Use(requireAdmin)
			r.Get("/roleList", admin.RoleList)
			r.Get("/roleBaseList", admin.RoleBaseList)
			r.Get("/findUserByRole", admin.FindUserByRole)
			r.Get("/findUser", admin.FindUser)
			r.Get("/userEffectivePermissions", admin.GetUserEffectivePermissions)
			// 管理驾驶舱概览与运行趋势历史接口（仅管理员；本地模式放行）
			r.Get("/admin/overview", system.GetAdminOverviewHandler)
			r.Get("/admin/overview/history", system.GetAdminOverviewHistoryHandler)
		})

		r.Get("/promptList", admin.PromptList)
		r.Get("/promptListByRole", admin.PromptListByRole)
		r.Get("/promptDetail", admin.PromptDetail)
		r.Post("/savePrompt", admin.SavePrompt)
		r.Post("/delPrompt", admin.DelPrompt)

		r.Get("/findUserBase", admin.FindUserBase)
		r.Post("/saveUser", admin.SaveUser)
		r.Post("/resetUserPassword", admin.ResetUserPassword)
		r.Post("/delUser", admin.DelUser)

		r.Post("/saveUserBio", admin.SaveUserBio)
		r.Post("/changePassword", admin.ChangePassword)

		r.Get("/listBackupData", admin.ListBackupData)
		r.Get("/showBackupData", admin.ShowBackupData)

		// 系统配置接口
		// 公开配置仅返回 defaultHomepage；其余读写接口均要求管理员权限（本地模式放行）。
		// 兼容期保留各旧配置接口（标记废弃），新设置页统一使用 /system/config/all/get|save 与模型接口。
		r.Get("/system/config/public", system.GetPublicConfigHandler)
		r.Get("/system/config/list", system.GetSystemConfig)
		r.Post("/system/config/save", system.SaveSystemConfigHandler)
		r.Get("/system/config/all/get", system.GetAllSystemConfigHandler)
		r.Post("/system/config/all/save", system.SaveAllSystemConfigHandler)
		r.Get("/system/config/ai/get", system.GetAIConfigHandler)
		r.Post("/system/config/ai/save", system.SaveAIConfigHandler)
		r.Get("/system/config/outterUser/get", system.GetOutterUserHandler)
		r.Post("/system/config/outterUser/save", system.SaveOutterUserHandler)
		r.Post("/system/config/outterUser/test", system.TestOutterUserHandler)
		r.Get("/system/config/allowedIP/get", system.GetAllowedIPHandler)
		r.Post("/system/config/allowedIP/save", system.SaveAllowedIPHandler)
		r.Get("/system/config/ai/models", system.GetAIModelListHandler)
		r.Post("/system/config/ai/model/save", system.SaveAIModelHandler)
		r.Post("/system/config/ai/model/delete", system.DeleteAIModelHandler)
		r.Post("/system/config/ai/model/select", system.SelectAIModelHandler)

		// 用户配置导出：导出系统设置、提示词、目录、连接、审计配置、收藏为 SQL 文件（管理员）
		r.Get("/system/config/export", configexport.ExportUserConfig)

		r.Post("/ai/config/save", ai.HandleSaveConfig)
		r.Get("/ai/config/get", ai.HandleGetConfig)
		r.Post("/ai/config/test", ai.HandleTestConfig)

		// Eino 智能体路由（v2）
		agentHandler, err := agent.NewHandler()
		if err != nil {
			log.Printf("创建 AI Agent Handler 失败: %v，AI 功能将不可用", err)
		} else {
			r.Post("/ai/agent/chatStream", agentHandler.ChatStream)
			// 技能执行排队：用户选择「改用 Go 原生导出」
			r.Post("/ai/agent/queue/degrade", agentHandler.HandleSkillDegrade)
			// 文件上传（新链路：仅校验 + 存储，不解析内容）
			r.Post("/ai/agent/uploadFile", agent.HandleUploadFile)
			r.Post("/ai/agent/uploadFile/delete", agent.HandleDeleteUploadFile)
			r.Get("/ai/agent/uploadFile/content", agent.HandleUploadFileContent)
			r.Get("/ai/agent/fileSupport", agent.HandleFileSupport)
			// legacy 上传接口（deprecated，保留旧契约供未升级前端使用）
			r.Post("/ai/agent/uploadExcel", agent.HandleUploadExcel)
			r.Post("/ai/agent/preMatchColumns", agent.HandlePreMatchColumns)
			r.Get("/ai/agent/sessions", agentHandler.HandleGetSessions)
			r.Get("/ai/agent/session", agentHandler.HandleGetSession)
			r.Post("/ai/agent/session/delete", agentHandler.HandleDeleteSession)
			// 从当前会话对话中提取可复用提示词（前端预览确认后保存为「我的提示词」）
			r.Post("/ai/agent/prompt/extract", agentHandler.HandleExtractPrompt)
			// 安全指标快照：仅聚合计数，不含用户/连接/表/列/会话标识
			r.Get("/ai/securityMetrics", guard.GetAISecurityMetrics)
		}
		// 导出文件下载：路径为 /exports/users/<用户段>/<YYYYMMDD>/<文件名>（旧扁平文件仍按 /exports/<文件名> 可达）
		r.Get("/exports/*", handleExportDownload)

		// 审计日志 API
		r.Get("/audit/logs", audit.HandleGetAuditLogs)
		r.Get("/audit/stats", audit.HandleGetAuditStats)
		r.Get("/audit/config/get", audit.HandleGetAuditConfig)
		r.Post("/audit/config/save", audit.HandleSaveAuditConfig)

		// 数据同步与结构同步
		r.Post("/sync/compareSchema", syncdb.CompareSchema)
		r.Post("/sync/compareData", syncdb.CompareData)
		r.Post("/sync/compareDataChunked", syncdb.CompareDataChunked)
		r.Post("/sync/applySchemaDiff", syncdb.ApplySchemaDiff)
		r.Post("/sync/applyDataSync", syncdb.ApplyDataSync)
		r.Post("/sync/generateSyncSQL", syncdb.GenerateSyncSQL)
		r.Get("/sync/targets", syncdb.GetSyncTargets)
		// 数据同步增强：Dry-Run 试运行、回滚、报告导出
		r.Post("/sync/dryRun", syncdb.DryRunSync)
		r.Get("/sync/rollbackLog", syncdb.GetRollbackLog)
		r.Post("/sync/rollback", syncdb.RollbackSync)
		r.Post("/sync/exportReport", syncdb.ExportSyncReport)

		// 数据建模与ER图
		r.Post("/modeler/reverse", modeler.ReverseEngineer)
		r.Post("/modeler/forward", modeler.ForwardEngineer)
		r.Post("/modeler/export", modeler.ExportModel)
		// ER 图统一元数据接口：方言适配 + 表级权限过滤 + 批量取数（前端不再拼接 SQL）
		r.Post("/er/schema", modeler.ERSchemaHandler)
		// ER 关系 AI 推断：根据表结构（命名/注释/字段）推断表关系，不持久化
		r.Post("/er/analyzeRelations", modeler.AnalyzeRelationsHandler)

		// 备份恢复体系
		r.Post("/backup/create", backup.CreateBackup)
		r.Get("/backup/progress", backup.GetBackupProgress)
		r.Get("/backup/list", backup.ListBackups)
		r.Post("/backup/restore", backup.RestoreBackup)
		r.Post("/backup/delete", backup.DeleteBackup)
		r.Get("/backup/tables", backup.GetBackupTables)
		r.Get("/backup/download", backup.DownloadBackup)

		// 数据字典
		r.Post("/datadict/generate", datadict.GenerateDict)
		r.Post("/datadict/export/html", datadict.ExportDictHTML)
		r.Post("/datadict/export/pdf", datadict.ExportDictPDF)
		r.Get("/datadict/tables", datadict.GetDictTables)

		// SQL编辑器增强 - AI优化建议
		r.Post("/sqlopt/explain", sqlopt.ExplainSQL)
		r.Post("/sqlopt/optimize", sqlopt.OptimizeSQLStream)

		// 监控面板增强
		r.Get("/monitor/metrics", monitor.GetMetrics)
		r.Get("/monitor/history", monitor.GetMetricHistory)
		r.Get("/monitor/resources", monitor.GetResources)
		r.Get("/monitor/processes", monitor.GetProcesses)
		r.Get("/monitor/variables", monitor.GetServerVariables)
		r.Get("/monitor/variables/all", monitor.GetAllServerVariables)
		r.Get("/monitor/status/all", monitor.GetAllServerStatus)
		r.Get("/monitor/innodb-status", monitor.GetInnodbStatus)
		r.Get("/monitor/locks", monitor.GetLocks)
		r.Get("/monitor/slow-queries", monitor.GetSlowQueries)
		r.Get("/monitor/top-tables", monitor.GetTopTables)
		// 监控变量/状态 AI 分析（SSE 流式）
		r.Post("/monitor/aiAnalyze", monitor.AIAnalyze)

		// 全局数据库搜索
		r.Get("/search/objects", search.SearchObjects)
		r.Get("/search/objects/batch", search.SearchObjectsBatch)
		r.Get("/search/data", search.SearchData)
		r.Get("/search/all", search.SearchAll)
		r.Get("/search/tables", search.GetSearchTables)

		// SQL 收藏夹（后端同步、分类、标签、导入导出）
		r.Get("/snippet/list", snippet.List)
		r.Post("/snippet/save", snippet.Save)
		r.Post("/snippet/delete", snippet.Delete)
		r.Get("/snippet/export", snippet.Export)
		r.Post("/snippet/import", snippet.Import)
		r.Get("/snippet/categories", snippet.Categories)
		r.Get("/snippet/tags", snippet.Tags)
		r.Get("/snippet/schemas", snippet.Schemas)

		// 用户级 KV 存储：持久化前端 localStorage 数据，解决桌面模式重启后丢失问题
		r.Get("/storage/list", storage.List)
		r.Get("/storage/get", storage.Get)
		r.Post("/storage/save", storage.Save)
		r.Post("/storage/delete", storage.Delete)

		r.Get("/sysMode", func(w http.ResponseWriter, r *http.Request) {
			cfg := config.Get()
			localMode := !cfg.IsRemote || cfg.IsDesktop
			resp := map[string]any{
				"isRemote":  cfg.IsRemote,
				"isDesktop": cfg.IsDesktop,
			}
			if localMode {
				resp["localToken"] = LocalAutoToken
			}
			jsonutil.WriteJson(w, resp)
		})

		r.Get("/healthCheck", func(w http.ResponseWriter, r *http.Request) {
			status := "ok"
			dbStatus := "ok"
			// 优先使用共享管理库句柄；未初始化时（如启动早期）回退到全局 database.Mngtdb
			db := dbaccess.GetOrNil()
			if db != nil {
				if err := db.Ping(); err != nil {
					dbStatus = "error"
					status = "degraded"
				}
			}
			jsonutil.WriteJson(w, map[string]any{
				"status":  status,
				"db":      dbStatus,
				"version": version.Version,
			})
		})
	})

	// 同时注册不带 /api 前缀的路由，兼容前端未拼接 apiBase 的导出链接
	r.Get("/exports/*", handleExportDownload)

	if embeddedAssetsFS != nil {
		r.Handle("/assets/*", http.StripPrefix("/assets/", http.FileServer(embeddedAssetsFS)))
	} else {
		r.Handle("/assets/*", http.StripPrefix("/assets/", http.FileServer(http.Dir("./static/assets"))))
	}

	log.Println("路由注册完成")
}

// clientIPMiddleware 按部署形态选择客户端 IP 解析策略：
//   - 本地/桌面模式：仅取 TCP 对端地址；
//   - 远程模式：配置了 security.trustedProxies 时按 X-Forwarded-For 解析（跳过受信代理），
//     否则安全默认同样只取 RemoteAddr，避免客户端伪造 XFF 绕过 IP 白名单与限流。
func clientIPMiddleware() func(http.Handler) http.Handler {
	if config.IsLocalMode() {
		return chimw.ClientIPFromRemoteAddr
	}
	cfg := config.Get()
	if cfg != nil && len(cfg.Security.TrustedProxies) > 0 {
		return chimw.ClientIPFromXFF(cfg.Security.TrustedProxies...)
	}
	return chimw.ClientIPFromRemoteAddr
}

// accessLogMiddleware 访问日志接入按天轮转日志（logger.Init 已重定向 log.Default 输出）。
func accessLogMiddleware() func(http.Handler) http.Handler {
	return chimw.RequestLogger(&chimw.DefaultLogFormatter{Logger: log.Default(), NoColor: true})
}

var compressExcludedExts = []string{".png", ".jpg", ".jpeg", ".gif", ".pdf", ".zip"}

// compressionMiddleware 使用 chi 官方 Compress（按 Content-Type 白名单压缩，天然跳过 text/event-stream），
// 外层保留旧逻辑的路径/后缀排除（/assets/ 与图片、PDF、ZIP）。
func compressionMiddleware() func(http.Handler) http.Handler {
	compress := chimw.Compress(gzip.DefaultCompression)
	return func(next http.Handler) http.Handler {
		compressed := compress(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := r.URL.Path
			if strings.HasPrefix(p, "/assets/") {
				next.ServeHTTP(w, r)
				return
			}
			lower := strings.ToLower(p)
			for _, ext := range compressExcludedExts {
				if strings.HasSuffix(lower, ext) {
					next.ServeHTTP(w, r)
					return
				}
			}
			compressed.ServeHTTP(w, r)
		})
	}
}

// requireAdmin 路由组级管理员守卫：非管理员响应 403 并终止后续 handler。
func requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !admin.CheckAdminPower(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// spaFallback SPA 首页回退：嵌入资源优先，否则读取磁盘 ./static/index.html。
func spaFallback(w http.ResponseWriter, r *http.Request) {
	if embeddedIndexHTML != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(embeddedIndexHTML)
		return
	}
	http.ServeFile(w, r, "./static/index.html")
}

func handleExportDownload(w http.ResponseWriter, r *http.Request) {
	// 通配路径：/exports/users/u1/20261214/report.docx → users/u1/20261214/report.docx
	relPath := strings.TrimPrefix(chi.URLParam(r, "*"), "/")
	if relPath == "" {
		response.WriteErr(w, http.StatusBadRequest, 400, "文件名不能为空")
		return
	}
	if !export.ValidExportRelPath(relPath) {
		response.WriteErr(w, http.StatusBadRequest, 400, "非法文件名")
		return
	}
	fileName := filepath.Base(relPath)

	// 归属校验：导出文件登记了归属用户时仅允许生成者下载；
	// 无归属记录的历史文件按兼容策略放行，随 7 天清理淘汰。
	// 不符时返回与「文件不存在」一致的 404，避免文件名探测。
	uid := appctx.GetUserID(r)
	if allowed, known := export.CheckExportAccess(relPath, uid); known && !allowed {
		response.WriteErr(w, http.StatusNotFound, 404, "文件不存在")
		return
	}

	// 下载白名单必须覆盖所有内置导出与 export_by_code / export_skill 的常见产物：
	// 此前只放行 Office/HTML 与图片，PDF/CSV/Markdown 等「高级导出」产物会拿到链接却 400。
	ext := strings.ToLower(filepath.Ext(fileName))
	ct, ok := exportDownloadContentTypes[ext]
	if !ok {
		response.WriteErr(w, http.StatusBadRequest, 400, "不支持的文件类型")
		return
	}

	// 通过 os.Root 打开导出根目录：路径穿越与符号链接逃逸由标准库在系统调用层拒绝。
	root, err := os.OpenRoot(export.Root())
	if err != nil {
		if os.IsNotExist(err) {
			response.WriteErr(w, http.StatusNotFound, 404, "文件不存在")
			return
		}
		response.WriteErr(w, http.StatusInternalServerError, 500, "读取文件失败")
		return
	}
	defer root.Close()

	// 通配参数可能是含子目录的相对路径，统一转为平台路径分隔符后交由 Root 校验。
	rootRel := filepath.FromSlash(relPath)
	if _, err := root.Stat(rootRel); err != nil {
		if os.IsNotExist(err) {
			response.WriteErr(w, http.StatusNotFound, 404, "文件不存在")
			return
		}
		response.WriteErr(w, http.StatusBadRequest, 400, "非法文件路径")
		return
	}

	w.Header().Set("Content-Type", ct)
	// HTML 文件使用 inline 方便浏览器直接打开预览
	if ext == ".html" {
		w.Header().Set("Content-Disposition", "inline; filename=\""+fileName+"\"")
	} else {
		w.Header().Set("Content-Disposition", "attachment; filename=\""+fileName+"\"")
	}

	file, err := root.Open(rootRel)
	if err != nil {
		response.WriteErr(w, http.StatusInternalServerError, 500, "读取文件失败")
		return
	}
	defer file.Close()

	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, file)
}

func StartCleanupScheduler() {
	safego.GoWithName("export-cleanup", func() {
		for {
			time.Sleep(1 * time.Hour)
			cleanExpiredExports()
		}
	})
	log.Println("[Cleanup] 导出文件清理任务已启动（每1小时清理超过7天的文件）")
}

// cleanExpiredExports 递归清理导出目录中超过 7 天的文件，并回收空目录。
// 导出按「用户/日期」归档（exports/users/<用户段>/<YYYYMMDD>/），因此必须递归遍历；
// .meta/.owners 记录随所属文件一起由孤儿清理回收，不按 mtime 淘汰。
func cleanExpiredExports() {
	root := export.Root()
	if _, err := os.Stat(root); err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[Cleanup] 读取导出目录失败: %v\n", err)
		}
		return
	}

	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	deleted := 0
	var dirs []string

	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path == root {
				return nil
			}
			switch d.Name() {
			case ".meta", ".owners":
				return filepath.SkipDir
			}
			dirs = append(dirs, path)
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		if info.ModTime().Before(cutoff) {
			if removeErr := os.Remove(path); removeErr != nil {
				log.Printf("[Cleanup] 删除失败 %s: %v\n", path, removeErr)
			} else {
				deleted++
			}
		}
		return nil
	})

	// 自底向上回收空目录（非空目录 Remove 失败，忽略即可）。
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}

	if deleted > 0 {
		log.Printf("[Cleanup] 已清理 %d 个过期导出文件\n", deleted)
	}
	// 同步清理孤儿归属记录（对应文件已删除/过期淘汰）
	export.CleanupOrphanOwners()
	// 同步清理孤儿产物元数据（对话式修复的源信息）
	export.CleanupOrphanArtifacts()
	// 清理旧版全局 offload 目录（新版按用户/会话隔离）并清理过期副本。
	agent.CleanupLegacyOffload()
	agent.CleanupReductionOffload(7 * 24 * time.Hour)
}
