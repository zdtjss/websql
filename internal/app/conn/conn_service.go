package conn

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"websql/internal/pkg/dbaccess"

	"websql/internal/app/admin"
	"websql/internal/config"
	"websql/internal/database"
	"websql/internal/logger"
	"websql/internal/pkg/crypto"
	"websql/internal/pkg/lazyinit"
	"websql/internal/pkg/mask"
	"websql/internal/pkg/safego"

	"github.com/jmoiron/sqlx"
)

// ConnService 封装连接管理的业务逻辑：连接测试、权限校验、配置转换等
type ConnService interface {
	SaveConn(cfg *ConnCfg) (*ConnCfg, error)
	GetConnWithReason(id, authorization string) (*sqlx.DB, error)
	TestDbConn(cfg *ConnCfg) (string, string, string, error)
	DeleteConn(id string)
	ListConn(parentId string, userPower *admin.UserPower) []*Tree
	ListConn2(name, parentId string, page, pageSize int) ([]ConnCfg, int, error)
	ListConnBase() ([]*ConnCfgBase, error)
	ListUserConn(userPower *admin.UserPower) ([]UserConnDTO, error)
	FilterTablesByPermission(tables []*Table, connId, schema string, userPower *admin.UserPower) []*Table
	GetConn(id, authorization string) *sqlx.DB
	GetConnNoCheck(connId string) *sqlx.DB
}

type connService struct {
	repo ConnRepo
}

// NewConnService 创建 ConnService 实例
func NewConnService(repo ConnRepo) ConnService {
	return &connService{repo: repo}
}

// 默认实例：lazyinit.Holder 替代散落的 sync.Once + 包级变量模式。
var defaultConn = &lazyinit.Holder[ConnService]{}

func getDefaultConn() ConnService {
	return defaultConn.Get(func() ConnService {
		return NewConnService(NewConnRepo(dbaccess.Get()))
	})
}

// 连接相关错误，HTTP 处理函数通过 errors.Is 判断
var (
	ErrConnOpenFailed    = errors.New("连接失败，无法打开数据库")
	ErrConnPingFailed    = errors.New("连接失败，请检查数据库配置")
	ErrConnNameEmpty     = errors.New("连接名称不能为空")
	ErrConnNameDuplicate = errors.New("同目录下已存在同名连接")
	// ErrConnParentNotFound 所属目录未落库（如前端未保存的临时目录）或被删除。
	// 必须拒绝保存：否则 t_conn.parent_id 悬空，经典视图按目录匹配时该连接不可见。
	ErrConnParentNotFound = errors.New("所属目录不存在，请先保存目录后再保存连接")
	// ErrConnMaxOpenInvalid 连接级最大连接数必须为非负整数（0 表示跟随全局配置）。
	ErrConnMaxOpenInvalid = errors.New("最大连接数不能为负数")
)

// connOpenError 保留 errors.Is(err, ErrConnOpenFailed) 语义，
// 同时把面向用户的友好文案（不含驱动原文、主机名、账号）作为 Error()。
type connOpenError struct{ msg string }

func (e *connOpenError) Error() string { return e.msg }

func (e *connOpenError) Is(target error) bool { return target == ErrConnOpenFailed }

func newConnOpenError(err error) error {
	return &connOpenError{msg: connErrMessage(err)}
}

// connErrMessage 把连接错误转为面向用户的提示；驱动原文只进服务端日志。
func connErrMessage(err error) string {
	if err == nil {
		return ErrConnPingFailed.Error()
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "access denied"), strings.Contains(msg, "1045"), strings.Contains(msg, "ora-01017"):
		return "连接失败：用户名或口令错误"
	case strings.Contains(msg, "unknown database"), strings.Contains(msg, "1049"):
		return "连接失败：数据库不存在"
	case strings.Contains(msg, "connection refused"), strings.Contains(msg, "no such host"),
		strings.Contains(msg, "i/o timeout"), strings.Contains(msg, "dial tcp"), strings.Contains(msg, "network"):
		return "连接失败：无法连接数据库主机，请检查地址与端口"
	case strings.Contains(msg, "1251"), strings.Contains(msg, "plugin"), strings.Contains(msg, "authentication"):
		return "连接失败：认证方式不兼容，请检查账号认证插件"
	default:
		return "连接失败，请检查连接配置（详情见服务端日志）"
	}
}

// connCfgCacheTTL 连接配置短缓存有效期：GetConnWithReason 几乎被所有 SQL/元数据接口调用，
// 短缓存可消除每次请求的管理库查询；SaveConn/DeleteConn 时主动失效。
const connCfgCacheTTL = 30 * time.Second

