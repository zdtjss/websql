package permission

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"websql/internal/app/admin"
	"websql/internal/config"
)

func resolveRoleTableAccess(roleDetails []*admin.PowerDetail, schemaName, tableName string) *RoleTableAccess {
	return resolveRoleTableAccessFromPerm(admin.ResolveRolePermissions(roleDetails), schemaName, tableName)
}

// resolveRoleTableAccessFromPerm 基于已解析的角色权限视图判定表访问级别。
func resolveRoleTableAccessFromPerm(r *admin.RolePermResult, schemaName, tableName string) *RoleTableAccess {
	sp := r.BySchema[schemaName]

	// 判断该 schema 下是否存在更具体的限制（table 级或 column 级配置）
	// 如果存在，则 conn/schema 级权限降级，以具体配置为准
	schemaHasRestriction := sp != nil && sp.HasRestriction()

	if r.HasConnLevel && !schemaHasRestriction {
		return &RoleTableAccess{Level: AccessFull}
	}
	if sp != nil && sp.HasSchemaLevel && !schemaHasRestriction {
		return &RoleTableAccess{Level: AccessFull}
	}

	if sp == nil {
		return &RoleTableAccess{Level: AccessNone}
	}
	tp := sp.ByTable[tableName]
	if tp == nil {
		// 当前表没有任何配置
		// 如果有 conn/schema 级权限但 schema 下有其他表的限制，当前表不在限制列表中
		// → 不允许访问（因为限制意味着"只允许访问配置的表"）
		return &RoleTableAccess{Level: AccessNone}
	}
	// 最具体优先：如果有 column 级配置，即使同时有 table 级也以 column 级为准
	if len(tp.Columns) > 0 {
		return &RoleTableAccess{Level: AccessColumn, AllowedColumns: tp.Columns}
	}
	if tp.HasTableLevel {
		return &RoleTableAccess{Level: AccessFull}
	}
	return &RoleTableAccess{Level: AccessNone}
}

func GetTableColumnAccess(connId, schemaName, tableName, authorization string) *TableColumnAccess {
	if config.IsLocalMode() {
		return &TableColumnAccess{Level: AccessFull}
	}

	userPower := admin.GetUserPower(authorization)
	if userPower == nil {
		return &TableColumnAccess{Level: AccessNone}
	}

	// 优先查决策缓存，避免重复解析权限规则（命中即返回）
	if cached, ok := globalDecisionCache.getDecision(userPower.UserId, connId, schemaName, tableName); ok {
		return &TableColumnAccess{
			Level:          cached.level,
			AllowedColumns: copyAllowedColumns(cached.allowedCols),
		}
	}

	powerDetails := admin.FindUserPowerDetails(userPower.UserId)
	if len(powerDetails) == 0 {
		globalDecisionCache.setDecision(userPower.UserId, connId, schemaName, tableName,
			&decisionCacheEntry{level: AccessNone, allowedCols: nil})
		return &TableColumnAccess{Level: AccessNone}
	}

	byRole := admin.GroupPowerDetailsByRole(powerDetails, connId)
	resolvedByRole := resolveRolesByPerm(byRole)

	bestAccess := &TableColumnAccess{Level: AccessNone}
	for _, rolePerm := range resolvedByRole {
		roleAccess := resolveRoleTableAccessFromPerm(rolePerm, schemaName, tableName)
		if roleAccess.Level == AccessFull {
			// 命中 full 级权限，缓存并返回
			globalDecisionCache.setDecision(userPower.UserId, connId, schemaName, tableName,
				&decisionCacheEntry{level: AccessFull, allowedCols: nil})
			return &TableColumnAccess{Level: AccessFull}
		}
		if roleAccess.Level == AccessColumn {
			if bestAccess.Level == AccessNone {
				bestAccess = &TableColumnAccess{Level: AccessColumn, AllowedColumns: make(map[string]bool)}
			}
			for col := range roleAccess.AllowedColumns {
				bestAccess.AllowedColumns[col] = true
			}
		}
	}

	// 缓存决策结果（column 级保存允许列的副本，none 级保存 nil）
	var cachedCols map[string]bool
	if bestAccess.Level == AccessColumn {
		cachedCols = make(map[string]bool, len(bestAccess.AllowedColumns))
		for k, v := range bestAccess.AllowedColumns {
			cachedCols[k] = v
		}
	}
	globalDecisionCache.setDecision(userPower.UserId, connId, schemaName, tableName,
		&decisionCacheEntry{level: bestAccess.Level, allowedCols: cachedCols})

	return bestAccess
}

