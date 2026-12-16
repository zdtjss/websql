package admin

import (
	"log"
	"sync"
	"time"
)

type authCacheEntry struct {
	user      *User
	userPower *UserPower
	expiresAt time.Time
}

type authLocalCache struct {
	mu      sync.RWMutex
	entries map[string]*authCacheEntry
}

var authCache = &authLocalCache{
	entries: make(map[string]*authCacheEntry, 64),
}

const authCacheTTL = 10 * time.Second

func (c *authLocalCache) cleanup() {
	c.mu.Lock()
	now := time.Now()
	for k, v := range c.entries {
		if now.After(v.expiresAt) {
			delete(c.entries, k)
		}
	}
	c.mu.Unlock()
}

func (c *authLocalCache) get(token string) (*User, *UserPower, bool) {
	c.mu.RLock()
	entry, ok := c.entries[token]
	c.mu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, nil, false
	}
	return entry.user, entry.userPower, true
}

func (c *authLocalCache) set(token string, user *User, userPower *UserPower) {
	c.mu.Lock()
	c.entries[token] = &authCacheEntry{
		user:      user,
		userPower: userPower,
		expiresAt: time.Now().Add(authCacheTTL),
	}
	c.mu.Unlock()
}

func (c *authLocalCache) remove(token string) {
	c.mu.Lock()
	delete(c.entries, token)
	c.mu.Unlock()
}

// InvalidateByUserId 清除指定用户的所有缓存条目（该用户权限/角色变更时调用）
func (c *authLocalCache) InvalidateByUserId(userId string) {
	c.mu.Lock()
	for k, v := range c.entries {
		if v.userPower != nil && v.userPower.UserId == userId {
			delete(c.entries, k)
		}
	}
	c.mu.Unlock()
	// 同步清除该用户的权限详情缓存
	powerCache.invalidateUser(userId)
	// 通知外部缓存失效（Permission Agent / SQLAgent 缓存内含权限快照）
	notifyPermissionChanged()
}

// InvalidateAll 清除所有缓存条目（角色权限变更时调用，因为无法确定影响哪些用户）
func InvalidateAllAuthCache() {
	authCache.mu.Lock()
	authCache.entries = make(map[string]*authCacheEntry, 64)
	authCache.mu.Unlock()
	// 同步清空权限详情缓存（powerCache），确保角色权限变更后立即生效
	invalidatePowerCacheAll()
	// 通知外部缓存失效（如 Permission Agent Cache、permission 包的决策缓存）
	notifyPermissionChanged()
}

// permissionChangedCallbacks 权限变更时的回调列表
var permissionChangedCallbacks []func()
var permCallbackMu sync.Mutex

// OnPermissionChanged 注册权限变更回调（供外部包如 agent 注册缓存失效逻辑）
func OnPermissionChanged(fn func()) {
	permCallbackMu.Lock()
	permissionChangedCallbacks = append(permissionChangedCallbacks, fn)
	permCallbackMu.Unlock()
}

func notifyPermissionChanged() {
	permCallbackMu.Lock()
	cbs := make([]func(), len(permissionChangedCallbacks))
	copy(cbs, permissionChangedCallbacks)
	permCallbackMu.Unlock()
	for _, fn := range cbs {
		fn()
	}
	// 单进程立即生效：权限写入提交后同步刷新本地修订号。
	// 多实例仍由 500ms 轮询对账；刷新失败只告警，不阻断已提交的权限变更。
	if err := SyncPermissionRevision(); err != nil {
		log.Printf("[PermRevision] 权限变更后刷新修订号失败（将由轮询补偿） - err=%v", err)
	}
}

// LocalAutoToken 本地/桌面模式自动登录使用的固定 token。
// 定义于 admin 包（底层），供 app 包与 middleware 复用，避免魔法字符串。
const LocalAutoToken = "LOCAL_AUTO_SESSION_TOKEN"
