package conn

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"websql/internal/pkg/dbaccess"

	"websql/internal/database"
	"websql/internal/logger"
	"websql/internal/pkg/idgen"
)

// 连接级连接池配置。
//
// 最大连接数落在管理库 t_system_config（key = conn.maxOpenConns.<connId>），
// 与只读标记 / SSH 配置保持一致，无需给 t_conn 加列，SQLite 与 MySQL 管理库都无需迁移。
// 值为 0 或未配置时使用全局配置（db.maxOpenConns，默认 20）。

const maxOpenConnsKeyPrefix = "conn.maxOpenConns."

func maxOpenConnsKey(connID string) string { return maxOpenConnsKeyPrefix + connID }

// GetConnMaxOpenConns 读取连接级最大连接数；未配置或读取失败返回 0（使用全局默认）。
func GetConnMaxOpenConns(connID string) int {
	if connID == "" {
		return 0
	}
	db := dbaccess.GetOrNil()
	if db == nil {
		return 0
	}
	var v string
	if err := db.Get(&v, "select config_value from t_system_config where config_key = ?", maxOpenConnsKey(connID)); err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// loadConnMaxOpenConnsMap 一次性读取所有连接的最大连接数配置，供连接列表批量回填，
// 避免连接数量较多时逐条查询管理库。
func loadConnMaxOpenConnsMap() map[string]int {
	db := dbaccess.GetOrNil()
	if db == nil {
		return nil
	}
	rows := []struct {
		ConfigKey   string `db:"config_key"`
		ConfigValue string `db:"config_value"`
	}{}
	if err := db.Select(&rows, "select config_key, config_value from t_system_config where config_key like ?", maxOpenConnsKeyPrefix+"%"); err != nil {
		logger.Errorf("查询连接池最大连接数配置失败: %v", err)
		return nil
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		connID := strings.TrimPrefix(row.ConfigKey, maxOpenConnsKeyPrefix)
		n, err := strconv.Atoi(strings.TrimSpace(row.ConfigValue))
		if connID == "" || err != nil || n <= 0 {
			continue
		}
		out[connID] = n
	}
	return out
}

// SetConnMaxOpenConns 持久化连接级最大连接数；0 表示跟随全局配置（删除配置项）。
func SetConnMaxOpenConns(connID string, maxOpen int) error {
	if connID == "" {
		return fmt.Errorf("连接 ID 为空")
	}
	if maxOpen < 0 {
		return fmt.Errorf("最大连接数不能为负数")
	}
	db := dbaccess.Get()
	if db == nil {
		return fmt.Errorf("管理库未初始化")
	}
	return database.RetryOnBusy(func() error {
		if _, err := db.Exec("delete from t_system_config where config_key = ?", maxOpenConnsKey(connID)); err != nil {
			return err
		}
		if maxOpen == 0 {
			return nil
		}
		_, err := db.Exec(
			"insert into t_system_config (id, config_key, config_value, config_type, remark) values (?, ?, ?, ?, ?)",
			idgen.RandomStr(), maxOpenConnsKey(connID), strconv.Itoa(maxOpen), "conn", "连接池最大连接数",
		)
		return err
	}, 3, 50*time.Millisecond)
}

// DeleteConnPoolConfig 删除连接时清理连接级连接池配置。
func DeleteConnPoolConfig(connID string) {
	if connID == "" {
		return
	}
	db := dbaccess.GetOrNil()
	if db == nil {
		return
	}
	if _, err := db.Exec("delete from t_system_config where config_key = ?", maxOpenConnsKey(connID)); err != nil {
		logger.Errorf("清理连接池配置失败 connId=%s: %v", connID, err)
	}
}