// copyAllowedColumns 复制缓存的允许列集合，避免外部修改污染缓存。
func copyAllowedColumns(src map[string]bool) map[string]bool {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]bool, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func GetTableAccessDowngraded(connId, schemaName, tableName, authorization string) *TableColumnAccess {
	access := GetTableColumnAccess(connId, schemaName, tableName, authorization)
	if access.Level == AccessColumn {
		access.Level = AccessFull
	}
	return access
}

func CheckTablePermission(connId, schemaName, tableName, authorization string) error {
	if config.IsLocalMode() {
		return nil
	}
	if err := admin.CheckSchemaAccess(connId, schemaName, authorization); err != nil {
		return err
	}
	return admin.CheckTableAccess(connId, schemaName, tableName, authorization)
}

// CheckTableWritePermission 校验表写权限，无权限时返回错误（避免以 panic 作为控制流）。
func CheckTableWritePermission(connId string, schemaName string, tableName string, columns []string, authorization string) error {
	if config.IsLocalMode() {
		return nil
	}
	if err := CheckTablePermission(connId, schemaName, tableName, authorization); err != nil {
		return err
	}
	if !userCanWriteTable(connId, schemaName, tableName, authorization) {
		return errors.New("当前角色禁止修改数据")
	}
	return nil
}

// userCanWriteTable 判定用户是否能写指定表：写能力与写范围必须来自同一角色。
func userCanWriteTable(connId, schemaName, tableName, authorization string) bool {
	userPower := admin.GetUserPower(authorization)
	if userPower == nil {
		return false
	}
	powerDetails := admin.FindUserPowerDetails(userPower.UserId)
	if len(powerDetails) == 0 {
		return false
	}
	byRole := admin.GroupPowerDetailsByRole(powerDetails, connId)
	writeRoleIDs := writeRoleIDsForUser(userPower.UserId, admin.FindUserRoles(userPower.UserId))
	return hasWriteCapableRoleOnConn(byRole, writeRoleIDs) &&
		checkWriteTableAccessWithRoles(byRole, writeRoleIDs, schemaName, tableName)
}

func CheckSQLFullPermission(sqlStr, connId, schema, authorization string) *SQLPermissionResult {
	analysis := AnalyzeSQL(sqlStr, schema)
	return CheckAnalysisPermission(analysis, connId, authorization)
}

// CheckBatchSQLPermission 批量检查多条 SQL 的权限，内部只查询一次用户权限数据
// 返回第一个不允许的结果，如果全部允许则返回 nil
func CheckBatchSQLPermission(sqlList []string, connId, schema, authorization string) *SQLPermissionResult {
	if config.IsLocalMode() {
		return nil
	}

	// 一次性查询用户权限信息
	userPower := admin.GetUserPower(authorization)
	if userPower == nil {
		return &SQLPermissionResult{Allowed: false, Message: "无权访问"}
	}
	powerDetails := admin.FindUserPowerDetails(userPower.UserId)
	if len(powerDetails) == 0 {
		return &SQLPermissionResult{Allowed: false, Message: "无权访问"}
	}
	byRole := admin.GroupPowerDetailsByRole(powerDetails, connId)
	resolvedByRole := resolveRolesByPerm(byRole)
	writeRoleIDs := writeRoleIDsForUser(userPower.UserId, admin.FindUserRoles(userPower.UserId))

	// 检查是否有写权限（只检查一次）
	hasWritePermission := false
	writeCheckDone := false

	for _, sqlStr := range sqlList {
		analysis := AnalyzeSQL(sqlStr, schema)

		// 写操作权限检查（延迟到第一次遇到写操作时）
		if requiresModifyPermission(analysis) {
			if !writeCheckDone {
				hasWritePermission = len(writeRoleIDs) > 0 && hasWriteCapableRoleOnConn(byRole, writeRoleIDs)
				writeCheckDone = true
			}
			if !hasWritePermission {
				log.Printf("[PermCheck] 批量写权限拒绝 - conn=%s, user=%s, sql=%s\n", connId, userPower.UserId, truncateSQL(sqlStr))
				return &SQLPermissionResult{
					Allowed: false,
					Message: "当前角色禁止修改数据，无法执行写操作",
				}
			}
			// 写范围：仅可写角色自身的数据范围参与判定
			for _, t := range analysis.WriteTables {
				if !checkWriteTableAccessResolved(resolvedByRole, writeRoleIDs, t.Schema, t.Name) {
					log.Printf("[PermCheck] 批量写表权限拒绝 - conn=%s, user=%s, table=%s\n", connId, userPower.UserId, t.Name)
					return &SQLPermissionResult{
						Allowed:      false,
						DeniedTables: []string{t.Name},
						Message:      fmt.Sprintf("无权访问表: %s", t.Name),
					}
				}
			}
		}

		// 检查读表权限
		for _, t := range analysis.ReadTables {
			if !checkTableAccessResolved(resolvedByRole, t.Schema, t.Name) {
				log.Printf("[PermCheck] 批量表权限拒绝 - conn=%s, user=%s, table=%s\n", connId, userPower.UserId, t.Name)
				return &SQLPermissionResult{
					Allowed:      false,
					DeniedTables: []string{t.Name},
					Message:      fmt.Sprintf("无权访问表: %s", t.Name),
				}
			}
		}

		// 检查写表权限（读范围也须可见）
		for _, t := range analysis.WriteTables {
			if !checkTableAccessResolved(resolvedByRole, t.Schema, t.Name) {
				log.Printf("[PermCheck] 批量表权限拒绝 - conn=%s, user=%s, table=%s\n", connId, userPower.UserId, t.Name)
				return &SQLPermissionResult{
					Allowed:      false,
					DeniedTables: []string{t.Name},
					Message:      fmt.Sprintf("无权访问表: %s", t.Name),
				}
			}
		}
	}

	return nil
}

