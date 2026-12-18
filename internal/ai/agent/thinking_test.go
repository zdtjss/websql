package agent

import "testing"

func TestThinkingRequestOptions(t *testing.T) {
	tests := []struct {
		name       string
		model      string
		baseURL    string
		enabled    bool
		wantField  string // 期望的 extraFields 键（空表示无 extraFields）
		wantValue  any    // 期望的 extraFields 值（仅简单值/嵌套 map 比较用）
		wantEffort string // 期望的 reasoningEffort
	}{
		{
			name:    "未开启时不追加任何字段",
			model:   "glm-5.1",
			baseURL: "https://open.bigmodel.cn/api/paas/v4",
			enabled: false,
		},
		{
			name:      "Qwen 使用 enable_thinking",
			model:     "qwen3-max",
			baseURL:   "https://dashscope.aliyuncs.com/compatible-mode/v1",
			enabled:   true,
			wantField: "enable_thinking",
			wantValue: true,
		},
		{
			name:      "QwQ 使用 enable_thinking",
			model:     "qwq-32b",
			baseURL:   "https://api.siliconflow.cn/v1",
			enabled:   true,
			wantField: "enable_thinking",
			wantValue: true,
		},
		{
			name:      "DashScope 托管非 Qwen 模型也使用 enable_thinking",
			model:     "glm-5.1",
			baseURL:   "https://dashscope.aliyuncs.com/compatible-mode/v1",
			enabled:   true,
			wantField: "enable_thinking",
			wantValue: true,
		},
		{
			name:    "GLM 使用 thinking.type",
			model:   "glm-5.1",
			baseURL: "https://open.bigmodel.cn/api/paas/v4",
			enabled: true,
			// wantField 单独校验嵌套 map
			wantField: "thinking",
		},
		{
			name:      "Kimi 使用 thinking.type",
			model:     "kimi-k2.6",
			baseURL:   "https://api.moonshot.cn/v1",
			enabled:   true,
			wantField: "thinking",
		},
		{
			name:      "DeepSeek 使用 thinking.type",
			model:     "deepseek-v4-pro",
			baseURL:   "https://api.deepseek.com",
			enabled:   true,
			wantField: "thinking",
		},
		{
			name:      "豆包使用 thinking.type",
			model:     "doubao-seed-1.6",
			baseURL:   "https://ark.cn-beijing.volces.com/api/v3",
			enabled:   true,
			wantField: "thinking",
		},
		{
			name:       "Ollama 托管模型统一使用 reasoning_effort",
			model:      "deepseek-v4-flash:cloud",
			baseURL:    "https://ollama.com/v1",
			enabled:    true,
			wantEffort: "high",
		},
		{
			name:       "OpenAI 推理模型使用 reasoning_effort",
			model:      "gpt-5",
			baseURL:    "https://api.openai.com/v1",
			enabled:    true,
			wantEffort: "high",
		},
		{
			name:       "未知模型默认使用 reasoning_effort",
			model:      "some-model",
			baseURL:    "https://example.com/v1",
			enabled:    true,
			wantEffort: "high",
		},
		{
			name:    "baseUrl 非法时仍按模型名匹配",
			model:   "glm-5.1",
			baseURL: "://bad-url",
			enabled: true,
			// 解析失败 host 为空，走模型名分支
			wantField: "thinking",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extra, effort := thinkingRequestOptions(tt.model, tt.baseURL, tt.enabled)
			if effort != tt.wantEffort {
				t.Fatalf("reasoningEffort = %q, want %q", effort, tt.wantEffort)
			}
			if tt.wantField == "" {
				if len(extra) != 0 {
					t.Fatalf("extraFields = %v, want empty", extra)
				}
				return
			}
			v, ok := extra[tt.wantField]
			if !ok {
				t.Fatalf("extraFields = %v, want field %q", extra, tt.wantField)
			}
			if len(extra) != 1 {
				t.Fatalf("extraFields = %v, want only field %q", extra, tt.wantField)
			}
			if tt.wantField == "thinking" {
				m, ok := v.(map[string]any)
				if !ok || m["type"] != "enabled" {
					t.Fatalf("thinking = %v, want {type: enabled}", v)
				}
				return
			}
			if v != tt.wantValue {
				t.Fatalf("%s = %v, want %v", tt.wantField, v, tt.wantValue)
			}
		})
	}
}
