package main

import (
	"context"
	"crypto/tls"
	"embed"
	"errors"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"

	app "websql/internal/app"
	connpkg "websql/internal/app/conn"
	"websql/internal/app/monitor"
	sqlhand "websql/internal/app/sqleditor"
	"websql/internal/app/system"
	"websql/internal/audit"
	"websql/internal/config"
	"websql/internal/database"
	"websql/internal/https"
	logutils "websql/internal/logger"
	"websql/internal/migration"
	"websql/internal/pkg/crypto"
	"websql/internal/pkg/safego"
	"websql/internal/store"
	"websql/internal/sysmetrics"
	"websql/internal/version"

	"github.com/go-chi/chi/v5"
)

//go:embed migrations/sqlite/*.sql
var migrationFS embed.FS

//go:embed migrations/sqlite_full.sql
var fullInitSQL []byte

var (
	port    *string
	isHttps *bool
	router  chi.Router
)

// setProcessTimezone 将进程本地时区固定为中国标准时间（UTC+8）。
// 需在 main 最早期调用一次：此后所有 time.Now() 均为北京时间，
// 无需在各业务代码处单独指定时区；SQLite/MySQL 配置库落库时间保持一致。
func setProcessTimezone() {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		time.Local = loc
		return
	}
	// 兜底：打包环境可能缺少 tzdata，中国无夏令时，固定 +8 等价
	time.Local = time.FixedZone("CST", 8*3600)
}