func CheckAnalysisPermission(analysis *SQLAnalysis, connId, authorization string) *SQLPermissionResult {
	result := &SQLPermissionResult{Allowed: true}

	// 【设计说明】经典模式下不检查 WriteColumns 的列级权限。
	// 原因：用户在 SQL 编辑器中编写的 SQL 可能非常复杂（子查询、CTE、多表 JOIN、
	// 别名、表达式等），基于正则的 SQL 解析器无法可靠地判断每个字段的归属表。
	// 列级权限检查仅在大模型 Agent 模式下生效（通过 PermissionScope.IsColumnAllowed
	// 和 FilterResultColumns 实现），因为 Agent 模式有 AI 辅助的语义理解和双重防线。
	// 因此，经典模式下列级权限统一降级为表级权限（参见 GetTableAccessDowngraded）。

	if config.IsLocalMode() {
		return result
	}

	// 一次性查询用户权限详情（admin 包内已做 powerCache 缓存，通常不触发 DB 查询）
	userPower := admin.GetUserPower(authorization)
	if userPower == nil {
		result.Allowed = false
		result.Message = "无权访问"
		log.Printf("[PermCheck] 拒绝 - conn=%s, reason=用户权限为空\n", connId)
		return result
	}
	powerDetails := admin.FindUserPowerDetails(userPower.UserId)
	if len(powerDetails) == 0 {
		result.Allowed = false
		result.Message = "无权访问"
		log.Printf("[PermCheck] 拒绝 - conn=%s, user=%s, reason=权限详情为空\n", connId, userPower.UserId)
		return result
	}
	byRole := admin.GroupPowerDetailsByRole(powerDetails, connId)
	resolvedByRole := resolveRolesByPerm(byRole)
	writeRoleIDs := writeRoleIDsForUser(userPower.UserId, admin.FindUserRoles(userPower.UserId))

	// 写校验：写能力与写范围必须由「同一角色」授予。
	// 写范围只取可写角色各自的数据范围；只读角色（allow_modify=0）的数据不得进入写范围，
	// 否则「连接级只读角色 + 表级可写角色」会放大成可写全库。
	if requiresModifyPermission(analysis) {
		if len(writeRoleIDs) == 0 || !hasWriteCapableRoleOnConn(byRole, writeRoleIDs) {
			result.Allowed = false
			result.Message = "当前角色禁止修改数据，无法执行写操作"
			log.Printf("[PermCheck] 写权限拒绝 - conn=%s, user=%s, writeTables=%v, sql=%s\n",
				connId, userPower.UserId, analysis.WriteTables, truncateSQL(analysis.OriginalSQL))
			return result
		}
		for _, t := range analysis.WriteTables {
			if !checkWriteTableAccessResolved(resolvedByRole, writeRoleIDs, t.Schema, t.Name) {
				result.DeniedTables = append(result.DeniedTables, t.Name)
			}
		}
		if len(result.DeniedTables) > 0 {
			result.Allowed = false
			result.Message = fmt.Sprintf("无权访问表: %s", strings.Join(result.DeniedTables, ", "))
			log.Printf("[PermCheck] 写表权限拒绝 - conn=%s, user=%s, deniedTables=%v\n", connId, userPower.UserId, result.DeniedTables)
			return result
		}
	}

	// 检查读表权限
	for _, t := range analysis.ReadTables {
		if !checkTableAccessResolved(resolvedByRole, t.Schema, t.Name) {
			result.Allowed = false
			result.DeniedTables = append(result.DeniedTables, t.Name)
		}
	}

	// 检查写表权限
	for _, t := range analysis.WriteTables {
		if !checkTableAccessResolved(resolvedByRole, t.Schema, t.Name) {
			result.Allowed = false
			result.DeniedTables = append(result.DeniedTables, t.Name)
		}
	}

	if !result.Allowed {
		result.Message = fmt.Sprintf("无权访问表: %s", strings.Join(result.DeniedTables, ", "))
		log.Printf("[PermCheck] 表权限拒绝 - conn=%s, user=%s, deniedTables=%v\n", connId, userPower.UserId, result.DeniedTables)
		return result
	}

	return result
}

