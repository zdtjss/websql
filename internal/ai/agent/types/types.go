// Package types 存放 AI Agent 各子包共享的数据结构与纯工具函数，避免子包间循环依赖。
package types

import (
	"fmt"
	"strings"
)

// ResourceRef 标识一条数据来源（连接 / Schema / 表 / 列）。
//
// 用途：
//   - 工具结果与会话消息的安全溯源（权限变更后据此重新裁决是否仍可进入模型）；
//   - 结果列脱敏时把「输出列（含别名）」映射回原始列规则。
//
// 空字段表示「该层级未限定」，例如只有 ConnID 表示连接级来源。
type ResourceRef struct {
	ConnID string `json:"connId"`
	Schema string `json:"schema,omitempty"`
	Table  string `json:"table,omitempty"`
	Column string `json:"column,omitempty"`
}

// MessageSecurityMeta 会话消息的安全元数据。
//
// ScopeDigest 记录消息产生时的权限快照摘要：当前运行的摘要与之不一致时，
// 历史数据消息（tool/assistant）默认隔离，只有重新证明资源仍全部授权时才保留。
type MessageSecurityMeta struct {
	ScopeDigest string        `json:"scopeDigest,omitempty"`
	MaskVersion string        `json:"maskVersion,omitempty"`
	Resources   []ResourceRef `json:"resources,omitempty"`
	ContentSHA  string        `json:"contentSha,omitempty"`
	Sanitized   bool          `json:"sanitized,omitempty"`
	// Untraceable 表示该消息的数据来源无法完整枚举（如复杂 SQL、工具参数解析失败、
	// 由工具结果衍生的 assistant 内容）。权限快照变化时这类消息必须隔离，不能默认放行。
	Untraceable bool `json:"untraceable,omitempty"`
}

// HistoryQuarantinePlaceholder 历史数据因权限变更或缺少溯源被隔离时的占位文本。
//
// 该文本会替代原消息内容进入模型上下文，不含任何原数据片段。
const HistoryQuarantinePlaceholder = "[历史数据因权限变更或缺少权限溯源已隐藏，请基于当前授权范围重新查询。]"

// PermissionError 权限拒绝错误。
type PermissionError struct {
	Message string
	Objects []string
}

func (e *PermissionError) Error() string {
	return fmt.Sprintf("%s: %v", e.Message, e.Objects)
}

// QueryOutput 查询结果输出（工具与脱敏链路共用）。
type QueryOutput struct {
	Columns []string         `json:"columns"`
	Data    []map[string]any `json:"data,omitempty"`
	Count   int              `json:"count"`
	// ReturnedRows 本次返回给模型的行数
	ReturnedRows int `json:"returnedRows,omitempty"`
	// RowCount 本次结果行数；truncated=true 时为 0（总数未知，需另行 COUNT）；
	// 物化为数据集后为数据集总行数。
	RowCount int `json:"rowCount,omitempty"`
	// TotalKnown 为 true 时 RowCount/TotalRows 才是可用的总行数。
	TotalKnown bool `json:"totalKnown,omitempty"`
	// TotalRows 仅数据集物化时填充，表示数据集总行数。
	TotalRows int `json:"totalRows,omitempty"`
	// EstimatedBytes 结果集序列化后的估算字节数
	EstimatedBytes int `json:"estimatedBytes,omitempty"`
	// Truncated 是否因服务端安全上限而截断
	Truncated bool `json:"truncated,omitempty"`
	// HasMore 是否还有未返回的数据
	HasMore bool `json:"hasMore,omitempty"`
	// DatasetID 大结果物化后的数据集句柄（P2）
	DatasetID string `json:"datasetId,omitempty"`
	// Sample 数据集物化时返回的少量样本
	Sample []map[string]any `json:"sample,omitempty"`
	// Notice 截断/降级/继续取数提示
	Notice string `json:"notice,omitempty"`
}

// ScopeKey 构造权限键「schema.table」（权限配置与判定共用同一规则，保留原始大小写）。
func ScopeKey(schema, table string) string {
	schema = TrimIdent(schema)
	table = TrimIdent(table)
	if schema == "" {
		return table
	}
	if table == "" {
		return schema
	}
	return schema + "." + table
}

// TrimIdent 去掉标识符两侧的引号/反引号/方括号与空白
func TrimIdent(s string) string {
	return strings.Trim(strings.TrimSpace(s), "`\"[]")
}

// ScopeKeyParts 权限键的两段（schema / table），保留原始大小写
type ScopeKeyParts struct {
	Schema string
	Table  string
}

// SplitScopeKey 拆分权限键：去引号/空白，三段式（db.schema.table）取后两段
func SplitScopeKey(key string) ScopeKeyParts {
	key = TrimIdent(key)
	parts := strings.Split(key, ".")
	switch len(parts) {
	case 1:
		return ScopeKeyParts{Table: parts[0]}
	case 2:
		return ScopeKeyParts{Schema: parts[0], Table: parts[1]}
	default:
		return ScopeKeyParts{Schema: parts[len(parts)-2], Table: parts[len(parts)-1]}
	}
}