type connCfgCacheEntry struct {
	cfg       ConnCfg
	expiresAt time.Time
}

var connCfgCache = struct {
	sync.RWMutex
	m map[string]*connCfgCacheEntry
}{m: make(map[string]*connCfgCacheEntry)}

// loadConnCfg 读取连接配置（带 30s 进程内缓存，缓存前已完成口令解密）。
func loadConnCfg(repo ConnRepo, id string) ([]ConnCfg, error) {
	if id == "" {
		return []ConnCfg{}, nil
	}
	now := time.Now()
	connCfgCache.RLock()
	entry, ok := connCfgCache.m[id]
	connCfgCache.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		return []ConnCfg{entry.cfg}, nil
	}

	cfgList, err := repo.FindConnByIdWithParent(id)
	if err != nil || len(cfgList) == 0 {
		return cfgList, err
	}
	cfg := cfgList[0]
	pwd := ""
	if cfg.Pwd != nil && cfg.DbType != "sqlite" {
		decoded, decErr := crypto.AESDecode(*cfg.Pwd)
		if decErr != nil {
			logger.Errorf("连接密码解密失败 id=%s: %v", id, decErr)
		} else {
			pwd = decoded
		}
	}
	cfg.Pwd = &pwd
	// 连接级连接池上限存于 t_system_config，随配置一起缓存，修改保存时会失效缓存
	cfg.MaxOpenConns = GetConnMaxOpenConns(id)
	connCfgCache.Lock()
	connCfgCache.m[id] = &connCfgCacheEntry{cfg: cfg, expiresAt: now.Add(connCfgCacheTTL)}
	connCfgCache.Unlock()
	return []ConnCfg{cfg}, nil
}

func invalidateConnCfgCache(id string) {
	if id == "" {
		return
	}
	connCfgCache.Lock()
	delete(connCfgCache.m, id)
	connCfgCache.Unlock()
}

// metaCacheInvalidator 由 dbops 包注册（conn → dbops 直引会形成循环依赖）。
// 连接目标变更后必须失效表元数据缓存，否则 5 分钟内仍会返回旧库的主键/注释。
var metaCacheInvalidator func(connId string)

// SetMetaCacheInvalidator 注册表元数据缓存失效回调。
func SetMetaCacheInvalidator(fn func(connId string)) {
	metaCacheInvalidator = fn
}

func invalidateConnMetaCache(connID string) {
	if metaCacheInvalidator != nil && connID != "" {
		metaCacheInvalidator(connID)
	}
}

// strPtr 安全解引用可空字符串字段。
func strPtr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// connTargetChanged 判断是否需要重建连接池：只比较影响物理连接的字段。
// 名称/分组/默认 schema 变化不需要重连；本次提交带了口令则视为目标变更。
func connTargetChanged(old, cur *ConnCfg) bool {
	if old == nil || cur == nil {
		return true
	}
	if old.DbType != cur.DbType || strPtr(old.Url) != strPtr(cur.Url) ||
		strPtr(old.User) != strPtr(cur.User) || strPtr(old.Charset) != strPtr(cur.Charset) {
		return true
	}
	return cur.Pwd != nil && *cur.Pwd != ""
}

