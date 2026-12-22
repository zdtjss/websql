package system

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"websql/internal/pkg/dbaccess"

	"websql/internal/app/admin"
	"websql/internal/config"
	"websql/internal/logger"
	"websql/internal/pkg/dberr"
	"websql/internal/pkg/httpx"
	"websql/internal/pkg/idgen"
	"websql/internal/pkg/jsonutil"
	"websql/internal/pkg/response"
)

type SystemConfig struct {
	Id          string     `json:"id" db:"id"`
	ConfigKey   string     `json:"configKey" db:"config_key"`
	ConfigValue string     `json:"configValue" db:"config_value"`
	ConfigType  string     `json:"configType" db:"config_type"`
	Remark      string     `json:"remark" db:"remark"`
	CreateTime  *time.Time `json:"createTime" db:"create_time"`
	UpdateTime  *time.Time `json:"updateTime" db:"update_time"`
}

type SystemConfigSave struct {
	Id          string `json:"id"`
	ConfigKey   string `json:"configKey"`
	ConfigValue string `json:"configValue"`
	ConfigType  string `json:"configType"`
	Remark      string `json:"remark"`
}

type SystemConfigAll struct {
	AIModelList     []AIModelItem `json:"aiModelList"`
	SelectedModelId string        `json:"selectedModelId"`
	OutterUser      string        `json:"outterUser"`
	AllowedIP       []string      `json:"allowedIP"`
	DefaultHomepage string        `json:"defaultHomepage"`
	// MetricRetentionDays 驾驶舱运行指标历史保留天数（1-7，默认 7）。
	MetricRetentionDays int `json:"metricRetentionDays"`
	// AI 权限策略：指针用于区分「未提交」与显式关闭/设置。
	RoleCapabilityVersion *int  `json:"roleCapabilityVersion,omitempty"`
	AIPolicyEnforce       *bool `json:"aiPolicyEnforce,omitempty"`
}

type AIModelItem struct {
	Id               string  `json:"id"`
	Provider         string  `json:"provider"`
	BaseURL          string  `json:"baseUrl"`
	Model            string  `json:"model"`
	ApiKey           string  `json:"apiKey"`
	Temperature      float32 `json:"temperature"`
	FrequencyPenalty float32 `json:"frequencyPenalty"`
	PresencePenalty  float32 `json:"presencePenalty"`
	MaxContextTokens int     `json:"maxContextTokens"`
	EnableThinking   bool    `json:"enableThinking"`
	IsDefault        bool    `json:"isDefault"`
	// Capabilities 模型能力集合（vision/video）。
	// nil = 未配置（按模型名启发式推断）；空数组 = 明确声明无附加能力（仅文本）。
	Capabilities []string `json:"capabilities"`
}

