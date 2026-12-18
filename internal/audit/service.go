package audit

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"websql/internal/pkg/dbaccess"

	"websql/internal/database"
	"websql/internal/logger"
	"websql/internal/pkg/dberr"
	"websql/internal/pkg/idgen"
	"websql/internal/pkg/safego"
)

type AuditService struct {
	config *AuditConfig
	writer *asyncWriter
	mu     sync.RWMutex
}

var instance *AuditService
var once sync.Once

func GetAuditService() *AuditService {
	once.Do(func() {
		instance = &AuditService{
			writer: newAsyncWriter(),
			config: LoadAuditConfig(),
		}
	})
	return instance
}

func (s *AuditService) ReloadConfig() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config = LoadAuditConfig()
}

func (s *AuditService) GetConfig() *AuditConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.config
}

func (s *AuditService) ShouldRecord(entry *AuditEntry) bool {
	cfg := s.GetConfig()

	if !cfg.Enabled {
		return false
	}

	switch entry.Source {
	case "agent":
		if !cfg.RecordAgentTools {
			return false
		}
	case "sqleditor":
		if !cfg.RecordSQLEditor {
			return false
		}
	}

	if auditRiskRank(entry.RiskLevel) < auditRiskRank(cfg.MinRiskLevel) {
		return false
	}

	switch auditTypeCategory(entry.SQLType) {
	case auditTypeQuery:
		return cfg.RecordQuery
	case auditTypeWrite:
		return cfg.RecordWrite
	case auditTypeDangerous:
		return cfg.RecordDangerous
	}

	return true
}

const (
	auditTypeQuery     = "query"
	auditTypeWrite     = "write"
	auditTypeDangerous = "dangerous"
)

// auditTypeCategory 将 SQLType 归类到审计配置的类型开关：
// query=只读查询、write=写操作、dangerous=高风险操作；返回空串表示不受类型开关限制（始终记录）。
// 覆盖全部已知事件类型，避免 DDL/RESTORE/SYNC/权限变更等类型绕过类型开关。
func auditTypeCategory(sqlType string) string {
	switch strings.ToUpper(strings.TrimSpace(sqlType)) {
	case "SELECT", "SHOW", "DESCRIBE", "EXPLAIN", "WITH":
		return auditTypeQuery
	case "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE", "IMPORT", "SYNC", "FS_WRITE":
		return auditTypeWrite
	case "DROP", "TRUNCATE", "ALTER", "CREATE", "DDL", "RESTORE", "PERMISSION_CHANGE", "DB_PRIVILEGE", "SHELL", "CODEGEN":
		return auditTypeDangerous
	default:
		// EXPORT（必须留痕）/PERM_DENIED/SEC_*/TOOL_RESULT_*/UNKNOWN/OTHER 等：
		// 不受 SQL 类型开关限制，仍受总开关、来源开关与最低风险等级约束。
		return ""
	}
}

// auditRiskRank 风险级别排序，避免每次 ShouldRecord 构造 map。
func auditRiskRank(level string) int {
	switch level {
	case "high":
		return 2
	case "medium":
		return 1
	default:
		return 0
	}
}

func (s *AuditService) Record(entry *AuditEntry) {
	if !s.ShouldRecord(entry) {
		return
	}

	now := time.Now()
	record := &AuditLog{
		ID:           idgen.RandomStr(),
		UserID:       entry.UserID,
		UserName:     entry.UserName,
		ConnID:       entry.ConnID,
		ConnName:     entry.ConnName,
		SchemaName:   entry.SchemaName,
		SessionID:    entry.SessionID,
		SQLText:      entry.SQLText,
		SQLType:      entry.SQLType,
		RiskLevel:    entry.RiskLevel,
		Status:       entry.Status,
		Source:       entry.Source,
		ToolName:     entry.ToolName,
		AffectedRows: entry.AffectedRows,
		ExecTimeMs:   entry.ExecTimeMs,
		ExecTime:     &now,
		ErrorMsg:     entry.ErrorMsg,
		ClientIP:     entry.ClientIP,
	}

	// 高风险事件可靠兜底：异步队列满时同步写入，避免「拒绝已作出但审计丢失」。
	// 兜底失败只记录元信息（不含 SQL 正文），并把丢弃计数暴露给运行时可观测性。
	if !s.writer.enqueue(record) && entry.RiskLevel == "high" {
		if err := s.writer.flushBatch([]*AuditLog{record}); err != nil {
			logger.Errorf("高风险审计同步兜底失败: %v", fmt.Errorf("sqlType=%s tool=%s source=%s: %w",
				record.SQLType, record.ToolName, record.Source, err))
		}
	}
}

// DroppedCount 返回因队列满被丢弃的审计记录累计条数，供运行时可观测性使用。
func (s *AuditService) DroppedCount() int64 {
	return s.writer.dropped.Load()
}

// OpContext 描述一次操作审计。
//
// 用途：SQL 编辑器与 AI Agent 之外的执行入口（权限变更、数据导入导出、
// 备份恢复、库账号/权限管理、建模正向工程等）在此之前没有审计记录，
// 导致高危操作不可追溯。调用方用 OpFromContext 构造，再调用 RecordOp。
type OpContext struct {
	Source     string // 来源标识：permission / import / export / backup / dbadmin / modeler
	ToolName   string // 操作名，如 saveTree / importXlsx / restore / grantPrivilege
	SQLType    string // 事件类型；未在 ShouldRecord 中登记的类型不受 SQL 类型开关限制（仅受总开关与最低风险级别约束）
	RiskLevel  string // low / medium / high，空值按 medium
	Status     string // success / failed，空值按 success
	UserID     string
	UserName   string
	ConnID     string
	SchemaName string
	Detail     string // 操作详情（对象名清单/SQL 文本），落库前统一经 MaskSQL 脱敏
	ErrorMsg   string
}