// SaveConn 保存连接配置，返回保存后的配置（不含密码）
func (s *connService) SaveConn(cfg *ConnCfg) (*ConnCfg, error) {
	// 名称必填且同目录唯一：树/权限树只展示名称，同名连接无法区分。
	name := strings.TrimSpace(strPtr(cfg.Name))
	if name == "" {
		return nil, ErrConnNameEmpty
	}
	cfg.Name = &name
	if cfg.MaxOpenConns < 0 {
		return nil, ErrConnMaxOpenInvalid
	}
	// 所属目录必须已落库：连接管理页新增目录时前端先用临时节点（temp_node_*），
	// 目录未保存就把连接存进去会让 parent_id 悬空，经典视图将看不到该连接。
	if parentID := strings.TrimSpace(cfg.ParentId.String()); parentID != "" {
		dirCount, dirErr := s.repo.CountDirById(parentID)
		if dirErr != nil {
			log.Printf("[SaveConn] 校验所属目录失败 - err=%v\n", dirErr)
			return nil, dirErr
		}
		if dirCount == 0 {
			return nil, ErrConnParentNotFound
		}
	}
	count, err := s.repo.CountConnByName(name, cfg.ParentId.String(), cfg.Id)
	if err != nil {
		log.Printf("[SaveConn] 校验连接名称失败 - err=%v\n", err)
		return nil, err
	}
	if count > 0 {
		return nil, ErrConnNameDuplicate
	}

	// 目标变更检测需要在更新前读取旧配置（仅用于判断是否需要重建连接池）
	dsnChanged := true
	oldMaxOpen := 0
	if cfg.Id != "" {
		oldMaxOpen = GetConnMaxOpenConns(cfg.Id)
		if oldList, oldErr := s.repo.FindConnById(cfg.Id); oldErr == nil && len(oldList) > 0 {
			dsnChanged = connTargetChanged(&oldList[0], cfg)
		}
	}
	// 连接级最大连接数变更（含改回 0 跟随全局）时重建连接池，确保新上限立即生效
	maxOpenChanged := cfg.MaxOpenConns != oldMaxOpen
	// 回填已存口令必须放在 dsnChanged 判断之后：否则「只改名」会被误判为目标变更而重建连接池
	s.fillSecretsFromStore(cfg)

	// 保存前用一次性连接校验：不进共享池，避免未保存的连接互相串池，
	// 也避免保存动作把别人正在使用的连接关掉。
	dbParam := ConvertToDBParam(cfg)
	var closeEphemeral func()
	if cfg.SSH != nil {
		// 新建/编辑时可能刚改过 SSH 配置，先用临时隧道验证（不依赖已保存的配置）
		forwarded, closeFn, tunnelErr := OpenEphemeralTunnel(cfg.SSH, cfg.DbType, strPtr(cfg.Url))
		if tunnelErr != nil {
			log.Printf("[SaveConn] SSH 隧道建立失败 - name=%s, err=%s\n", strPtr(cfg.Name), mask.MaskSecret(tunnelErr.Error()))
			return nil, newConnOpenError(tunnelErr)
		}
		dbParam.Url = forwarded
		closeEphemeral = closeFn
	} else if cfg.Id != "" {
		// 未改 SSH 配置但已有已保存的跳板机：用已存配置建链
		resolved, tunnelErr := ResolveConnURL(cfg.Id, cfg.DbType, strPtr(cfg.Url))
		if tunnelErr != nil {
			log.Printf("[SaveConn] SSH 隧道建立失败 - id=%s, err=%s\n", cfg.Id, mask.MaskSecret(tunnelErr.Error()))
			return nil, newConnOpenError(tunnelErr)
		}
		dbParam.Url = resolved
	}
	if closeEphemeral != nil {
		defer closeEphemeral()
	}
	var dbSchema, dbVersion, actualDbType string
	err = database.WithTempConn(dbParam, func(db *sqlx.DB) error {
		dbSchema, dbVersion, actualDbType = GetDbVersionAndSchema(db, cfg.DbType)
		return nil
	})
	if err != nil {
		log.Printf("[SaveConn] 连接校验失败 - name=%s, dbType=%s, err=%s\n", strPtr(cfg.Name), cfg.DbType, mask.MaskSecret(err.Error()))
		return nil, newConnOpenError(err)
	}
	// 自动修正 dbType：用户在前端可能误选 MySQL/MariaDB，这里根据 VERSION() 实际值修正
	cfg.DbType = actualDbType

	var savedId string
	if cfg.Id == "" {
		var insertErr error
		savedId, insertErr = s.repo.InsertConn(cfg, dbSchema, dbVersion)
		if insertErr != nil {
			log.Printf("[SaveConn] 新增连接失败 - err=%v\n", insertErr)
			return nil, insertErr
		}
	} else {
		savedId = cfg.Id
		var updateErr error
		if cfg.Pwd == nil || *cfg.Pwd == "" {
			updateErr = s.repo.UpdateConn(cfg, dbSchema, dbVersion)
		} else {
			updateErr = s.repo.UpdateConnWithPwd(cfg, dbSchema, dbVersion)
		}
		if updateErr != nil {
			log.Printf("[SaveConn] 更新连接失败 - id=%s, err=%v\n", savedId, updateErr)
			return nil, updateErr
		}
	}

	// 配置已变更：元数据缓存与连接配置短缓存必须失效；仅当连接目标或连接池上限变化时才延迟替换连接池，
	// 避免「只改个名称」就把在途查询打断。
	invalidateConnCfgCache(savedId)
	invalidateConnMetaCache(savedId)
	if dsnChanged || maxOpenChanged {
		database.CloseConnLater(savedId, 3*time.Second)
	}
	// 只读标记、SSH 配置与连接级连接池上限单独持久化（不落在 t_conn，无需迁移）
	if err := SetReadOnly(savedId, cfg.ReadOnly); err != nil {
		log.Printf("[SaveConn] 保存只读标记失败 - id=%s, err=%v\n", savedId, err)
	}
	if err := SetConnMaxOpenConns(savedId, cfg.MaxOpenConns); err != nil {
		log.Printf("[SaveConn] 保存连接池最大连接数失败 - id=%s, err=%v\n", savedId, err)
	}
	if err := SaveSSHConfig(savedId, cfg.SSH); err != nil {
		log.Printf("[SaveConn] 保存 SSH 配置失败 - id=%s, err=%v\n", savedId, err)
		return nil, fmt.Errorf("保存 SSH 配置失败: %w", err)
	}

	saved, err := s.repo.FindConnByIdWithParent(savedId)
	if err != nil {
		return nil, err
	}
	// 内置管理员的数据权限由连接清单动态生成，连接变更后必须失效权限缓存，
	// 否则最长 5 分钟内管理员看不到新连接。
	admin.InvalidateAllAuthCache()
	if len(saved) > 0 {
		saved[0].Pwd = nil
		// 回填本次保存的连接池上限，前端据此更新节点缓存，再次编辑时不会显示为默认值
		saved[0].MaxOpenConns = cfg.MaxOpenConns
		return &saved[0], nil
	}
	return nil, nil
}