// resolveRolesByPerm 一次性完成所有角色的权限解析，供同一请求内多表判定复用，
// 避免 O(表数 × 角色数) 次重复构造权限树。
func resolveRolesByPerm(byRole map[string][]*admin.PowerDetail) map[string]*admin.RolePermResult {
	resolved := make(map[string]*admin.RolePermResult, len(byRole))
	for roleID, roleDetails := range byRole {
		resolved[roleID] = admin.ResolveRolePermissions(roleDetails)
	}
	return resolved
}

// checkTableAccessWithRoles 使用已解析的角色权限检查表访问权限（避免重复查询数据库）
func checkTableAccessWithRoles(byRole map[string][]*admin.PowerDetail, schemaName, tableName string) bool {
	return checkTableAccessResolved(resolveRolesByPerm(byRole), schemaName, tableName)
}

func checkTableAccessResolved(resolved map[string]*admin.RolePermResult, schemaName, tableName string) bool {
	for _, rolePerm := range resolved {
		roleAccess := resolveRoleTableAccessFromPerm(rolePerm, schemaName, tableName)
		// 经典模式下列级降级为表级，只要不是 AccessNone 就算有权限
		if roleAccess.Level != AccessNone {
			return true
		}
	}
	return false
}

// writeCapableRoleIDs 返回 allow_modify>0 的角色 ID 集合。
//
// 写能力与写范围必须来自同一角色：只读角色（allow_modify=0）的数据范围
// 不得因为其它角色开启写能力而变成可写。
func writeCapableRoleIDs(roles []*admin.Role) map[string]bool {
	ids := make(map[string]bool, len(roles))
	for _, role := range roles {
		if role == nil || role.AllowModify <= 0 {
			continue
		}
		ids[role.Id] = true
	}
	return ids
}

// writeRoleIDsForUser 返回可写角色 ID 集合。
//
// 内置管理员的数据权限由 adminFullPowerDetails 动态生成（RoleId 为空），
// 需要在写范围中显式纳入，避免「管理员全量读权限」因 RoleId 不匹配而失去写能力。
func writeRoleIDsForUser(userId string, roles []*admin.Role) map[string]bool {
	ids := writeCapableRoleIDs(roles)
	if len(ids) > 0 && admin.IsUserAdmin(userId) {
		ids[""] = true
	}
	return ids
}

// hasWriteCapableRoleOnConn 判断该连接上是否存在至少一个可写角色的授权记录。
func hasWriteCapableRoleOnConn(byRole map[string][]*admin.PowerDetail, writeRoleIDs map[string]bool) bool {
	for roleID := range byRole {
		if writeRoleIDs[roleID] {
			return true
		}
	}
	return false
}

// checkWriteTableAccessWithRoles 判定写表权限：只有可写角色自身的数据范围参与判定。
func checkWriteTableAccessWithRoles(byRole map[string][]*admin.PowerDetail, writeRoleIDs map[string]bool, schemaName, tableName string) bool {
	return checkWriteTableAccessResolved(resolveRolesByPerm(byRole), writeRoleIDs, schemaName, tableName)
}

func checkWriteTableAccessResolved(resolved map[string]*admin.RolePermResult, writeRoleIDs map[string]bool, schemaName, tableName string) bool {
	for roleID, rolePerm := range resolved {
		if !writeRoleIDs[roleID] {
			continue
		}
		roleAccess := resolveRoleTableAccessFromPerm(rolePerm, schemaName, tableName)
		if roleAccess.Level != AccessNone {
			return true
		}
	}
	return false
}
