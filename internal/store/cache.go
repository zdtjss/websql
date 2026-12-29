package store

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"websql/internal/logger"
	"websql/internal/pkg/safego"
)

const (
	numShards  = 8
	defaultTTL = 3 * time.Hour
)

type storeItem struct {
	data      []byte
	expiresAt time.Time
}

type shard struct {
	mu   sync.RWMutex
	data map[string]*storeItem
}

type shardedStore struct {
	shards [numShards]*shard
}

func newShardedStore() *shardedStore {
	s := &shardedStore{}
	for i := range numShards {
		s.shards[i] = &shard{data: make(map[string]*storeItem, 16)}
	}
	return s
}

// hashFnv1a32 栈上计算 FNV-1a 32 位哈希，避免每次分片都分配 hash.Hash32。
func hashFnv1a32(key string) uint32 {
	const (
		offset32 = 2166136261
		prime32  = 16777619
	)
	h := uint32(offset32)
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= prime32
	}
	return h
}

func (s *shardedStore) getShard(key string) *shard {
	return s.shards[hashFnv1a32(key)%numShards]
}

func (s *shardedStore) add(key string, val any) {
	data, err := json.Marshal(val)
	if err != nil {
		logger.Errorf("缓存序列化失败: %v", err)
		return
	}
	sh := s.getShard(key)
	sh.mu.Lock()
	sh.data[key] = &storeItem{data: data, expiresAt: time.Now().Add(defaultTTL)}
	sh.mu.Unlock()
}

func (s *shardedStore) remove(key string) {
	sh := s.getShard(key)
	sh.mu.Lock()
	delete(sh.data, key)
	sh.mu.Unlock()
}

func (s *shardedStore) get(key string, dist any) {
	if key == "" {
		return
	}
	sh := s.getShard(key)
	now := time.Now()
	sh.mu.Lock()
	item, ok := sh.data[key]
	if !ok {
		sh.mu.Unlock()
		return
	}
	if now.After(item.expiresAt) {
		delete(sh.data, key)
		sh.mu.Unlock()
		return
	}
	// 读写统一在锁内完成（含 expiresAt 刷新），data 为不可变字节切片，可持锁外做反序列化。
	item.expiresAt = now.Add(defaultTTL)
	data := item.data
	sh.mu.Unlock()

	_ = json.Unmarshal(data, dist)
}

// take 原子读取并删除缓存条目，供一次性凭证（如 WebAuthn challenge）使用。
func (s *shardedStore) take(key string, dist any) bool {
	if key == "" {
		return false
	}
	sh := s.getShard(key)
	now := time.Now()
	sh.mu.Lock()
	item, ok := sh.data[key]
	if !ok {
		sh.mu.Unlock()
		return false
	}
	delete(sh.data, key)
	sh.mu.Unlock()
	if now.After(item.expiresAt) {
		return false
	}
	return json.Unmarshal(item.data, dist) == nil
}

func (s *shardedStore) cleanExpired() {
	now := time.Now()
	for i := range numShards {
		sh := s.shards[i]
		sh.mu.Lock()
		for k, v := range sh.data {
			if now.After(v.expiresAt) {
				delete(sh.data, k)
			}
		}
		sh.mu.Unlock()
	}
}

var localStore = newShardedStore()

var (
	cacheCleanupMu     sync.Mutex
	cacheCleanupCancel context.CancelFunc
	cacheCleanupDone   chan struct{}
)

// StartCacheCleanup 启动本地缓存过期清理后台任务（幂等）。
func StartCacheCleanup() {
	cacheCleanupMu.Lock()
	defer cacheCleanupMu.Unlock()
	if cacheCleanupCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	cacheCleanupCancel = cancel
	cacheCleanupDone = done
	safego.GoWithName("store-cache-cleanup", func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				localStore.cleanExpired()
			}
		}
	})
}

// ShutdownCacheCleanup 停止本地缓存过期清理后台任务。
func ShutdownCacheCleanup() {
	cacheCleanupMu.Lock()
	cancel, done := cacheCleanupCancel, cacheCleanupDone
	cacheCleanupCancel, cacheCleanupDone = nil, nil
	cacheCleanupMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func Add(key string, val any) {
	if rdb := currentRedis(); rdb != nil {
		// Redis 中以 JSON 字符串存储，确保 Get 时能正确反序列化到调用方的结构体
		fval, mErr := json.Marshal(val)
		if mErr != nil {
			logger.Errorf("缓存序列化失败 key=%s: %v", key, mErr)
			localStore.add(key, val)
			return
		}
		err := rdb.Set(ctx, key, string(fval), defaultTTL).Err()
		if err != nil {
			logger.Errorf("Redis 写入失败 key=%s，降级到本地缓存: %v", key, err)
			localStore.add(key, val)
			return
		}
		// Redis 写入成功即返回，避免本地缓存无谓双写占用内存
		return
	}
	localStore.add(key, val)
}

func Remove(key string) {
	if rdb := currentRedis(); rdb != nil {
		rdb.Del(ctx, key)
	}
	localStore.remove(key)
}

// Take 原子读取并删除一次性缓存条目；Redis 可用时使用 GETDEL 保证多实例下只能消费一次。
func Take(key string, dist any) bool {
	if key == "" {
		return false
	}
	if rdb := currentRedis(); rdb != nil {
		val, err := rdb.GetDel(ctx, key).Result()
		if err == nil {
			return json.Unmarshal([]byte(val), dist) == nil
		}
	}
	return localStore.take(key, dist)
}

func Get(key string, dist any) {
	if key == "" {
		return
	}
	if rdb := currentRedis(); rdb != nil {
		val, err := rdb.Get(ctx, key).Result()
		if err == nil {
			// 读取路径不再写入 EXPIRE（避免每次 GET 额外一次 RTT）；
			// TTL 由 Set 时设置，过期后回源重建即可。
			// dist 是调用方传入的指针（如 *User），直接传给 json.Unmarshal
			// 使其通过反射写入指针指向的结构体
			if err2 := json.Unmarshal([]byte(val), dist); err2 != nil && val != "" {
				// JSON 解析失败，val 可能是历史遗留的原始字符串，尝试直接赋值给 *string 目标
				if strPtr, ok := dist.(*string); ok {
					*strPtr = val
				}
			}
			return
		}
	}
	localStore.get(key, dist)
}
