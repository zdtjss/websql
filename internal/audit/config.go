package audit

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"websql/internal/database"
	"websql/internal/pkg/dbaccess"
	"websql/internal/pkg/dberr"

	"websql/internal/logger"

	"github.com/jmoiron/sqlx"
)

// 配置修订号递增函数与保存后刷新钩子由 bootstrap 注入（避免 audit ↔ system 循环依赖）。
var (
	auditConfigHooksMu   sync.RWMutex
	configRevisionBumper func(tx *sqlx.Tx) error
	configSavedHook      func()
)

// SetConfigRevisionBumper 注入事务内配置修订号递增函数（与系统配置共用同一封装）。
func SetConfigRevisionBumper(fn func(tx *sqlx.Tx) error) {
	auditConfigHooksMu.Lock()
	configRevisionBumper = fn
	auditConfigHooksMu.Unlock()
}

// SetConfigSavedHook 注入审计配置保存成功后的本实例刷新钩子（统一刷新内存配置与缓存）。
func SetConfigSavedHook(fn func()) {
	auditConfigHooksMu.Lock()
	configSavedHook = fn
	auditConfigHooksMu.Unlock()
}

func LoadAuditConfig() *AuditConfig {
	cfg := &AuditConfig{
		Enabled:          true,
		RecordQuery:      false,
		RecordWrite:      true,
		RecordDangerous:  true,
		RecordAgentTools: true,
		RecordSQLEditor:  true,
		RetentionDays:    90,
		MinRiskLevel:     "low",
	}

	if dbaccess.GetOrNil() == nil {
		return cfg
	}

	if v := getConfigValue("audit.enabled"); v != "" {
		cfg.Enabled = v == "true"
	}
	if v := getConfigValue("audit.recordQuery"); v != "" {
		cfg.RecordQuery = v == "true"
	}
	if v := getConfigValue("audit.recordWrite"); v != "" {
		cfg.RecordWrite = v == "true"
	}
	if v := getConfigValue("audit.recordDangerous"); v != "" {
		cfg.RecordDangerous = v == "true"
	}
	if v := getConfigValue("audit.recordAgentTools"); v != "" {
		cfg.RecordAgentTools = v == "true"
	}
	if v := getConfigValue("audit.recordSQLEditor"); v != "" {
		cfg.RecordSQLEditor = v == "true"
	}
	if v := getConfigValue("audit.retentionDays"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.RetentionDays = n
		}
	}
	if v := getConfigValue("audit.minRiskLevel"); v != "" {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "low" || v == "medium" || v == "high" {
			cfg.MinRiskLevel = v
		}
	}

	return cfg
}

// SaveAuditConfigToDB 保存审计配置：全部键在同一事务内写入并递增配置修订号（批量只递增一次），
// 提交后刷新本实例审计配置与统一刷新钩子；其他实例随修订号对账生效。
func SaveAuditConfigToDB(cfg *AuditConfig) {
	db := dbaccess.GetOrNil()
	if db == nil {
		logger.Errorf("审计配置未保存（管理库未就绪）")
		return
	}
	type entry struct {
		key, value, remark string
	}
	entries := []entry{
		{"audit.enabled", boolToStr(cfg.Enabled), "审计日志全局开关"},
		{"audit.recordQuery", boolToStr(cfg.RecordQuery), "是否审计只读查询（SELECT/SHOW/DESCRIBE）"},
		{"audit.recordWrite", boolToStr(cfg.RecordWrite), "是否审计写操作（含 INSERT/UPDATE/DELETE/IMPORT/SYNC 等）"},
		{"audit.recordDangerous", boolToStr(cfg.RecordDangerous), "是否审计高风险操作（含 DROP/DDL/RESTORE/权限变更等）"},
		{"audit.recordAgentTools", boolToStr(cfg.RecordAgentTools), "是否审计 AI Agent 工具调用"},
		{"audit.recordSQLEditor", boolToStr(cfg.RecordSQLEditor), "是否审计 SQL 编辑器直接执行"},
		{"audit.retentionDays", strconv.Itoa(cfg.RetentionDays), "审计日志保留天数"},
		{"audit.minRiskLevel", cfg.MinRiskLevel, "最低记录风险等级（low/medium/high）"},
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
		for _, e := range entries {
			if err := upsertAuditConfigTx(tx, e.key, e.value, e.remark, now); err != nil {
				return err
			}
		}

		auditConfigHooksMu.RLock()
		bumper := configRevisionBumper
		auditConfigHooksMu.RUnlock()
		if bumper != nil {
			if bumpErr := bumper(tx); bumpErr != nil {
				// 存量库尚未执行 0013 迁移时容忍缺表
				if !dberr.IsTableNotExist(bumpErr) {
					return bumpErr
				}
				logger.Errorf("审计配置修订号递增被跳过（t_config_revision 不可用）: %v", bumpErr)
			}
		}

		if err := tx.Commit(); err != nil {
			return err
		}
		committed = true
		return nil
	}, 3, 50*time.Millisecond)
	if err != nil {
		logger.Errorf("保存审计配置失败: %v", err)
		return
	}

	auditConfigHooksMu.RLock()
	hook := configSavedHook
	auditConfigHooksMu.RUnlock()
	if hook != nil {
		hook()
	} else {
		GetAuditService().ReloadConfig()
	}
}

func upsertAuditConfigTx(tx *sqlx.Tx, key, value, remark string, now time.Time) error {
	var existID string
	err := tx.Get(&existID, "select id from t_system_config where config_key = ?", key)
	if err == nil {
		_, err = tx.Exec(
			"update t_system_config set config_value = ?, remark = ?, update_time = ? where id = ?",
			value, remark, now, existID)
		return err
	}
	if !dberr.IsNoRows(err) {
		return err
	}
	_, err = tx.Exec(
		"insert into t_system_config (id, config_key, config_value, config_type, remark, create_time, update_time) values (?, ?, ?, ?, ?, ?, ?)",
		"audit_cfg_"+key, key, value, "audit", remark, now, now)
	if err != nil && dberr.IsUniqueConstraint(err) {
		_, err = tx.Exec(
			"update t_system_config set config_value = ?, remark = ?, update_time = ? where config_key = ?",
			value, remark, now, key)
	}
	return err
}

func getConfigValue(key string) string {
	db := dbaccess.GetOrNil()
	if db == nil {
		return ""
	}
	var value string
	err := db.Get(&value, "select config_value from t_system_config where config_key = ?", key)
	if err != nil {
		return ""
	}
	return value
}

func boolToStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