type AIModelBrief struct {
	Id       string `json:"id"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Capabilities 生效能力集合（显式配置或启发式推断）
	Capabilities []string `json:"capabilities"`
	// CapabilitiesSource 能力来源：configured（管理端配置）/ inferred（按模型名推断）
	CapabilitiesSource string `json:"capabilitiesSource"`
}

type AIModelListResponse struct {
	AIModelList     []AIModelBrief `json:"aiModelList"`
	SelectedModelId string         `json:"selectedModelId"`
}

type AIConfig struct {
	Provider         string  `json:"provider"`
	BaseURL          string  `json:"baseUrl"`
	Model            string  `json:"model"`
	ApiKey           string  `json:"apiKey"`
	Temperature      float32 `json:"temperature"`
	FrequencyPenalty float32 `json:"frequencyPenalty"`
	PresencePenalty  float32 `json:"presencePenalty"`
	MaxContextTokens int     `json:"maxContextTokens"`
	EnableThinking   bool    `json:"enableThinking"`
	// Capabilities 生效能力集合（见 ai_capability.go）；CapabilitiesSource 说明其来源
	Capabilities       []string `json:"capabilities,omitempty"`
	CapabilitiesSource string   `json:"capabilitiesSource,omitempty"`
}

func GetSystemConfigByKey(key string) *SystemConfig {
	cfg := &SystemConfig{}
	err := dbaccess.Get().Get(cfg, "select * from t_system_config where config_key = ?", key)
	if err != nil {
		if dberr.IsNoRows(err) {
			return nil
		}
		logger.PrintErr(fmt.Errorf("查询系统配置失败: %s, %v", key, err))
		return nil
	}
	return cfg
}

func GetSystemConfigValue(key string) string {
	cfg := GetSystemConfigByKey(key)
	if cfg == nil {
		return ""
	}
	return cfg.ConfigValue
}

// 系统配置变更钩子：由上层（container）注册需要感知配置变化的组件。
//
// system 包不能反向依赖 agent（后者已依赖 system）；钩子只在保存成功后触发。
var (
	configChangeHooksMu sync.Mutex
	configChangeHooks   []func(key string)
)

// OnSystemConfigChanged 注册配置保存成功后的回调。
func OnSystemConfigChanged(fn func(key string)) {
	if fn == nil {
		return
	}
	configChangeHooksMu.Lock()
	configChangeHooks = append(configChangeHooks, fn)
	configChangeHooksMu.Unlock()
}

func notifySystemConfigChanged(key string) {
	configChangeHooksMu.Lock()
	hooks := make([]func(string), len(configChangeHooks))
	copy(hooks, configChangeHooks)
	configChangeHooksMu.Unlock()
	for _, fn := range hooks {
		fn(key)
	}
}

// SaveSystemConfig 保存单条系统配置（统一走事务 + 配置修订号递增 + 本实例立即刷新）。
func SaveSystemConfig(cfg *SystemConfigSave) {
	if cfg == nil {
		return
	}
	if err := SaveSystemConfigs([]*SystemConfigSave{cfg}); err != nil {
		log.Printf("[SaveSystemConfig] 保存配置失败: key=%s err=%v", cfg.ConfigKey, err)
	}
}

func ListSystemConfig(configType string) []*SystemConfig {
	var configs []*SystemConfig
	var err error
	if configType == "" {
		err = dbaccess.Get().Select(&configs, "select * from t_system_config order by config_type, config_key")
	} else {
		err = dbaccess.Get().Select(&configs, "select * from t_system_config where config_type = ? order by config_key", configType)
	}
	if err != nil {
		log.Printf("[ListSystemConfig] 查询系统配置列表失败: %v", err)
		return nil
	}
	return configs
}

// GetAIConfigFromDB 返回当前生效的 AI 配置（前端选中的模型）。
//
// 前端通过模型列表（ai.modelList + ai.selectedModelId）管理 AI；旧版使用的扁平键
// ai.provider/ai.model 等会在 GetAllSystemConfigHandler 迁移后被删除（config.go DELETE）。
// 故这里优先从模型列表读取选中模型；模型列表为空时回退读旧扁平键，兼容尚未迁移的部署。
// analyze.go / HandleGetConfig 均依赖此函数，必须与前端模型列表保持一致。
func GetAIConfigFromDB() *AIConfig {
	// 1. 优先从模型列表读取选中模型
	models := GetAIModelList()
	if len(models) > 0 {
		selectedId := GetSelectedModelId()
		picked := &models[0]
		for i := range models {
			if selectedId != "" && models[i].Id == selectedId {
				picked = &models[i]
				break
			}
		}
		// Temperature 为 0 视为未设置，回退默认 0.7，与旧路径行为一致
		temperature := picked.Temperature
		if temperature == 0 {
			temperature = 0.7
		}
		// 能力集合在此统一解析（显式配置优先，未配置按模型名推断），
		// 上层（文件上传校验、多模态注入）直接消费，无需感知解析细节。
		caps, capsSource := ResolveModelCapabilities(*picked)
		return &AIConfig{
			Provider:           picked.Provider,
			BaseURL:            picked.BaseURL,
			Model:              picked.Model,
			ApiKey:             picked.ApiKey,
			Temperature:        temperature,
			FrequencyPenalty:   picked.FrequencyPenalty,
			PresencePenalty:    picked.PresencePenalty,
			MaxContextTokens:   picked.MaxContextTokens,
			EnableThinking:     picked.EnableThinking,
			Capabilities:       caps,
			CapabilitiesSource: capsSource,
		}
	}

	// 2. 模型列表为空：回退读旧扁平键（兼容未迁移部署）
	provider := GetSystemConfigValue("ai.provider")
	baseUrl := GetSystemConfigValue("ai.baseUrl")
	model := GetSystemConfigValue("ai.model")
	apiKey := GetSystemConfigValue("ai.apiKey")
	temperatureStr := GetSystemConfigValue("ai.temperature")
	enableThinkingStr := GetSystemConfigValue("ai.enableThinking")

	if provider == "" && baseUrl == "" && model == "" && apiKey == "" {
		return nil
	}

	var temperature float32 = 0.7
	if temperatureStr != "" {
		if v, err := strconv.ParseFloat(temperatureStr, 32); err == nil {
			temperature = float32(v)
		}
	}
	return &AIConfig{
		Provider:       provider,
		BaseURL:        baseUrl,
		Model:          model,
		ApiKey:         apiKey,
		Temperature:    temperature,
		EnableThinking: enableThinkingStr == "true",
	}
}

func SaveAIConfigToDB(cfg AIConfig) {
	configs := []SystemConfigSave{
		{ConfigKey: "ai.provider", ConfigValue: cfg.Provider, ConfigType: "ai", Remark: "AI 服务提供商"},
		{ConfigKey: "ai.baseUrl", ConfigValue: cfg.BaseURL, ConfigType: "ai", Remark: "AI 服务基础 URL"},
		{ConfigKey: "ai.model", ConfigValue: cfg.Model, ConfigType: "ai", Remark: "AI 模型名称"},
		{ConfigKey: "ai.temperature", ConfigValue: fmt.Sprintf("%.1f", cfg.Temperature), ConfigType: "ai", Remark: "生成随机性 0.0-2.0"},
		{ConfigKey: "ai.enableThinking", ConfigValue: fmt.Sprintf("%t", cfg.EnableThinking), ConfigType: "ai", Remark: "启用思考模式"},
	}

	if cfg.ApiKey != "" {
		configs = append(configs, SystemConfigSave{
			ConfigKey: "ai.apiKey", ConfigValue: cfg.ApiKey, ConfigType: "ai", Remark: "AI API 密钥",
		})
	}

	batch := make([]*SystemConfigSave, 0, len(configs))
	for i := range configs {
		batch = append(batch, &configs[i])
	}
	_ = SaveSystemConfigs(batch)
}

func GetOutterUserFromDB() string {
	return GetSystemConfigValue("system.outterUser")
}

func SaveOutterUserToDB(url string) {
	cfg := GetSystemConfigByKey("system.outterUser")
	saveCfg := &SystemConfigSave{
		ConfigKey:   "system.outterUser",
		ConfigValue: url,
		ConfigType:  "system",
		Remark:      "外部用户认证接口 URL",
	}
	if cfg != nil {
		saveCfg.Id = cfg.Id
	}
	SaveSystemConfig(saveCfg)
}

func GetAllowedIPFromDB() []string {
	ipJSON := GetSystemConfigValue("system.allowedIP")
	if ipJSON == "" {
		return []string{"::1", "127.0.0.1"}
	}
	var ips []string
	err := json.Unmarshal([]byte(ipJSON), &ips)
	if err != nil {
		return []string{"::1", "127.0.0.1"}
	}
	// 兼容存量数据：历史播种值带方括号（[::1]），统一归一化为裸地址。
	return normalizeAllowedIPs(ips)
}

// normalizeAllowedIPs 去除方括号、首尾空白与重复项，统一存储为裸 IP。
// IPv6 的 [::1] 与 ::1 视为同一地址，避免前端校验与白名单匹配双重口径。
func normalizeAllowedIPs(ips []string) []string {
	out := make([]string, 0, len(ips))
	seen := make(map[string]bool, len(ips))
	for _, raw := range ips {
		ip := strings.TrimSpace(raw)
		if strings.HasPrefix(ip, "[") && strings.HasSuffix(ip, "]") {
			ip = strings.TrimSpace(ip[1 : len(ip)-1])
		}
		if ip == "" || seen[ip] {
			continue
		}
		seen[ip] = true
		out = append(out, ip)
	}
	return out
}

func SaveAllowedIPToDB(ips []string) {
	ips = normalizeAllowedIPs(ips)
	ipJSON, err := json.Marshal(ips)
	if err != nil {
		log.Printf("[SaveAllowedIPToDB] 序列化IP列表失败: %v", err)
		return
	}

	cfg := GetSystemConfigByKey("system.allowedIP")
	saveCfg := &SystemConfigSave{
		ConfigKey:   "system.allowedIP",
		ConfigValue: string(ipJSON),
		ConfigType:  "system",
		Remark:      "允许的 IP 地址列表（JSON 格式）",
	}
	if cfg != nil {
		saveCfg.Id = cfg.Id
	}
	SaveSystemConfig(saveCfg)
}

func LoadSystemConfigToMemory() {
	cfg := config.Get()
	cfg.OutterUser = GetOutterUserFromDB()
	cfg.AllowedIP = GetAllowedIPFromDB()

	selectedId := GetSystemConfigValue("ai.selectedModelId")
	if selectedId != "" {
		modelListJSON := GetSystemConfigValue("ai.modelList")
		if modelListJSON != "" && modelListJSON != "[]" {
			var modelList []AIModelItem
			err := json.Unmarshal([]byte(modelListJSON), &modelList)
			if err == nil {
				for _, m := range modelList {
					if m.Id == selectedId {
						cfg.AI.Provider = m.Provider
						cfg.AI.BaseURL = m.BaseURL
						cfg.AI.Model = m.Model
						cfg.AI.ApiKey = m.ApiKey
						return
					}
				}
			}
		}
	}

	modelListJSON := GetSystemConfigValue("ai.modelList")
	if modelListJSON != "" && modelListJSON != "[]" {
		var modelList []AIModelItem
		err := json.Unmarshal([]byte(modelListJSON), &modelList)
		if err == nil && len(modelList) > 0 {
			cfg.AI.Provider = modelList[0].Provider
			cfg.AI.BaseURL = modelList[0].BaseURL
			cfg.AI.Model = modelList[0].Model
			cfg.AI.ApiKey = modelList[0].ApiKey
		}
	}
}

func GetSelectedModelConfig(modelId string) *AIConfig {
	targetId := modelId
	if targetId == "" {
		targetId = GetSystemConfigValue("ai.selectedModelId")
	}

	if targetId != "" {
		modelListJSON := GetSystemConfigValue("ai.modelList")
		if modelListJSON != "" && modelListJSON != "[]" {
			var modelList []AIModelItem
			err := json.Unmarshal([]byte(modelListJSON), &modelList)
			if err == nil {
				for _, m := range modelList {
					if m.Id == targetId {
						caps, capsSource := ResolveModelCapabilities(m)
						return &AIConfig{
							Provider:           m.Provider,
							BaseURL:            m.BaseURL,
							Model:              m.Model,
							ApiKey:             m.ApiKey,
							Temperature:        m.Temperature,
							FrequencyPenalty:   m.FrequencyPenalty,
							PresencePenalty:    m.PresencePenalty,
							MaxContextTokens:   m.MaxContextTokens,
							EnableThinking:     m.EnableThinking,
							Capabilities:       caps,
							CapabilitiesSource: capsSource,
						}
					}
				}
			}
		}
	}

	modelListJSON := GetSystemConfigValue("ai.modelList")
	if modelListJSON != "" && modelListJSON != "[]" {
		var modelList []AIModelItem
		err := json.Unmarshal([]byte(modelListJSON), &modelList)
		if err == nil && len(modelList) > 0 {
			m := modelList[0]
			caps, capsSource := ResolveModelCapabilities(m)
			return &AIConfig{
				Provider:           m.Provider,
				BaseURL:            m.BaseURL,
				Model:              m.Model,
				ApiKey:             m.ApiKey,
				Temperature:        m.Temperature,
				FrequencyPenalty:   m.FrequencyPenalty,
				PresencePenalty:    m.PresencePenalty,
				MaxContextTokens:   m.MaxContextTokens,
				EnableThinking:     m.EnableThinking,
				Capabilities:       caps,
				CapabilitiesSource: capsSource,
			}
		}
	}

	return nil
}

// GetModelConfigByID 按模型 ID 精确查找已配置的模型；不存在时返回 nil。
// 用于需要严格使用调用方指定模型的场景（如提示词提取），避免静默回退到默认模型。
func GetModelConfigByID(modelID string) *AIConfig {
	if modelID == "" {
		return nil
	}
	for _, m := range getModelListFromDB() {
		if m.Id != modelID {
			continue
		}
		caps, capsSource := ResolveModelCapabilities(m)
		return &AIConfig{
			Provider:           m.Provider,
			BaseURL:            m.BaseURL,
			Model:              m.Model,
			ApiKey:             m.ApiKey,
			Temperature:        m.Temperature,
			FrequencyPenalty:   m.FrequencyPenalty,
			PresencePenalty:    m.PresencePenalty,
			MaxContextTokens:   m.MaxContextTokens,
			EnableThinking:     m.EnableThinking,
			Capabilities:       caps,
			CapabilitiesSource: capsSource,
		}
	}
	return nil
}

func GetSystemConfig(w http.ResponseWriter, r *http.Request) {
	// 完整系统配置（可能包含敏感配置项）仅管理员可读
	if !admin.CheckAdminPower(w, r) {
		return
	}
	configType := httpx.Query(r, "type")
	configs := ListSystemConfig(configType)
	response.WriteOK(w, configs)
}

// GetPublicConfigHandler 低权限配置：仅返回登录页/路由守卫需要的非敏感字段。
//
// 不能复用 /system/config/all/get：后者包含 AI apiKey、Redis 口令等敏感配置。
func GetPublicConfigHandler(w http.ResponseWriter, r *http.Request) {
	response.WriteOK(w, map[string]any{
		"defaultHomepage": GetSystemConfigValue("system.defaultHomepage"),
	})
}

func GetAllSystemConfigHandler(w http.ResponseWriter, r *http.Request) {
	// 返回含 AI apiKey 的完整配置，必须仅管理员可读（最高优先级收口）
	if !admin.CheckAdminPower(w, r) {
		return
	}
	logger.PrintErr(errors.New("开始获取所有系统配置"))

	cfg := &SystemConfigAll{
		OutterUser:          GetSystemConfigValue("system.outterUser"),
		SelectedModelId:     GetSystemConfigValue("ai.selectedModelId"),
		DefaultHomepage:     GetSystemConfigValue("system.defaultHomepage"),
		MetricRetentionDays: GetMetricRetentionDays(),
	}

	modelListJSON := GetSystemConfigValue("ai.modelList")
	if modelListJSON != "" && modelListJSON != "[]" {
		var modelList []AIModelItem
		err := json.Unmarshal([]byte(modelListJSON), &modelList)
		if err == nil {
			cfg.AIModelList = modelList
		} else {
			cfg.AIModelList = []AIModelItem{}
		}
	} else {
		// 只读回退：旧版扁平配置尚未迁移时，在内存中组装一个模型项。
		// 真正的迁移（写 ai.modelList 并删除旧键）由启动时 MigrateLegacyAIConfig 完成，
		// GET 接口不再产生任何写副作用。
		provider := GetSystemConfigValue("ai.provider")
		baseURL := GetSystemConfigValue("ai.baseUrl")
		model := GetSystemConfigValue("ai.model")
		apiKey := GetSystemConfigValue("ai.apiKey")
		temperatureStr := GetSystemConfigValue("ai.temperature")
		enableThinkingStr := GetSystemConfigValue("ai.enableThinking")

		if provider != "" || baseURL != "" || model != "" {
			temperature := float32(0.7)
			if temperatureStr != "" {
				fmt.Sscanf(temperatureStr, "%f", &temperature)
			}
			cfg.AIModelList = []AIModelItem{{
				Id:             "legacy_" + fmt.Sprintf("%d", time.Now().Unix()),
				Provider:       provider,
				BaseURL:        baseURL,
				Model:          model,
				ApiKey:         apiKey,
				Temperature:    temperature,
				EnableThinking: enableThinkingStr == "true",
				IsDefault:      true,
			}}
			cfg.SelectedModelId = cfg.AIModelList[0].Id
		} else {
			cfg.AIModelList = []AIModelItem{}
		}
	}

	version := admin.RoleCapabilityVersion()
	enforce := admin.AIPolicyEnforced()
	cfg.RoleCapabilityVersion = &version
	cfg.AIPolicyEnforce = &enforce

	logger.PrintErr(fmt.Errorf("获取模型列表：count=%d", len(cfg.AIModelList)))

	ipStr := GetSystemConfigValue("system.allowedIP")
	logger.PrintErr(fmt.Errorf("获取 IP 配置：%s", ipStr))
	if ipStr != "" {
		var ips []string
		err := json.Unmarshal([]byte(ipStr), &ips)
		if err == nil {
			cfg.AllowedIP = normalizeAllowedIPs(ips)
		}
	}

	// 不打印 cfg 全文：其中包含 AI apiKey、Redis 口令等敏感字段
	logger.PrintErr(fmt.Errorf("返回系统配置：aiModelCount=%d, allowedIPCount=%d", len(cfg.AIModelList), len(cfg.AllowedIP)))
	response.WriteOK(w, cfg)
}

// MigrateLegacyAIConfig 在启动时把旧版扁平 AI 配置迁移到模型列表。
// 独立于 GET 接口，避免任意登录用户通过读取配置触发写库/删键。
func MigrateLegacyAIConfig() {
	modelListJSON := GetSystemConfigValue("ai.modelList")
	if modelListJSON != "" && modelListJSON != "[]" {
		return
	}
	provider := GetSystemConfigValue("ai.provider")
	baseURL := GetSystemConfigValue("ai.baseUrl")
	model := GetSystemConfigValue("ai.model")
	if provider == "" && baseURL == "" && model == "" {
		return
	}
	temperature := float32(0.7)
	if s := GetSystemConfigValue("ai.temperature"); s != "" {
		fmt.Sscanf(s, "%f", &temperature)
	}
	migrated := []AIModelItem{{
		Id:             "migrated_" + fmt.Sprintf("%d", time.Now().Unix()),
		Provider:       provider,
		BaseURL:        baseURL,
		Model:          model,
		ApiKey:         GetSystemConfigValue("ai.apiKey"),
		Temperature:    temperature,
		EnableThinking: GetSystemConfigValue("ai.enableThinking") == "true",
		IsDefault:      true,
	}}
	migratedJSON, _ := json.Marshal(migrated)
	_ = SaveSystemConfigs([]*SystemConfigSave{
		{ConfigKey: "ai.modelList", ConfigValue: string(migratedJSON), ConfigType: "ai", Remark: "AI 模型配置列表"},
		{ConfigKey: "ai.selectedModelId", ConfigValue: migrated[0].Id, ConfigType: "ai", Remark: "当前选中的模型ID"},
	})
	if db := dbaccess.Get(); db != nil {
		db.Exec("DELETE FROM t_system_config WHERE config_key IN ('ai.provider', 'ai.baseUrl', 'ai.model', 'ai.apiKey', 'ai.temperature', 'ai.enableThinking')")
	}
	logger.PrintErr(errors.New("已将旧 AI 配置迁移到模型列表"))
}

// systemConfigAllUpdate 部分更新请求：指针字段区分「未提交」与「显式置空」，
// 供各设置卡片只保存自己的字段，避免整页覆盖其他配置（多实例并发编辑 last-write-wins）。
type systemConfigAllUpdate struct {
	AIModelList           *[]AIModelItem `json:"aiModelList"`
	SelectedModelId       *string        `json:"selectedModelId"`
	OutterUser            *string        `json:"outterUser"`
	AllowedIP             *[]string      `json:"allowedIP"`
	DefaultHomepage       *string        `json:"defaultHomepage"`
	MetricRetentionDays   *int           `json:"metricRetentionDays"`
	RoleCapabilityVersion *int           `json:"roleCapabilityVersion"`
	AIPolicyEnforce       *bool          `json:"aiPolicyEnforce"`
}

func SaveAllSystemConfigHandler(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	cfg := &systemConfigAllUpdate{}
	if err := jsonutil.UnmarshalJson(r.Body, cfg); err != nil {
		response.WriteErr(w, http.StatusOK, 400, "请求参数解析失败")
		return
	}

	batch := make([]*SystemConfigSave, 0, 7)
	if cfg.AIModelList != nil {
		modelListJSON, _ := json.Marshal(*cfg.AIModelList)
		batch = append(batch, &SystemConfigSave{
			ConfigKey: "ai.modelList", ConfigValue: string(modelListJSON), ConfigType: "ai", Remark: "AI 模型配置列表",
		})
	}
	if cfg.SelectedModelId != nil {
		batch = append(batch, &SystemConfigSave{
			ConfigKey: "ai.selectedModelId", ConfigValue: *cfg.SelectedModelId, ConfigType: "ai", Remark: "当前选中的模型ID",
		})
	}
	if cfg.OutterUser != nil {
		batch = append(batch, &SystemConfigSave{
			ConfigKey: "system.outterUser", ConfigValue: *cfg.OutterUser, ConfigType: "system", Remark: "外部用户认证接口 URL",
		})
	}
	if cfg.AllowedIP != nil {
		ipJSON, _ := json.Marshal(normalizeAllowedIPs(*cfg.AllowedIP))
		batch = append(batch, &SystemConfigSave{
			ConfigKey: "system.allowedIP", ConfigValue: string(ipJSON), ConfigType: "system", Remark: "允许的 IP 地址列表",
		})
	}
	if cfg.DefaultHomepage != nil {
		batch = append(batch, &SystemConfigSave{
			ConfigKey: "system.defaultHomepage", ConfigValue: *cfg.DefaultHomepage, ConfigType: "system", Remark: "默认首页",
		})
	}
	if cfg.MetricRetentionDays != nil {
		days := *cfg.MetricRetentionDays
		if days < minMetricRetentionDays || days > maxMetricRetentionDays {
			response.WriteErr(w, http.StatusOK, 400, "运行指标保留天数需在 1-7 天之间")
			return
		}
		batch = append(batch, &SystemConfigSave{
			ConfigKey:   metricRetentionConfigKey,
			ConfigValue: strconv.Itoa(days),
			ConfigType:  "system",
			Remark:      "驾驶舱运行指标历史保留天数（1-7天）",
		})
	}
	if cfg.RoleCapabilityVersion != nil {
		v := *cfg.RoleCapabilityVersion
		if v < 1 {
			v = 1
		}
		batch = append(batch, &SystemConfigSave{
			ConfigKey: admin.RoleCapabilityVersionKey, ConfigValue: fmt.Sprintf("%d", v), ConfigType: "ai", Remark: "角色能力版本",
		})
	}
	if cfg.AIPolicyEnforce != nil {
		batch = append(batch, &SystemConfigSave{
			ConfigKey: admin.AIPolicyEnforceKey, ConfigValue: fmt.Sprintf("%t", *cfg.AIPolicyEnforce), ConfigType: "ai", Remark: "AI 写双门槛是否已生效",
		})
	}

	if len(batch) > 0 {
		if err := SaveSystemConfigs(batch); err != nil {
			response.WriteErr(w, http.StatusOK, 500, "保存配置失败")
			return
		}
	}
	response.WriteOK(w, "")
}

func SaveSystemConfigHandler(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	cfg := &SystemConfigSave{}
	if err := jsonutil.UnmarshalJson(r.Body, cfg); err != nil {
		response.WriteErr(w, http.StatusOK, 400, "请求参数解析失败")
		return
	}
	SaveSystemConfig(cfg)
	response.WriteOK(w, "")
}

func GetAIConfigHandler(w http.ResponseWriter, r *http.Request) {
	// AI 配置包含明文 apiKey，仅管理员可读取（与 SaveAIConfigHandler 保持一致）
	if !admin.CheckAdminPower(w, r) {
		return
	}
	cfg := GetAIConfigFromDB()
	if cfg == nil {
		response.WriteOK(w, map[string]any{
			"provider": "",
			"baseUrl":  "",
			"model":    "",
			"apiKey":   "",
		})
		return
	}
	response.WriteOK(w, cfg)
}

func SaveAIConfigHandler(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	cfg := &AIConfig{}
	if err := jsonutil.UnmarshalJson(r.Body, cfg); err != nil {
		response.WriteErr(w, http.StatusOK, 400, "请求参数解析失败")
		return
	}
	SaveAIConfigToDB(*cfg)
	response.WriteOK(w, "")
}

func GetOutterUserHandler(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	url := GetOutterUserFromDB()
	response.WriteOK(w, map[string]string{"outterUser": url})
}

func SaveOutterUserHandler(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	var req struct {
		OutterUser string `json:"outterUser"`
	}
	if err := jsonutil.UnmarshalJson(r.Body, &req); err != nil {
		response.WriteErr(w, http.StatusOK, 400, "请求参数解析失败")
		return
	}
	SaveOutterUserToDB(req.OutterUser)
	response.WriteOK(w, "")
}

func GetAllowedIPHandler(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	ips := GetAllowedIPFromDB()
	response.WriteOK(w, map[string][]string{"allowedIP": ips})
}

func SaveAllowedIPHandler(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	var req struct {
		AllowedIP []string `json:"allowedIP"`
	}
	if err := jsonutil.UnmarshalJson(r.Body, &req); err != nil {
		response.WriteErr(w, http.StatusOK, 400, "请求参数解析失败")
		return
	}
	SaveAllowedIPToDB(req.AllowedIP)
	response.WriteOK(w, "")
}

func TestOutterUserHandler(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	targetURL := GetOutterUserFromDB()
	// 优先测试请求体提供的地址（便于测试未保存的表单草稿）；未提供时回退到已保存配置
	if r.Body != nil {
		if body, err := io.ReadAll(io.LimitReader(r.Body, 64*1024)); err == nil && len(body) > 0 {
			var req struct {
				URL string `json:"url"`
			}
			if json.Unmarshal(body, &req) == nil && strings.TrimSpace(req.URL) != "" {
				targetURL = strings.TrimSpace(req.URL)
			}
		}
	}
	if targetURL == "" {
		response.WriteErr(w, http.StatusOK, 400, "未配置外部用户认证接口")
		return
	}
	if !strings.HasPrefix(targetURL, "http://") && !strings.HasPrefix(targetURL, "https://") {
		response.WriteErr(w, http.StatusOK, 400, "认证接口地址需以 http:// 或 https:// 开头")
		return
	}

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(targetURL)
	if err != nil {
		logger.PrintErr(err)
		response.WriteErr(w, http.StatusOK, 500, "接口调用失败，请检查网络和配置")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		response.WriteOK(w, "接口调用成功")
	} else {
		response.WriteErr(w, http.StatusOK, resp.StatusCode, "接口返回异常状态码")
	}
}

func getModelListFromDB() []AIModelItem {
	modelListJSON := GetSystemConfigValue("ai.modelList")
	if modelListJSON == "" || modelListJSON == "[]" {
		return []AIModelItem{}
	}
	var modelList []AIModelItem
	err := json.Unmarshal([]byte(modelListJSON), &modelList)
	if err != nil {
		return []AIModelItem{}
	}
	return modelList
}

// GetAIModelList 返回所有已配置的 AI 模型列表（导出函数，供其他包使用）。
// 用于 Model Failover 等需要获取备用模型列表的场景。
func GetAIModelList() []AIModelItem {
	return getModelListFromDB()
}

// GetSelectedModelId 返回当前选中的模型 ID。
func GetSelectedModelId() string {
	return GetSystemConfigValue("ai.selectedModelId")
}

func saveModelListToDB(modelList []AIModelItem) {
	modelListJSON, _ := json.Marshal(modelList)
	SaveSystemConfig(&SystemConfigSave{
		ConfigKey: "ai.modelList", ConfigValue: string(modelListJSON), ConfigType: "ai", Remark: "AI 模型配置列表",
	})
}

func SaveAIModelHandler(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	var model AIModelItem
	if err := jsonutil.UnmarshalJson(r.Body, &model); err != nil {
		response.WriteErr(w, http.StatusOK, 400, "请求参数解析失败")
		return
	}

	modelList := getModelListFromDB()

	if model.Id == "" {
		model.Id = "model_" + idgen.RandomStr()
		modelList = append(modelList, model)
	} else {
		found := false
		for i, m := range modelList {
			if m.Id == model.Id {
				modelList[i] = model
				found = true
				break
			}
		}
		if !found {
			modelList = append(modelList, model)
		}
	}

	saveModelListToDB(modelList)
	response.WriteOK(w, model)
}

func DeleteAIModelHandler(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	var req struct {
		Id string `json:"id"`
	}
	if err := jsonutil.UnmarshalJson(r.Body, &req); err != nil {
		response.WriteErr(w, http.StatusOK, 400, "请求参数解析失败")
		return
	}
	if req.Id == "" {
		response.WriteErr(w, http.StatusOK, 400, "模型 ID 不能为空")
		return
	}

	modelList := getModelListFromDB()
	newList := make([]AIModelItem, 0, len(modelList))
	for _, m := range modelList {
		if m.Id != req.Id {
			newList = append(newList, m)
		}
	}
	modelListJSON, _ := json.Marshal(newList)
	batch := []*SystemConfigSave{{
		ConfigKey: "ai.modelList", ConfigValue: string(modelListJSON), ConfigType: "ai", Remark: "AI 模型配置列表",
	}}

	// 如果删除的是当前选中的模型，自动选中第一个
	selectedId := GetSystemConfigValue("ai.selectedModelId")
	if selectedId == req.Id {
		nextSelected := ""
		if len(newList) > 0 {
			nextSelected = newList[0].Id
		}
		batch = append(batch, &SystemConfigSave{
			ConfigKey: "ai.selectedModelId", ConfigValue: nextSelected, ConfigType: "ai", Remark: "当前选中的模型ID",
		})
	}
	if err := SaveSystemConfigs(batch); err != nil {
		response.WriteErr(w, http.StatusOK, 500, "删除模型失败")
		return
	}

	response.WriteOK(w, "")
}

func SelectAIModelHandler(w http.ResponseWriter, r *http.Request) {
	if !admin.CheckAdminPower(w, r) {
		return
	}
	var req struct {
		Id string `json:"id"`
	}
	if err := jsonutil.UnmarshalJson(r.Body, &req); err != nil {
		response.WriteErr(w, http.StatusOK, 400, "请求参数解析失败")
		return
	}
	if req.Id == "" {
		response.WriteErr(w, http.StatusOK, 400, "模型 ID 不能为空")
		return
	}

	SaveSystemConfig(&SystemConfigSave{
		ConfigKey: "ai.selectedModelId", ConfigValue: req.Id, ConfigType: "ai", Remark: "当前选中的模型ID",
	})
	response.WriteOK(w, "")
}

func GetAIModelListHandler(w http.ResponseWriter, r *http.Request) {
	selectedModelId := GetSystemConfigValue("ai.selectedModelId")

	modelListJSON := GetSystemConfigValue("ai.modelList")
	if modelListJSON == "" || modelListJSON == "[]" {
		response.WriteOK(w, &AIModelListResponse{
			AIModelList:     []AIModelBrief{},
			SelectedModelId: selectedModelId,
		})
		return
	}

	var modelList []AIModelItem
	err := json.Unmarshal([]byte(modelListJSON), &modelList)
	if err != nil {
		response.WriteOK(w, &AIModelListResponse{
			AIModelList:     []AIModelBrief{},
			SelectedModelId: selectedModelId,
		})
		return
	}

	briefList := make([]AIModelBrief, 0, len(modelList))
	for _, m := range modelList {
		// 返回「生效能力」而非原始配置值：前端据此做上传前置校验与能力徽标展示，
		// 无需在前端重复实现启发式推断；来源字段用于提示用户该能力的可信度。
		caps, capsSource := ResolveModelCapabilities(m)
		briefList = append(briefList, AIModelBrief{
			Id:                 m.Id,
			Provider:           m.Provider,
			Model:              m.Model,
			Capabilities:       caps,
			CapabilitiesSource: capsSource,
		})
	}

	response.WriteOK(w, &AIModelListResponse{
		AIModelList:     briefList,
		SelectedModelId: selectedModelId,
	})
}
