// Package dbaccess 提供管理库 *sqlx.DB 的全局访问入口。
// 应用启动阶段调用一次 Init(db)，业务包通过 Get/GetOrNil 读取，避免各包重复维护注入样板。
package dbaccess

import (
	"log"
	"sync/atomic"

	"websql/internal/database"

	"github.com/jmoiron/sqlx"
)

// Holder 管理注入的 *sqlx.DB。
// Init 必须在启动阶段被调用，否则 Get() 将回退到 database.Mngtdb 并打印警告。
// 当两者均为 nil 时 panic，确保初始化错误在启动阶段立即暴露。
//
// db 用 atomic.Pointer 保存：后台异步任务（会话 debounce 保存、审计写入等）会在
// 与注入不同的 goroutine 中读取该句柄，普通字段读写构成数据竞态（go test -race 可复现）。
type Holder struct {
	db atomic.Pointer[sqlx.DB]
}

// Init 将管理库 *sqlx.DB 注入；传 nil 表示复位。
func (h *Holder) Init(db *sqlx.DB) {
	if db == nil {
		h.db.Store(nil)
		return
	}
	h.db.Store(db)
}

// GetOrNil 返回注入的 DB；未初始化时返回 nil 而不是 panic。
// 供审计、日志等旁路调用使用：这些路径不应因管理库未就绪而中断业务或崩溃。
func (h *Holder) GetOrNil() *sqlx.DB {
	if db := h.db.Load(); db != nil {
		return db
	}
	return database.Mngtdb
}

// Get 返回注入的 DB。
// 未注入时回退到 database.Mngtdb（过渡期兼容，会打印警告）。
// 两者均为 nil 时 panic，表明应用初始化流程有错误。
func (h *Holder) Get() *sqlx.DB {
	if db := h.db.Load(); db != nil {
		return db
	}
	// 过渡期回退：通过 database.Mngtdb 兼容未完成迁移的场景
	if database.Mngtdb != nil {
		log.Println("[dbaccess] WARNING: Get() fallback to database.Mngtdb — ensure Init(db) is called during startup")
		return database.Mngtdb
	}
	panic("dbaccess: DB not initialized — Init(db) was never called and database.Mngtdb is nil. Check application startup sequence.")
}

var (
	defaultHolder Holder
	// generation 记录管理库句柄的注入次数。
	// 会话 debounce 保存是延迟触发的后台任务，若调度后句柄已被替换（测试重建库、
	// 运行期重新注入），继续沿用新句柄会把上一代会话写到不相干的库里；
	// 因此调度时捕获代号，触发时代号不一致则丢弃该次保存。
	generation atomic.Uint64
)

// Init 注入全局管理库句柄（传 nil 复位）并递增句柄代号。
func Init(db *sqlx.DB) {
	defaultHolder.Init(db)
	generation.Add(1)
}

// Get 返回全局管理库连接；未初始化且 database.Mngtdb 为空时 panic。
func Get() *sqlx.DB {
	return defaultHolder.Get()
}

// GetOrNil 返回全局管理库连接；未初始化时返回 nil 而非 panic。
func GetOrNil() *sqlx.DB {
	return defaultHolder.GetOrNil()
}

// Generation 返回当前管理库句柄代号。
func Generation() uint64 {
	return generation.Load()
}