// fillSecretsFromStore 用管理库中已保存的口令补齐请求里缺省的口令字段。
//
// 口令永不下发前端（ListConn2 返回前已把 Pwd 置空），编辑已有连接时前端「留空」的语义是
// 不修改口令。若测试/保存直接拿空口令建连接，数据库必然拒绝（表现为「用户名或口令错误」），
// 因此按 id 回查库内密文并解密回填；请求自带口令（用户重新输入）时以请求为准。
func (s *connService) fillSecretsFromStore(cfg *ConnCfg) {
	if cfg == nil || cfg.Id == "" {
		return
	}
	cfgList, err := s.repo.FindConnById(cfg.Id)
	if err != nil || len(cfgList) == 0 {
		return
	}
	if (cfg.Pwd == nil || *cfg.Pwd == "") && cfgList[0].Pwd != nil && *cfgList[0].Pwd != "" {
		if plain, decErr := crypto.AESDecode(*cfgList[0].Pwd); decErr == nil {
			cfg.Pwd = &plain
		} else {
			log.Printf("[ConnService] 连接口令解密失败 - id=%s, err=%v\n", cfg.Id, decErr)
		}
	}
	// SSH 口令/私钥口令同样不下发前端，仅在请求未带口令时沿用已存值
	if cfg.SSH == nil {
		return
	}
	if old := LoadSSHConfig(cfg.Id); old != nil {
		if cfg.SSH.Password == "" {
			cfg.SSH.Password = old.Password
		}
		if cfg.SSH.KeyPassphrase == "" {
			cfg.SSH.KeyPassphrase = old.KeyPassphrase
		}
	}
}

// TestDbConn 测试数据库连接，返回版本、schema 和实际数据库类型信息
func (s *connService) TestDbConn(cfg *ConnCfg) (string, string, string, error) {
	// 已保存连接的「测试」（树节点按钮/编辑框留空口令）必须用库内口令测试
	s.fillSecretsFromStore(cfg)
	// 一次性连接：测试永远不会复用到其他（尤其是其他未保存连接的）连接池，
	// 也避免测试连接长期占用池与健康检查 goroutine。
	dbParam := ConvertToDBParam(cfg)
	var closeEphemeral func()
	if cfg.SSH != nil {
		forwarded, closeFn, tunnelErr := OpenEphemeralTunnel(cfg.SSH, cfg.DbType, strPtr(cfg.Url))
		if tunnelErr != nil {
			log.Printf("[TestDbConn] SSH 隧道建立失败 - dbType=%s, err=%s\n", cfg.DbType, mask.MaskSecret(tunnelErr.Error()))
			return "", "", "", newConnOpenError(tunnelErr)
		}
		dbParam.Url = forwarded
		closeEphemeral = closeFn
		defer closeEphemeral()
	} else if cfg.Id != "" {
		resolved, tunnelErr := ResolveConnURL(cfg.Id, cfg.DbType, strPtr(cfg.Url))
		if tunnelErr != nil {
			return "", "", "", newConnOpenError(tunnelErr)
		}
		dbParam.Url = resolved
	}
	var dbSchema, dbVersion, actualDbType string
	err := database.WithTempConn(dbParam, func(db *sqlx.DB) error {
		if pingErr := db.Ping(); pingErr != nil {
			return pingErr
		}
		dbSchema, dbVersion, actualDbType = GetDbVersionAndSchema(db, cfg.DbType)
		return nil
	})
	if err != nil {
		log.Printf("[TestDbConn] 数据库连接失败 - dbType=%s, err=%s\n", cfg.DbType, mask.MaskSecret(err.Error()))
		return "", "", "", newConnOpenError(err)
	}
	return dbSchema, dbVersion, actualDbType, nil
}