func main() {
	// 兜底：捕获 main goroutine 中的未预期 panic，防止进程崩溃
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[MainRecovery] main goroutine panic 已恢复 - panic=%v\n%s", r, debug.Stack())
		}
	}()

	// 统一进程时区为中国标准时间（UTC+8），全局 time.Now() 自动产出北京时间串
	setProcessTimezone()

	// 日志按天轮转，最早初始化，确保后续所有日志都落盘到轮转文件
	logutils.Init("./logs", "websql", 7)

	port = flag.String("port", "80", "")
	isHttps = flag.Bool("https", false, "")
	flag.Parse()

	router = chi.NewRouter()

	database.InitMngtDbConn()
	mngtDB := database.Mngtdb // 本地持有引用，后续传入 Container（过渡期仍需设置全局变量供 LoadConfigFromDB 等使用）

	app.MainRegister(router)

	// 检测程序升级：对比数据库中记录的旧版本与当前二进制版本
	prevVer, _ := migration.GetPreviousAppVersion(mngtDB)
	if prevVer != "" && prevVer != version.Version {
		log.Printf("[Main] 检测到程序升级: %s → %s", prevVer, version.Version)
	} else if prevVer == "" {
		log.Printf("[Main] 首次运行 (version=%s)", version.Version)
	}

	// SQLite 管理库自动迁移；MySQL/MariaDB 管理库跳过，由系统管理员手动升级
	// 全新库时优先使用全量脚本快速建库
	migrationSubFS, _ := fs.Sub(migrationFS, "migrations/sqlite")
	if err := migration.RunMigrations(mngtDB, config.Get().DB.DriverName, migrationSubFS, string(fullInitSQL)); err != nil {
		log.Fatalf("[Main] 管理库迁移失败: %v", err)
	}
	if err := migration.EnsureLoginNameUniqueness(mngtDB, config.Get().DB.DriverName); err != nil {
		log.Fatalf("[Main] 登录名唯一性校验失败: %v", err)
	}

	// 校验 DB schema 版本是否满足要求
	if v, _ := migration.GetLatestAppliedVersion(mngtDB); v != "" && v < version.RequiredMigrationVersion {
		driverName := config.Get().DB.DriverName
		if driverName == "mysql" || driverName == "mariadb" {
			log.Fatalf("[Main] DB schema 版本 %s 低于要求 %s，请手动执行增量迁移脚本", v, version.RequiredMigrationVersion)
		}
		log.Printf("[Main] 警告: DB schema 版本 %s 低于要求 %s", v, version.RequiredMigrationVersion)
	}

	// 持久化当前程序版本号，供下次启动对比
	if err := migration.RecordAppVersion(mngtDB, version.Version); err != nil {
		log.Printf("[Main] 记录程序版本失败: %v", err)
	}

	// 从数据库加载系统配置（覆盖配置文件中的配置）
	database.LoadConfigFromDB()

	// 安全配置 fail-closed：远程部署缺少合法 AES 密钥时拒绝启动。
	// 否则连接密码会用内置默认密钥加密，而默认密钥源码公开、等同于明文存储。
	if !config.IsLocalMode() {
		if err := crypto.ValidateAESKey(config.Get()); err != nil {
			log.Fatalf("[Main] 安全配置校验失败: %v", err)
		}
	}

	// 远程模式 Redis：未配置仅提示并降级本地缓存；地址非法或连接失败直接拒绝启动。
	if config.Get().IsRemote {
		if err := store.InitRedis(config.Get()); err != nil {
			log.Fatalf("[Main] Redis 初始化失败，服务拒绝启动: %v", err)
		}
	}

	audit.GetAuditService()
	audit.StartAuditLogCleaner()

	// 启动监控指标自动清理任务（删除 30 天前的历史数据）
	monitor.StartMetricCleaner()
	// 启动后台指标采集任务（每 60 秒采集一次，供历史趋势查询）
	monitor.StartMetricCollector()

	// 初始化应用基础设施（注入管理库 DB、启动显式生命周期任务）
	app.Init(mngtDB)

	// 指标采集器与多实例心跳：管理库与配置就绪后启动，退出时由 app.Close 清理本实例记录
	system.SetInstanceAddr(":" + *port)
	sysmetrics.Start()
	system.StartInstanceHeartbeat()

	// 启动时完成旧版扁平 AI 配置迁移（GET 接口保持只读）
	system.MigrateLegacyAIConfig()

	// 本地模式自动登录 local 用户
	app.EnsureLocalUser()

	// https 默认端口 443
	if *isHttps && *port == "80" {
		*port = "443"
	}
	server := &http.Server{
		Addr:              ":" + *port,
		Handler:           router,
		ReadTimeout:       30 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Minute,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	// 启动服务
	safego.GoWithName("http-server", func() { startServer(server, isHttps, port) })

	// 检测是否启动成功（使用 safego 防止 goroutine panic 导致进程退出）
	safego.GoWithName("startup-check", listenStartStatus)

	// 启动导出文件定时清理
	app.StartCleanupScheduler()

	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT, os.Interrupt)
	s := <-c
	log.Printf("服务正在关闭 %s......", s)
	// 关闭顺序：先停止接收新请求并等待在途请求结束，再刷盘历史/审计队列，最后关闭隧道与连接池
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	if err := server.Shutdown(ctx); err != nil {
		log.Println("服务关闭异常，err：" + err.Error())
	}
	cancel()
	sqlhand.ShutdownHistoryWriter()
	audit.GetAuditService().Shutdown()
	// 关闭 SSH 隧道、数据库连接池与管理库（app.Close 内部会停止后台任务、CloseAllConns 并关闭 Mngtdb）
	connpkg.CloseAllTunnels()
	app.Close()
	log.Println("服务已关闭")
}

func startServer(server *http.Server, isHttps *bool, port *string) {
	var err error
	if *isHttps {
		// 初始化TLS 证书
		https.InitCertificateFile()
		err = server.ListenAndServeTLS(https.PemName, https.KeyName)
	} else {
		err = server.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Println("********************* 启动失败，端口：" + *port + " *********************")
		log.Println(err)
		os.Exit(1)
	}
}

// 启动状态监听
func listenStartStatus() {
	client := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true,
			},
		},
	}
	protocol := "http"
	if *isHttps {
		protocol = "https"
	}
	url := protocol + "://localhost:" + *port + "/api/healthCheck"

	for {
		time.Sleep(200 * time.Millisecond)
		r, err := client.Get(url)
		if err == nil && r != nil {
			r.Body.Close()
			log.Println("==================== 系统已启动完成，端口：" + *port + " ，https：" + strconv.FormatBool(*isHttps) + " ====================")
			runtime.Goexit()
		}
	}
}