// RecordOp 记录一次操作审计（Record 的语义化包装：补齐默认值，避免调用方遗漏风险级别与状态）。
func (s *AuditService) RecordOp(op *OpContext) {
	if op == nil {
		return
	}
	status := op.Status
	if status == "" {
		status = "success"
	}
	risk := op.RiskLevel
	if risk == "" {
		risk = "medium"
	}
	s.Record(&AuditEntry{
		Source:     op.Source,
		ToolName:   op.ToolName,
		SQLText:    op.Detail,
		SQLType:    op.SQLType,
		RiskLevel:  risk,
		Status:     status,
		UserID:     op.UserID,
		UserName:   op.UserName,
		ConnID:     op.ConnID,
		SchemaName: op.SchemaName,
		ErrorMsg:   op.ErrorMsg,
	})
}

func (s *AuditService) Shutdown() {
	s.writer.shutdown()
}

// ─── async writer ───

type asyncWriter struct {
	ch      chan *AuditLog
	once    sync.Once
	closed  bool
	mu      sync.Mutex
	dropped atomic.Int64
}

func newAsyncWriter() *asyncWriter {
	w := &asyncWriter{
		ch: make(chan *AuditLog, 4096),
	}
	safego.GoWithName("audit-log-consumer", w.consume)
	return w
}

func (w *asyncWriter) enqueue(record *AuditLog) bool {
	// 持锁完成「closed 检查 + 非阻塞发送」：
	// 若先解锁再发送，shutdown 可能在两步之间 close(w.ch)，导致 send-on-closed panic。
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return false
	}
	sent := false
	select {
	case w.ch <- record:
		sent = true
	default:
	}
	w.mu.Unlock()

	if sent {
		return true
	}
	// 队列满：累加丢弃条数（原子计数，可观测）；
	// 首次丢弃与之后每累计 100 条告警一次，避免刷日志。
	// 告警只带元信息（toolName/userId/source），不带 SQL 正文。
	n := w.dropped.Add(1)
	if n == 1 || n%100 == 0 {
		log.Printf("[Audit] 审计日志队列已满，丢弃记录（累计 %d 条）- toolName=%s userId=%s source=%s\n",
			n, record.ToolName, record.UserID, record.Source)
	}
	return false
}

func (w *asyncWriter) shutdown() {
	w.once.Do(func() {
		w.mu.Lock()
		w.closed = true
		close(w.ch)
		w.mu.Unlock()
	})
}

func (w *asyncWriter) consume() {
	batch := make([]*AuditLog, 0, 64)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case record, ok := <-w.ch:
			if !ok {
				w.flushBatch(batch)
				return
			}
			batch = append(batch, record)
			if len(batch) >= 64 {
				w.flushBatch(batch)
				batch = batch[:0]
			}
		case <-ticker.C:
			if len(batch) > 0 {
				w.flushBatch(batch)
				batch = batch[:0]
			}
		}
	}
}

func (w *asyncWriter) flushBatch(batch []*AuditLog) error {
	if len(batch) == 0 {
		return nil
	}
	db := dbaccess.GetOrNil()
	if db == nil {
		return errors.New("审计库不可用")
	}

	err := database.RetryOnBusy(func() error {
		tx, err := db.Beginx()
		if err != nil {
			return err
		}

		insertSQL := `INSERT INTO t_audit_log (id, user_id, user_name, conn_id, conn_name, schema_name, session_id, sql_text, sql_type, risk_level, status, source, tool_name, affected_rows, exec_time_ms, exec_time, error_msg, client_ip)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
		stmt, err := tx.Preparex(insertSQL)
		if err != nil {
			tx.Rollback()
			if !dberr.IsTableNotExist(err) {
				logger.Errorf("审计日志 Prepare 失败: %v", err)
			}
			return err
		}
		defer stmt.Close()

		for _, r := range batch {
			// 落库边界二次脱敏（幂等），确保任何调用方写入的 SQL/错误文本均不落明文
			_, err := stmt.Exec(r.ID, r.UserID, r.UserName, r.ConnID, r.ConnName, r.SchemaName,
				r.SessionID, maskAuditText(r.SQLText), r.SQLType, r.RiskLevel, r.Status, r.Source, r.ToolName,
				r.AffectedRows, r.ExecTimeMs, r.ExecTime, maskAuditText(r.ErrorMsg), r.ClientIP)
			if err != nil {
				tx.Rollback()
				return err
			}
		}

		if err := tx.Commit(); err != nil {
			return err
		}
		return nil
	}, 3, 100*time.Millisecond)

	if err != nil {
		logger.Errorf("审计日志写入失败(已重试): %v", err)
	}
	return err
}

// ─── cleanup scheduler ───

func StartAuditLogCleaner() {
	safego.GoWithName("audit-log-cleaner", func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			db := dbaccess.GetOrNil()
			if db == nil {
				continue
			}
			svc := GetAuditService()
			svc.ReloadConfig()
			cfg := svc.GetConfig()
			if cfg.RetentionDays <= 0 {
				continue
			}
			cutoff := time.Now().AddDate(0, 0, -cfg.RetentionDays)
			result, err := db.Exec("DELETE FROM t_audit_log WHERE exec_time < ?", cutoff)
			if err != nil {
				log.Printf("[AuditCleaner] 清理过期日志失败 - err=%v\n", err)
				continue
			}
			if result == nil {
				continue
			}
			if n, _ := result.RowsAffected(); n > 0 {
				log.Printf("[AuditCleaner] 已清理 %d 条过期审计日志（保留 %d 天）\n", n, cfg.RetentionDays)
			}
		}
	})
}