// DeleteConn 删除连接配置
// 原实现忽略删除错误，保持一致
func (s *connService) DeleteConn(id string) {
	invalidateConnCfgCache(id)
	_ = s.repo.DeleteConn(id)
	// 同步清理只读标记、连接池配置与 SSH 配置（含隧道），避免 id 复用时继承旧设置
	DeleteReadOnlyFlag(id)
	DeleteConnPoolConfig(id)
	DeleteSSHConfig(id)
	// 连接删除后管理员的全量权限视图需要立即刷新
	admin.InvalidateAllAuthCache()
}

// ListConn 按父节点查询连接列表并构建树节点
func (s *connService) ListConn(parentId string, userPower *admin.UserPower) []*Tree {
	cfgList, err := s.repo.FindConnList(parentId, userPower)
	if err != nil || cfgList == nil {
		return nil
	}
	tree := make([]*Tree, len(cfgList))
	for i, cfg := range cfgList {
		label := ""
		if cfg.Name != nil {
			label = *cfg.Name
		}
		tree[i] = &Tree{Label: label, Id: cfg.Id, Type: TREE_NODE_TYPE_CONN}
	}
	return tree
}

// ListConn2 分页查询连接列表，并补充只读标记与 SSH 配置（不含口令）
func (s *connService) ListConn2(name, parentId string, page, pageSize int) ([]ConnCfg, int, error) {
	offset := (page - 1) * pageSize
	list, total, err := s.repo.FindConnList2(name, parentId, pageSize, offset)
	if err != nil {
		return nil, 0, err
	}
	maxOpenMap := loadConnMaxOpenConnsMap()
	for i := range list {
		list[i].ReadOnly = IsReadOnly(list[i].Id)
		list[i].MaxOpenConns = maxOpenMap[list[i].Id]
		if sshCfg := LoadSSHConfig(list[i].Id); sshCfg != nil {
			safe := *sshCfg
			safe.Password = ""
			safe.KeyPassphrase = ""
			list[i].SSH = &safe
		}
	}
	return list, total, nil
}

// ListConnBase 查询连接基础列表
func (s *connService) ListConnBase() ([]*ConnCfgBase, error) {
	return s.repo.FindConnBaseList()
}

// ListUserConn 查询用户有权限的连接列表
func (s *connService) ListUserConn(userPower *admin.UserPower) ([]UserConnDTO, error) {
	return s.repo.FindUserConnList(userPower)
}

// FilterTablesByPermission 按权限过滤表列表
func (s *connService) FilterTablesByPermission(tables []*Table, connId, schema string, userPower *admin.UserPower) []*Table {
	if config.IsLocalMode() {
		return tables
	}
	if userPower == nil || len(userPower.Power) == 0 {
		return []*Table{}
	}

	powerDetails := admin.FindUserPowerDetails(userPower.UserId)
	if len(powerDetails) == 0 {
		return []*Table{}
	}

	// 一次解析角色权限，避免每张表重复 GroupPowerDetailsByRole + ResolveRolePermissions
	byRole := admin.GroupPowerDetailsByRole(powerDetails, connId)
	resolved := make([]*admin.RolePermResult, 0, len(byRole))
	for _, roleDetails := range byRole {
		resolved = append(resolved, admin.ResolveRolePermissions(roleDetails))
	}

	filtered := make([]*Table, 0, len(tables))
	for _, table := range tables {
		hasAccess := false
		for _, rolePerm := range resolved {
			if rolePerm.CanAccessTable(schema, table.Name) {
				hasAccess = true
				break
			}
		}
		if hasAccess {
			filtered = append(filtered, table)
		}
	}

	return filtered
}

// 连接获取失败原因。调用方据此区分 403/404/500，避免把越权伪装成“连接不可用”。
var (
	ErrConnNotFound     = errors.New("连接不存在")
	ErrConnNoPermission = errors.New("无权访问该连接")
	ErrConnUnavailable  = errors.New("连接不可用，请检查连接配置或稍后重试")
)

