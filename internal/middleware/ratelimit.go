package middleware

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"websql/internal/pkg/httpx"
	"websql/internal/pkg/safego"

	"golang.org/x/time/rate"
)

const numLimiterShards = 64

type ipLimiter struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type ipLimiterShard struct {
	mu       sync.RWMutex
	limiters map[string]*ipLimiter
}

type ipLimiterStore struct {
	shards [numLimiterShards]*ipLimiterShard
}

func newIPLimiterStore() *ipLimiterStore {
	s := &ipLimiterStore{}
	for i := range numLimiterShards {
		s.shards[i] = &ipLimiterShard{limiters: make(map[string]*ipLimiter)}
	}
	return s
}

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

func (s *ipLimiterStore) getShard(ip string) *ipLimiterShard {
	return s.shards[hashFnv1a32(ip)%numLimiterShards]
}

func (s *ipLimiterStore) getLimiter(ip string, rps float64, burst int) *rate.Limiter {
	sh := s.getShard(ip)
	sh.mu.Lock()
	defer sh.mu.Unlock()

	entry, exists := sh.limiters[ip]
	if !exists {
		limiter := rate.NewLimiter(rate.Limit(rps), burst)
		sh.limiters[ip] = &ipLimiter{limiter: limiter, lastSeen: time.Now()}
		return limiter
	}
	entry.lastSeen = time.Now()
	return entry.limiter
}

func (s *ipLimiterStore) cleanup(maxAge time.Duration) {
	now := time.Now()
	for i := range numLimiterShards {
		sh := s.shards[i]
		sh.mu.Lock()
		for ip, entry := range sh.limiters {
			if now.Sub(entry.lastSeen) > maxAge {
				delete(sh.limiters, ip)
			}
		}
		sh.mu.Unlock()
	}
}

var (
	loginLimiters = newIPLimiterStore()
	apiLimiters   = newIPLimiterStore()
)

var (
	rateLimitCleanupMu     sync.Mutex
	rateLimitCleanupCancel context.CancelFunc
	rateLimitCleanupDone   chan struct{}
)

// StartRateLimitCleanup 启动限流器过期条目清理任务（幂等）。
func StartRateLimitCleanup() {
	rateLimitCleanupMu.Lock()
	defer rateLimitCleanupMu.Unlock()
	if rateLimitCleanupCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	rateLimitCleanupCancel = cancel
	rateLimitCleanupDone = done
	safego.GoWithName("ratelimit-cleanup", func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				loginLimiters.cleanup(3 * time.Minute)
				apiLimiters.cleanup(3 * time.Minute)
			}
		}
	})
}

// ShutdownRateLimitCleanup 停止限流器清理任务。
func ShutdownRateLimitCleanup() {
	rateLimitCleanupMu.Lock()
	cancel, done := rateLimitCleanupCancel, rateLimitCleanupDone
	rateLimitCleanupCancel, rateLimitCleanupDone = nil, nil
	rateLimitCleanupMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func LoginRateLimitMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/login" {
				next.ServeHTTP(w, r)
				return
			}

			ip := httpx.ClientIP(r)
			limiter := loginLimiters.getLimiter(ip, 0.5, 5)
			if !limiter.Allow() {
				httpx.WriteJSON(w, http.StatusTooManyRequests, map[string]any{
					"code": 429,
					"msg":  "登录尝试过于频繁，请稍后再试",
				})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func APIRateLimitMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			if !strings.HasPrefix(path, "/api/") {
				next.ServeHTTP(w, r)
				return
			}

			if path == "/api/login" || path == "/api/logout" ||
				path == "/api/healthCheck" || path == "/api/sysMode" {
				next.ServeHTTP(w, r)
				return
			}

			ip := httpx.ClientIP(r)
			var limiter *rate.Limiter
			if strings.HasPrefix(path, "/api/ai/") {
				limiter = apiLimiters.getLimiter(ip, 10, 50)
			} else {
				limiter = apiLimiters.getLimiter(ip, 50, 100)
			}

			if !limiter.Allow() {
				httpx.WriteJSON(w, http.StatusTooManyRequests, map[string]any{
					"code": 429,
					"msg":  "请求过于频繁，请稍后再试",
				})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
