package store

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"websql/internal/config"

	"github.com/redis/go-redis/v9"
)

var (
	redisMu    sync.RWMutex
	RDB        *redis.Client
	redisReady bool
	ctx        = context.Background()
)

// InitRedis 初始化远程模式的 Redis 连接。
//
// 语义：
//   - 未配置 Redis 地址：仅打印提示并返回 nil，后续缓存读写走本地内存；
//   - 地址格式非法或 Ping 失败：返回错误，由调用方决定是否中止启动。
func InitRedis(cfg *config.Config) error {
	if cfg == nil || strings.TrimSpace(cfg.Redis.Addr) == "" {
		log.Println("[Redis] 未配置 Redis 地址，将使用本地缓存（多实例部署时登录会话与权限缓存不共享）")
		return nil
	}
	if err := config.ValidateRedisAddr(cfg.Redis.Addr); err != nil {
		return fmt.Errorf("Redis 配置非法: %w", err)
	}
	addr := strings.TrimSpace(cfg.Redis.Addr)
	client := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     cfg.Redis.Password,
		DB:           cfg.Redis.DB,
		DialTimeout:  2 * time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
		MaxRetries:   -1, // 关闭客户端重试，连接失败立即返回错误
	})
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return fmt.Errorf("Redis 连接失败(addr=%s): %w", addr, err)
	}
	redisMu.Lock()
	old := RDB
	RDB = client
	redisReady = true
	redisMu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	log.Printf("[Redis] 连接成功 addr=%s db=%d", addr, cfg.Redis.DB)
	return nil
}

// currentRedis 返回可用的 Redis 客户端；不可用时返回 nil，调用方走本地缓存。
func currentRedis() *redis.Client {
	redisMu.RLock()
	defer redisMu.RUnlock()
	if !redisReady {
		return nil
	}
	return RDB
}