// GetConn 获取数据库连接（带权限校验）。失败时返回 nil，仅供无需区分原因的调用方使用。
func (s *connService) GetConn(id string, authorization string) *sqlx.DB {
	db, _ := s.GetConnWithReason(id, authorization)
	return db
}

// GetConnWithReason 获取数据库连接并返回可区分的失败原因。
func (s *connService) GetConnWithReason(id string, authorization string) (*sqlx.DB, error) {
	userPower := admin.GetUserPower(authorization)
	if !config.IsLocalMode() {
		if !admin.CheckConnAccess(userPower, id) {
			logger.Errorf("无权访问连接: %s", id)
			return nil, ErrConnNoPermission
		}
	}
	cfgList, err := loadConnCfg(s.repo, id)
	if err != nil {
		logger.Errorf("查询连接配置失败 id=%s: %v", id, err)
		return nil, ErrConnUnavailable
	}
	if len(cfgList) == 0 {
		logger.Errorf("连接配置不存在: %s", id)
		return nil, ErrConnNotFound
	}

	cfg := cfgList[0]
	// SSH 隧道：配置了跳板机时把连接串换成本地转发地址；失败则拒绝连接（不回退直连）
	rawURL := ""
	if cfg.Url != nil {
		rawURL = *cfg.Url
	}
	resolvedURL, tunnelErr := ResolveConnURL(id, cfg.DbType, rawURL)
	if tunnelErr != nil {
		logger.Errorf("SSH 隧道建立失败 id=%s: %v", id, tunnelErr)
		return nil, ErrConnUnavailable
	}
	cfg.Url = &resolvedURL

	db, err := database.GetConn(ConvertToDBParam(&cfg))
	if err != nil {
		logger.Errorf("数据库连接创建失败: %s: %v", id, err)
		return nil, ErrConnUnavailable
	}
	return db, nil
}

// GetConnNoCheck 获取数据库连接（不带权限校验）
func (s *connService) GetConnNoCheck(connId string) *sqlx.DB {
	if connId == "" {
		return nil
	}

	cfgList, err := loadConnCfg(s.repo, connId)
	if err != nil || len(cfgList) == 0 {
		logger.PrintErr(err)
		return nil
	}

	cfg := cfgList[0]
	url := strPtr(cfg.Url)

	resolvedURL, tunnelErr := ResolveConnURL(connId, cfg.DbType, url)
	if tunnelErr != nil {
		logger.Errorf("SSH 隧道建立失败 id=%s: %v", connId, tunnelErr)
		return nil
	}

	param := ConvertToDBParam(&cfg)
	param.Url = resolvedURL
	db, err := database.GetConn(param)
	if err != nil {
		logger.Errorf("数据库连接创建失败: %s: %v", connId, err)
		return nil
	}
	return db
}

// ConvertToDBParam 将 ConnCfg 转换为 database.DBParam
func ConvertToDBParam(cfg *ConnCfg) *database.DBParam {
	dbSchema := ""
	if cfg.DbSchema != nil {
		dbSchema = *cfg.DbSchema
	}
	dbVersion := ""
	if cfg.DbVersion != nil {
		dbVersion = *cfg.DbVersion
	}
	name := ""
	if cfg.Name != nil {
		name = *cfg.Name
	}
	user := ""
	if cfg.User != nil {
		user = *cfg.User
	}
	pwd := ""
	if cfg.Pwd != nil {
		pwd = *cfg.Pwd
	}
	url := ""
	if cfg.Url != nil {
		url = *cfg.Url
	}
	dirName := ""
	if cfg.ParentName != nil {
		dirName = *cfg.ParentName
	}
	return &database.DBParam{
		Id: cfg.Id, Name: name, DbType: cfg.DbType, User: user, Pwd: pwd, Url: url,
		DbSchema: dbSchema, DbVersion: dbVersion, DirName: dirName,
		MaxOpenConns: cfg.MaxOpenConns,
	}
}

