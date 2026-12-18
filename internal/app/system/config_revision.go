package system

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"websql/internal/config"
	"websql/internal/database"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/dberr"
	"websql/internal/pkg/idgen"
	"websql/internal/pkg/safego"

	"github.com/jmoiron/sqlx"
)

// 配置修订号：所有配置写入（t_system_config）在同一管理库事务内递增该值，
// 使「配置数据 + 修订号」原子提交。多实例通过短周期轮询刷新进程内缓存
// （AllowedIP/OutterUser/AI 配置/审计配置/AI 策略与灰度缓存、已注册刷新钩子）。
const (
	// ConfigRevisionPollInterval 多实例配置对账周期（≤5 秒，满足「数秒内生效」）。
	ConfigRevisionPollInterval = 3 * time.Second
	// configRevisionSyncTimeout 单次对账的数据库超时。
	configRevisionSyncTimeout = 800 * time.Millisecond
)

var (
	configRevisionMu     sync.Mutex
	configRevisionKnown  uint64
	configRevisionLoaded bool

	configRefreshHookMu sync.RWMutex
	configRefreshHook   func()

	configRevisionWatcherOnce sync.Once
	configRevisionStopCh      chan struct{}
	configRevisionStopOnce    sync.Once
)

// SetConfigRefreshHook 注册统一配置刷新函数（由 bootstrap 编排：失效 AI 策略缓存、
// 灰度缓存、重载审计配置等），避免 system 包反向依赖各业务包。
func SetConfigRefreshHook(fn func()) {
	configRefreshHookMu.Lock()
	configRefreshHook = fn
	configRefreshHookMu.Unlock()
}

// RefreshLocalConfig 刷新本实例的进程内配置缓存。
// 供保存接口与多实例修订号对账共用：保存时立即生效，其他实例随修订号变化生效。
func RefreshLocalConfig() {
	if dbaccess.GetOrNil() != nil {
		LoadSystemConfigToMemory()
	}
	configRefreshHookMu.RLock()
	fn := configRefreshHook
	configRefreshHookMu.RUnlock()
	if fn != nil {
		fn()
	}
	notifySystemConfigChanged("")
}

// CurrentConfigRevision 返回本实例最近一次成功对账的修订号（未知时返回 0）。
func CurrentConfigRevision() uint64 {
	configRevisionMu.Lock()
	defer configRevisionMu.Unlock()
	return configRevisionKnown
}

// SyncConfigRevision 从管理库读取当前修订号并与本地比对；变化时执行统一刷新。
// 首次成功读取只建立基线，不触发刷新（启动阶段已加载最新配置）。
// 返回 changed=true 表示本次检测到修订号变化并已刷新本实例配置。
func SyncConfigRevision() (bool, error) {
	db := dbaccess.GetOrNil()
	if db == nil {
		return false, errors.New("管理库未就绪")
	}
	ctx, cancel := context.WithTimeout(context.Background(), configRevisionSyncTimeout)
	defer cancel()

	var revision uint64
	if err := db.GetContext(ctx, &revision, "SELECT revision FROM t_config_revision WHERE id = 1"); err != nil {
		if dberr.IsNoRows(err) {
			// 单行缺失按 0 处理，后续保存会自动补建
			revision = 0
		} else {
			return false, err
		}
	}

	configRevisionMu.Lock()
	if !configRevisionLoaded {
		configRevisionKnown = revision
		configRevisionLoaded = true
		configRevisionMu.Unlock()
		return false, nil
	}
	if revision == configRevisionKnown {
		configRevisionMu.Unlock()
		return false, nil
	}
	configRevisionKnown = revision
	configRevisionMu.Unlock()

	RefreshLocalConfig()
	return true, nil
}

// BumpConfigRevisionTx 在给定事务内单调递增配置修订号。
// 必须与配置写入处于同一事务，保证其他实例看到修订号变化时新配置已提交。
func BumpConfigRevisionTx(tx *sqlx.Tx) error {
	if tx == nil {
		return errors.New("配置修订号递增失败：事务为空")
	}
	now := time.Now()
	res, err := tx.Exec(
		"UPDATE t_config_revision SET revision = revision + 1, updated_at = ? WHERE id = 1", now)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected >= 1 {
		return nil
	}

	// 存量库缺行：补建单行后再递增；并发插入冲突说明其他事务已建行，回退为再次 UPDATE。
	if _, insErr := tx.Exec(
		"INSERT INTO t_config_revision (id, revision, updated_at) VALUES (1, 1, ?)", now); insErr != nil {
		res, updErr := tx.Exec(
			"UPDATE t_config_revision SET revision = revision + 1, updated_at = ? WHERE id = 1", now)
		if updErr != nil {
			return updErr
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return insErr
		}
	}
	return nil
}

