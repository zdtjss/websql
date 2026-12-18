package agent

import (
	"net/url"
	"strings"
)

// 思考模式请求参数映射（OpenAI 兼容协议）。
//
// OpenAI 兼容协议没有统一的「思考开关」参数，各厂商约定不同；严格校验未知字段的
// 服务在收到不认识的参数时会直接返回 400，因此按 baseUrl 主机与模型名识别厂商，
// 只追加对应字段：
//   - 未开启：不追加任何字段，保持模型默认行为（与存量配置一致）；
//   - Ollama（任意模型）：reasoning_effort=high（Ollama 按模型元数据解析该字段）；
//   - 阿里云百炼 / DashScope：enable_thinking=true；
//   - Qwen / QwQ：enable_thinking=true；
//   - GLM / Kimi / Moonshot / DeepSeek / 豆包：thinking={"type":"enabled"}；
//   - 其余（OpenAI 等）：reasoning_effort=high。
//
// 返回值：extraFields 经 openai.ChatModelConfig.ExtraFields 透传到请求体；
// reasoningEffort 对应 openai.ChatModelConfig.ReasoningEffort（空串表示不设置）。
func thinkingRequestOptions(model, baseURL string, enabled bool) (extraFields map[string]any, reasoningEffort string) {
	if !enabled {
		return nil, ""
	}

	name := strings.ToLower(strings.TrimSpace(model))
	host := baseURLHost(baseURL)

	switch {
	case strings.Contains(host, "ollama"):
		return nil, "high"
	case strings.Contains(host, "dashscope"), strings.Contains(host, "aliyuncs"):
		return map[string]any{"enable_thinking": true}, ""
	case strings.Contains(name, "qwen"), strings.Contains(name, "qwq"):
		return map[string]any{"enable_thinking": true}, ""
	case containsAny(name, "glm", "kimi", "moonshot", "deepseek", "doubao"):
		return map[string]any{"thinking": map[string]any{"type": "enabled"}}, ""
	default:
		return nil, "high"
	}
}

// baseURLHost 解析 baseUrl 的主机名（小写）；解析失败返回空串。
func baseURLHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func containsAny(s string, keywords ...string) bool {
	for _, kw := range keywords {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}