// GetDbVersionAndSchema 获取数据库版本和 schema 信息，并自动修正 dbType。
// 对于 MySQL/MariaDB，通过 SELECT VERSION() 返回值判断真实数据库类型：
//   - 返回值包含 "MariaDB" 则为 MariaDB
//   - 否则视为 MySQL
//
// 这样即使用户在前端误选了 MySQL/MariaDB，保存时也会自动修正为正确的类型；
// 概览等需要数据库官方类型/版本的场景复用同一实现。
func GetDbVersionAndSchema(db *sqlx.DB, dbType string) (string, string, string) {
	var versionSQL string
	var schemaSQL string

	switch dbType {
	case "mysql", "mariadb":
		versionSQL = "SELECT VERSION()"
		schemaSQL = "SELECT DATABASE()"
	case "oracle":
		versionSQL = "SELECT BANNER FROM V$VERSION WHERE ROWNUM = 1"
		schemaSQL = "SELECT SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') FROM DUAL"
	case "sqlite":
		versionSQL = "SELECT SQLITE_VERSION()"
	default:
		versionSQL = "SELECT VERSION()"
		schemaSQL = "SELECT DATABASE()"
	}

	version := ""
	schema := ""
	actualDbType := dbType

	if err := db.Get(&version, versionSQL); err != nil {
		log.Printf("[getDbVersionAndSchema] 获取版本失败 - dbType=%s, err=%v\n", dbType, err)
		version = ""
	}

	// 通过 VERSION() 返回值区分 MySQL 与 MariaDB
	if dbType == "mysql" || dbType == "mariadb" {
		if strings.Contains(strings.ToUpper(version), "MARIADB") {
			actualDbType = "mariadb"
		} else {
			actualDbType = "mysql"
		}
	}

	if dbType == "sqlite" {
		schema = "main"
	} else if err := db.Get(&schema, schemaSQL); err != nil {
		log.Printf("[getDbVersionAndSchema] 获取schema失败 - dbType=%s, err=%v\n", dbType, err)
		schema = ""
	}

	return schema, version, actualDbType
}

var oracleVersionBackfillOnce sync.Once

// StartOracleVersionBackfill 在后台补写 db_version 为空的 Oracle 连接版本。
//
// 版本是方言选择的依据（如 Oracle 12c 前后的 FETCH/ROWNUM）；版本探测上线前
// 保存的连接 db_version 一直为空。补写失败只记日志，不影响启动与查询。
func StartOracleVersionBackfill() {
	oracleVersionBackfillOnce.Do(func() {
		safego.GoWithName("conn-version-backfill", func() {
			// 让迁移、连接初始化等启动关键路径先完成。
			time.Sleep(3 * time.Second)
			backfillOracleVersions()
		})
	})
}

func backfillOracleVersions() {
	db := dbaccess.GetOrNil()
	if db == nil {
		return
	}
	var ids []string
	if err := db.Select(&ids, "select id from t_conn where lower(db_type) = 'oracle' and (db_version is null or trim(db_version) = '')"); err != nil {
		log.Printf("[ConnVersionBackfill] 查询待补写连接失败 - err=%v\n", err)
		return
	}
	if len(ids) == 0 {
		return
	}
	log.Printf("[ConnVersionBackfill] 开始补写 Oracle 连接版本 - count=%d\n", len(ids))
	updated := 0
	for _, connID := range ids {
		version, err := detectOracleVersion(connID)
		if err != nil {
			log.Printf("[ConnVersionBackfill] 探测失败 - connId=%s, err=%s\n", connID, mask.MaskSecret(err.Error()))
			continue
		}
		if strings.TrimSpace(version) == "" {
			continue
		}
		res, err := db.Exec("update t_conn set db_version = ? where id = ? and (db_version is null or trim(db_version) = '')", version, connID)
		if err != nil {
			log.Printf("[ConnVersionBackfill] 写入失败 - connId=%s, err=%v\n", connID, err)
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			updated++
		}
	}
	log.Printf("[ConnVersionBackfill] 补写完成 - updated=%d\n", updated)
}

