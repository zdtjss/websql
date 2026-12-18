package config

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	logutils "websql/internal/logger"
)

var (
	// Deprecated: 使用 Get()，将在阶段 4 移除
	Cfg *Config

	// activeCfg 由 Container 通过 SetActive 注入，为 nil 时 Get() 回退到 Cfg。
	activeCfg *Config

	// configDir 是 config.json 所在目录的绝对路径，用于将 DSN 中的相对路径解析为基于 config.json 目录的绝对路径。
	configDir string
)

// SetActive 由 Container 在启动阶段调用，设置全局活跃配置。
func SetActive(cfg *Config) { activeCfg = cfg }

// SetConfigDir 设置配置文件所在目录的绝对路径，供 DSN 相对路径解析使用。
// 桌面版通过此函数将 configDir 设为 exe 所在目录。
func SetConfigDir(dir string) { configDir = dir }

// Get 返回活跃配置。优先返回 Container 注入的实例，未注入时回退到 Cfg（迁移期兼容）。
func Get() *Config {
	if activeCfg != nil {
		return activeCfg
	}
	return Cfg
}

// IsLocalMode 本地/桌面模式判定：IsDesktop 为权威判据，即使 IsRemote 误为 true，
// 桌面模式也强制走本地免权限。供所有权限检查统一使用，避免散落在各处的判断逻辑不一致。
func IsLocalMode() bool {
	cfg := Get()
	return cfg != nil && (!cfg.IsRemote || cfg.IsDesktop)
}

// ValidateRedisAddr 校验 Redis 地址是否为合法的 host:port（端口需为 1-65535）。
func ValidateRedisAddr(addr string) error {
	addr = strings.TrimSpace(addr)
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("Redis 地址 %q 格式错误，应为 host:port，例如 127.0.0.1:6379", addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("Redis 地址 %q 端口无效，应为 1-65535", addr)
	}
	return nil
}

func ReadConfig() *Config {
	configFile := FindFile("config.json")
	cfg, err := readConfigFromFile(configFile)
	logutils.PanicErr(err)
	return cfg
}

// TryReadConfig 与 ReadConfig 等价但找不到配置文件时返回 error 而非 panic。
// 用于桌面 dev 模式等可执行文件与 config.json 不在同一目录层级的场景。
func TryReadConfig() (*Config, error) {
	configFile, err := TryFindFile("config.json")
	if err != nil {
		return nil, err
	}
	return readConfigFromFile(configFile)
}

func readConfigFromFile(configFile string) (*Config, error) {
	log.Printf("使用配置文件 %s", configFile)
	absPath, _ := filepath.Abs(configFile)
	configDir = filepath.Dir(absPath)
	fileData, err := os.ReadFile(configFile)
	if err != nil {
		return nil, err
	}
	var config Config
	if err := json.Unmarshal(fileData, &config); err != nil {
		return nil, err
	}
	return &config, nil
}

// ParseFromBytes 从字节切片解析配置，供桌面版从 //go:embed 内嵌的配置加载。
func ParseFromBytes(data []byte) (*Config, error) {
	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	return &config, nil
}

// TryFindFile 与 FindFile 等价但查找失败返回 error 而非 panic。
// 相比 FindFile 额外查找可执行文件目录下的 bin/ 子目录与当前工作目录，
// 以兼容桌面 dev 模式（二进制位于 cmd/desktop/，而 config.json 位于 cmd/desktop/bin/）。
func TryFindFile(fileName string) (string, error) {
	exec, err := os.Executable()
	if err != nil {
		return "", err
	}
	execDir := filepath.Dir(exec)
	candidates := []string{
		filepath.Join(execDir, "..", fileName),  // 生产模式：exe 在 bin/，config 在父目录
		filepath.Join(execDir, fileName),        // exe 同级
		filepath.Join(execDir, "bin", fileName), // dev 模式：exe 在 cmd/desktop/，config 在 bin/
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, fileName)) // 工作目录
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("配置文件 %s 未找到（已查找: %v）", fileName, candidates)
}

func ReadSql(fileName string) string {
	configFile := FindFile(fileName)
	fileData, err := os.ReadFile(configFile)
	logutils.PanicErr(err)
	return string(fileData)
}

func FindFile(fileName string) string {
	exec, err := os.Executable()
	logutils.PanicErr(err)
	candidates := []string{
		filepath.Join(filepath.Dir(exec), "..", fileName), // 生产模式：exe 在 bin/，config 在父目录
		filepath.Join(filepath.Dir(exec), fileName),       // exe 同级
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, fileName)) // 工作目录（兼容 go run）
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	logutils.PanicErr(fmt.Errorf("配置文件 %s 未找到（已查找: %v）", fileName, candidates))
	return ""
}

