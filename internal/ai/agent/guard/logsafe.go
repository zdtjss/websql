package guard

// 日志安全：日志只记录长度、哈希与数量，不记录原始 SQL、工具参数或模型输出。
//
// 背景：工具参数可能包含查询到的敏感值、连接串；模型输出可能包含用户数据。
// 一旦写入日志文件，SSE/落库的脱敏都无法覆盖。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// ContentSHA 返回内容摘要（只用于一致性校验，不可逆）。
func ContentSHA(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])[:16]
}

// SafeTextSummary 返回文本的安全摘要（长度 + 内容哈希前 16 位）。
func SafeTextSummary(text string) string {
	return fmt.Sprintf("len=%d sha=%s", len(text), ContentSHA(text))
}

// SafeSQLSummary 返回 SQL 的安全摘要。
//
// 与 SafeTextSummary 分开命名是为了让调用点语义清晰：SQL 同样是敏感文本，
// 不得记录原文（可能含字面量中的身份证/手机号/密钥）。
func SafeSQLSummary(sql string) string {
	return fmt.Sprintf("len=%d sha=%s", len(sql), ContentSHA(sql))
}

// SafeObjectsSummary 返回对象列表的安全摘要（只记录数量）。
func SafeObjectsSummary(objects []string) string {
	return fmt.Sprintf("count=%d", len(objects))
}