// detectOracleVersion 用一次性连接读取 V$VERSION，避免污染共享连接池。
func detectOracleVersion(connID string) (string, error) {
	cfg, err := GetConnCfgWithPwd(connID)
	if err != nil {
		return "", err
	}
	dbParam := ConvertToDBParam(cfg)
	// 后台任务：连接不可达时也不能长时间占用启动资源。
	dbParam.ConnectTimeoutSec = 8
	dbParam.QueryTimeoutSec = 10

	resolved, err := ResolveConnURL(connID, cfg.DbType, strPtr(cfg.Url))
	if err != nil {
		return "", err
	}
	dbParam.Url = resolved

	var version string
	err = database.WithTempConn(dbParam, func(db *sqlx.DB) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if pingErr := db.PingContext(ctx); pingErr != nil {
			return pingErr
		}
		return db.GetContext(ctx, &version, "SELECT BANNER FROM V$VERSION WHERE ROWNUM = 1")
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(version), nil
}

func checkPowerByParam(powerDetails []*admin.PowerDetail, param *admin.PowerCheckParam) bool {
	byRole := admin.GroupPowerDetailsByRole(powerDetails, param.ConnId)

	for _, roleDetails := range byRole {
		if checkPowerByParamForRole(roleDetails, param) {
			return true
		}
	}

	return false
}

func checkPowerByParamForRole(roleDetails []*admin.PowerDetail, param *admin.PowerCheckParam) bool {
	r := admin.ResolveRolePermissions(roleDetails)
	if param.ColumnName != "" {
		return r.CanAccessColumn(param.SchemaName, param.TableName, param.ColumnName)
	}
	if param.TableName != "" {
		return r.CanAccessTable(param.SchemaName, param.TableName)
	}
	return r.CanAccessSchema(param.SchemaName)
}

// ===== 向后兼容的包级别委托函数 =====
// 这些函数被其他包调用，保持原有签名不变，委托到 getDefaultConn()。

func ListConn(parentId string, userPower *admin.UserPower) []*Tree {
	return getDefaultConn().ListConn(parentId, userPower)
}

func FilterTablesByPermission(tables []*Table, connId, schema string, userPower *admin.UserPower) []*Table {
	return getDefaultConn().FilterTablesByPermission(tables, connId, schema, userPower)
}

func GetConn(id string, authorization string) *sqlx.DB {
	return getDefaultConn().GetConn(id, authorization)
}

// GetConnWithReason 导出版本：返回可区分的失败原因。
func GetConnWithReason(id string, authorization string) (*sqlx.DB, error) {
	return getDefaultConn().GetConnWithReason(id, authorization)
}

// GetUserConnIds 获取用户有权限的所有连接 ID 列表
func GetUserConnIds(authorization string) []string {
	userPower := admin.GetUserPower(authorization)
	conns, err := getDefaultConn().ListUserConn(userPower)
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(conns))
	for _, c := range conns {
		if c.ConnId != "" {
			ids = append(ids, c.ConnId)
		}
	}
	return ids
}

func GetConnNoCheck(connId string) *sqlx.DB {
	return getDefaultConn().GetConnNoCheck(connId)
}

// GetConnDefaultSchema 获取连接配置中保存的默认 schema（db_schema 字段）
func GetConnDefaultSchema(connId string) string {
	if connId == "" {
		return ""
	}
	repo := NewConnRepo(dbaccess.Get())
	cfgList, err := repo.FindConnById(connId)
	if err != nil || len(cfgList) == 0 {
		return ""
	}
	if cfgList[0].DbSchema != nil {
		return *cfgList[0].DbSchema
	}
	return ""
}

// GetConnInfo 返回连接名和默认 schema（db_schema 字段），用于审计日志等场景。
// 连接不存在或字段为空时对应返回空字符串。
func GetConnInfo(connId string) (name, schema string) {
	if connId == "" {
		return "", ""
	}
	// 管理库未初始化时返回空（审计/日志等旁路调用不得 panic 中断业务）
	db := dbaccess.GetOrNil()
	if db == nil {
		return "", ""
	}
	repo := NewConnRepo(db)
	cfgList, err := repo.FindConnById(connId)
	if err != nil || len(cfgList) == 0 {
		return "", ""
	}
	if cfgList[0].Name != nil {
		name = *cfgList[0].Name
	}
	if cfgList[0].DbSchema != nil {
		schema = *cfgList[0].DbSchema
	}
	return name, schema
}

// GetConnCfgWithPwd 返回连接的原始配置（含解密后的密码）。
//
// 仅用于「高级导出」沙箱：把连接信息注入本地 Python 子进程的环境变量，
// 使模型编写的临时代码能够以只读方式连接数据库查询。
// 【安全约定】返回值含明文密码，调用方不得写入日志、不得返回给前端或进入模型上下文。
func GetConnCfgWithPwd(connId string) (*ConnCfg, error) {
	if connId == "" {
		return nil, errors.New("connId 为空")
	}
	db := dbaccess.GetOrNil()
	if db == nil {
		return nil, errors.New("管理库未初始化")
	}
	cfgList, err := NewConnRepo(db).FindConnById(connId)
	if err != nil {
		return nil, err
	}
	if len(cfgList) == 0 {
		return nil, fmt.Errorf("连接配置不存在: %s", connId)
	}
	cfg := cfgList[0]
	pwd := ""
	if cfg.Pwd != nil && cfg.DbType != "sqlite" {
		decoded, decErr := crypto.AESDecode(*cfg.Pwd)
		if decErr != nil {
			return nil, fmt.Errorf("连接密码解密失败: %w", decErr)
		}
		pwd = decoded
	}
	cfg.Pwd = &pwd
	return &cfg, nil
}