// SaveSystemConfigs 统一保存封装：同一事务内写入全部配置项并递增配置修订号（批量只递增一次），
// 提交后立即刷新本实例内存配置并触发配置变更钩子。
func SaveSystemConfigs(cfgs []*SystemConfigSave) error {
	if len(cfgs) == 0 {
		return nil
	}
	db := dbaccess.GetOrNil()
	if db == nil {
		return errors.New("管理库未就绪")
	}

	keys := make([]string, 0, len(cfgs))
	for _, c := range cfgs {
		if c != nil {
			keys = append(keys, c.ConfigKey)
		}
	}

	err := database.RetryOnBusy(func() error {
		tx, err := db.Beginx()
		if err != nil {
			return err
		}
		committed := false
		defer func() {
			if !committed {
				_ = tx.Rollback()
			}
		}()

		now := time.Now()
		for _, cfg := range cfgs {
			if cfg == nil {
				continue
			}
			if err := upsertSystemConfigTx(tx, cfg, now); err != nil {
				return err
			}
		}

		if bumpErr := BumpConfigRevisionTx(tx); bumpErr != nil {
			// 存量 MySQL 库尚未执行 0013 迁移时容忍缺表：配置仍可保存，仅无法跨实例同步。
			if !dberr.IsTableNotExist(bumpErr) {
				return bumpErr
			}
			log.Printf("[ConfigRevision] t_config_revision 不可用，跳过修订号递增: %v", bumpErr)
		}

		if err := tx.Commit(); err != nil {
			return err
		}
		committed = true
		return nil
	}, 3, 50*time.Millisecond)
	if err != nil {
		log.Printf("[SaveSystemConfigs] 保存系统配置失败: %v", err)
		return err
	}

	RefreshLocalConfig()
	for _, key := range keys {
		notifySystemConfigChanged(key)
	}
	return nil
}

func upsertSystemConfigTx(tx *sqlx.Tx, cfg *SystemConfigSave, now time.Time) error {
	var existID string
	err := tx.Get(&existID, "select id from t_system_config where config_key = ?", cfg.ConfigKey)
	if err == nil {
		_, err = tx.Exec(
			"update t_system_config set config_value = ?, config_type = ?, remark = ?, update_time = ? where id = ?",
			cfg.ConfigValue, cfg.ConfigType, cfg.Remark, now, existID)
		return err
	}
	if !dberr.IsNoRows(err) {
		return err
	}

	id := cfg.Id
	if id == "" {
		id = idgen.RandomStr()
	}
	_, err = tx.Exec(
		"insert into t_system_config (id, config_key, config_value, config_type, remark, create_time, update_time) values (?, ?, ?, ?, ?, ?, ?)",
		id, cfg.ConfigKey, cfg.ConfigValue, cfg.ConfigType, cfg.Remark, now, now)
	if err != nil && dberr.IsUniqueConstraint(err) {
		_, err = tx.Exec(
			"update t_system_config set config_value = ?, config_type = ?, remark = ?, update_time = ? where config_key = ?",
			cfg.ConfigValue, cfg.ConfigType, cfg.Remark, now, cfg.ConfigKey)
	}
	return err
}

// StartConfigRevisionWatcher 启动多实例配置修订号对账；本地/桌面模式跳过（保存时本实例立即刷新即可）。
func StartConfigRevisionWatcher() {
	if config.IsLocalMode() {
		log.Printf("[ConfigRevision] 本地/桌面模式，跳过配置修订号对账")
		return
	}
	configRevisionWatcherOnce.Do(func() {
		if _, err := SyncConfigRevision(); err != nil {
			log.Printf("[ConfigRevision] 首次对账失败，将在轮询中重试 - err=%v", err)
		}
		configRevisionStopCh = make(chan struct{})
		stopCh := configRevisionStopCh
		safego.GoWithName("config-revision-watcher", func() { configRevisionLoop(stopCh) })
		log.Printf("[ConfigRevision] 配置修订号对账已启动 - interval=%v", ConfigRevisionPollInterval)
	})
}

// StopConfigRevisionWatcher 停止配置修订号对账（可重复调用）。
func StopConfigRevisionWatcher() {
	configRevisionStopOnce.Do(func() {
		if configRevisionStopCh != nil {
			close(configRevisionStopCh)
		}
	})
}

func configRevisionLoop(stop <-chan struct{}) {
	ticker := time.NewTicker(ConfigRevisionPollInterval)
	defer ticker.Stop()
	var lastLog time.Time
	for {
		select {
		case <-stop:
			log.Printf("[ConfigRevision] 配置修订号对账已停止")
			return
		case <-ticker.C:
			if _, err := SyncConfigRevision(); err != nil {
				// 管理库不可用时跳过本轮，下次成功后再刷新；限制日志频率避免刷屏
				if time.Since(lastLog) >= time.Minute {
					log.Printf("[ConfigRevision] 对账失败（将自动重试）- err=%v", err)
					lastLog = time.Now()
				}
			}
		}
	}
}