// ResolveDSN 将 DSN 中的相对路径解析为基于 config.json 所在目录的绝对路径。
// 仅对 SQLite 类驱动生效（其 DSN 为文件路径），其他驱动直接返回原值。
// MySQL/MariaDB 的 DSN 是连接串，走路径解析会被拼上配置目录前缀（Windows 下还会把
// 分隔符改成反斜杠），导致驱动解析失败或用户名被改写，服务无法启动。
func ResolveDSN(driverName, dsn string) string {
	switch driverName {
	case "sqlite", "sqlite3":
		return ResolvePath(dsn)
	default:
		return dsn
	}
}

// ResolvePath 将相对路径解析为基于 config.json 目录的绝对路径。
// 空值原样返回；已绝对路径保持不变。
func ResolvePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if configDir == "" || !filepath.IsAbs(configDir) {
		return path
	}
	if !filepath.IsAbs(path) {
		return filepath.Join(configDir, path)
	}
	return path
}

type Config struct {
	// true：远程模式，有严格的权限管理；false 本地模式，没有权限管?
	IsRemote bool `json:"isRemote"`
	// true：桌面模式（Wails），由桌面入口设置
	IsDesktop bool `json:"-"`
	DB        struct {
		DriverName     string `json:"type"`
		DataSourceName string `json:"dsn"`
		MaxOpenConns   int    `json:"maxOpenConns"`
		MaxIdleConns   int    `json:"maxIdleConns"`
		ConnMaxLifeMin int    `json:"connMaxLifeMin"`
		// 受管数据库的连接超时（秒，默认 10）与语句超时（秒，默认 300）。
		// 连接不可达 / 语句挂死时靠它失败，避免请求长时间挂住。
		ConnectTimeoutSec int `json:"connectTimeoutSec"`
		QueryTimeoutSec   int `json:"queryTimeoutSec"`
	} `json:"db"`
	Redis struct {
		Addr     string `json:"addr"`
		Password string `json:"password"`
		DB       int    `json:"db"`
	} `json:"redis"`
	Https struct {
		Enable       bool   `json:"enable"`
		Organization string `json:"organization"`
		CommonName   string `json:"commonName"`
	} `json:"https"`
	OutterUser string   `json:"outterUser"`
	AllowedIP  []string `json:"allowedIP"`
	Security   struct {
		// AESKey 为 16/24/32 字节密钥的 base64 编码，用于加解密连接密码与备份内容。
		// 留空时回退到内置默认密钥（仅用于兼容存量数据，不安全，生产环境务必配置）。
		AESKey string `json:"aesKey"`
		// TrustedProxies 为受信反向代理的 IP/CIDR 列表。
		// 仅远程模式生效：配置后按 X-Forwarded-For 解析客户端 IP；留空时安全默认只取 TCP 对端地址。
		TrustedProxies []string `json:"trustedProxies"`
	} `json:"security"`
	AI struct {
		Provider       string  `json:"provider"`
		BaseURL        string  `json:"baseUrl"`
		Model          string  `json:"model"`
		ApiKey         string  `json:"apiKey"`
		Temperature    float32 `json:"temperature"`
		EnableThinking bool    `json:"enableThinking"`
	} `json:"ai"`
	// Skill 技能脚本（Python 子进程）的执行资源约束。
	// 留 0 时使用默认值：maxConcurrent=min(2×CPU,16)、maxConcurrentPerUser=2、
	// queueMaxWaitSec=60；executor=auto（常驻 worker 池可用则用之，否则回退 one-shot）。
	// Export 导出文件根目录（默认 ./exports，相对路径按 config.json 目录解析）。
	Export struct {
		Dir string `json:"dir"`
	} `json:"export"`
	Skill struct {
		MaxConcurrent        int    `json:"maxConcurrent"`
		MaxConcurrentPerUser int    `json:"maxConcurrentPerUser"`
		QueueMaxWaitSec      int    `json:"queueMaxWaitSec"`
		Executor             string `json:"executor"`
		WorkerMinWarm        int    `json:"workerMinWarm"`
		WorkerIdleTTLSec     int    `json:"workerIdleTTLSec"`
		WorkerMaxJobs        int    `json:"workerMaxJobs"`
	} `json:"skill"`
}
