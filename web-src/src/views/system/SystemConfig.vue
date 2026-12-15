<template>
  <div class="system-config" v-loading="pageLoading" element-loading-text="加载配置中...">
    <!-- Skeleton loading -->
    <template v-if="pageLoading">
      <div class="skeleton skeleton-card"></div>
      <div class="skeleton skeleton-card"></div>
      <div class="skeleton skeleton-card"></div>
    </template>

    <template v-else>
      <!-- 默认首页 -->
      <div class="config-card">
        <div class="config-card-header">
          <el-icon class="card-icon"><HomeFilled /></el-icon>
          <h3 class="card-title">默认首页</h3>
          <span class="card-desc">设置用户登录后默认进入的页面</span>
        </div>
        <el-form label-width="120px" :model="systemConfig">
          <el-form-item>
            <el-radio-group v-model="systemConfig.defaultHomepage">
              <el-radio value="ai">AI 对话</el-radio>
              <el-radio value="classical">经典视图</el-radio>
            </el-radio-group>
          </el-form-item>
        </el-form>
      </div>

      <!-- AI 模型管理 -->
      <div class="config-card">
        <div class="config-card-header">
          <el-icon class="card-icon"><Monitor /></el-icon>
          <h3 class="card-title">AI 模型管理</h3>
          <el-button type="primary" size="small" @click="showAddModelDialog">
            <el-icon><Plus /></el-icon>
            添加模型
          </el-button>
        </div>
        <div v-if="aiModelList.length === 0" class="empty-guide">
          <el-icon class="empty-icon"><Monitor /></el-icon>
          <div class="empty-title">暂未配置 AI 模型</div>
          <div class="empty-desc">添加 AI 模型后，即可在对话中使用智能 SQL 生成与分析功能</div>
          <el-button type="primary" @click="showAddModelDialog">
            <el-icon><Plus /></el-icon>
            添加第一个模型
          </el-button>
        </div>
        <TransitionGroup v-else name="list" tag="div" class="model-list">
          <div v-for="model in aiModelList" :key="model.id"
            :class="['model-item', { 'is-selected': systemConfig.selectedModelId === model.id }]">
            <div class="model-item-info">
              <span class="model-model">{{ model.model }}</span>
              <span class="model-provider">{{ model.provider }}</span>
              <span class="model-caps">
                <el-tag v-for="cap in (model.capabilities || [])" :key="cap" size="small"
                  :type="cap === 'video' ? 'warning' : 'info'">
                  {{ capabilityLabel(cap) }}
                </el-tag>
                <el-tooltip v-if="!model.capabilities" placement="top"
                  content="未显式配置能力，系统按模型名自动推断（可在编辑中固定配置）">
                  <el-tag size="small" type="info" effect="plain">能力自动推断</el-tag>
                </el-tooltip>
              </span>
            </div>
            <div class="model-item-actions">
              <el-tag v-if="systemConfig.selectedModelId === model.id" type="success" size="small">当前使用</el-tag>
              <el-button size="small" text @click="selectModel(model)">
                <el-icon><Check /></el-icon>
                设为默认
              </el-button>
              <el-button size="small" text type="primary" @click="showEditModelDialog(model)">
                <el-icon><Edit /></el-icon>
                编辑
              </el-button>
              <el-button size="small" text type="danger" @click="removeModel(model)">
                <el-icon><Delete /></el-icon>
                删除
              </el-button>
            </div>
          </div>
        </TransitionGroup>
      </div>

      <!-- AI 权限策略 -->
      <div class="config-card" v-if="isRemote">
        <div class="config-card-header">
          <el-icon class="card-icon"><Lock /></el-icon>
          <h3 class="card-title">AI 权限策略</h3>
        </div>
        <el-form label-width="140px" :model="systemConfig">
          <el-form-item label="AI 写双门槛">
            <el-switch v-model="systemConfig.aiPolicyEnforce" />
            <div class="form-hint">
              开启后，AI 写操作要求同一角色同时开启「允许修改数据」与「允许 AI 对话修改数据」。
            </div>
          </el-form-item>
          <el-form-item label="角色能力版本">
            <el-input-number v-model="systemConfig.roleCapabilityVersion" :min="1" :max="2" :step="1" />
            <div class="form-hint">版本 2 支持角色级独立 AI 写开关；修改后需重新进入角色管理页。</div>
          </el-form-item>
        </el-form>
      </div>

      <!-- 外部用户认证 -->
      <div class="config-card" v-if="isRemote">
        <div class="config-card-header">
          <el-icon class="card-icon"><Link /></el-icon>
          <h3 class="card-title">外部用户认证</h3>
        </div>
        <el-form label-width="120px" :model="systemConfig">
          <el-form-item label="认证接口 URL">
            <el-input v-model="systemConfig.outterUser" placeholder="http://localhost:8081/api/login" />
          </el-form-item>
          <el-form-item>
            <el-button type="primary" @click="handleTestOutterUser" :loading="testingOutterUser">
              测试接口
            </el-button>
          </el-form-item>
        </el-form>
      </div>

      <!-- IP 访问控制：仅本地模式生效；远程模式由反向代理/网关控制来源 IP -->
      <div class="config-card" v-if="!isRemote">
        <div class="config-card-header">
          <el-icon class="card-icon"><Lock /></el-icon>
          <h3 class="card-title">IP 访问控制（仅本地模式生效）</h3>
        </div>
        <el-form label-width="120px" :model="systemConfig">
          <el-form-item label="允许的 IP 列表" :error="ipError">
            <el-input v-model="systemConfig.allowedIP" type="textarea" :rows="4"
              placeholder="请输入 IP 地址，每行一个"
              :class="{ 'is-error': ipError }" />
            <div class="form-hint">
              每行一个 IP 地址，例如：127.0.0.1 或 ::1。远程模式不读取该白名单。
            </div>
          </el-form-item>
        </el-form>
      </div>

      <!-- Redis 配置 -->
      <div class="config-card" v-if="isRemote">
        <div class="config-card-header">
          <el-icon class="card-icon"><Coin /></el-icon>
          <h3 class="card-title">Redis 配置</h3>
        </div>
        <el-form label-width="120px" :model="systemConfig">
          <el-form-item label="Redis 地址">
            <el-input v-model="systemConfig.redisAddr" placeholder="127.0.0.1:6379" />
          </el-form-item>
          <el-form-item label="Redis 密码">
            <el-input v-model="systemConfig.redisPassword" placeholder="可选" show-password />
          </el-form-item>
          <el-form-item label="Redis DB">
            <el-input-number v-model="systemConfig.redisDB" :min="0" :max="15" :step="1" />
            <span class="form-hint" style="margin-left: 10px;">Redis 数据库编号，范围 0-15</span>
          </el-form-item>
        </el-form>
      </div>

      <!-- 生物识别配置 -->
      <div class="config-card" v-if="isRemote">
        <div class="config-card-header">
          <el-icon class="card-icon"><User /></el-icon>
          <h3 class="card-title">生物识别配置</h3>
        </div>
        <div class="bio-section">
          <el-alert title="生物识别登录" type="info" :closable="false">
            <div>使用指纹或面容识别快速登录系统，仅在当前设备支持生物识别时可用</div>
          </el-alert>
          <el-form label-width="120px">
            <el-form-item label="设备支持">
              <el-tag :type="bioSupported ? 'success' : 'danger'">
                {{ bioSupported ? '支持' : '不支持' }}
              </el-tag>
            </el-form-item>
            <el-form-item label="已注册">
              <el-tag :type="bioRegistered ? 'success' : 'info'">
                {{ bioRegistered ? '已注册' : '未注册' }}
              </el-tag>
            </el-form-item>
            <el-form-item>
              <el-button type="primary" @click="registerBio" :disabled="!bioSupported || bioRegistering"
                :loading="bioRegistering">
                <el-icon><User /></el-icon>
                {{ bioRegistered ? '重新注册' : '注册生物识别' }}
              </el-button>
              <el-button v-if="bioRegistered" type="danger" @click="removeBio" :loading="bioRemoving">
                <el-icon><Delete /></el-icon>
                删除生物识别
              </el-button>
            </el-form-item>
          </el-form>
        </div>
      </div>
    </template>

    <!-- Sticky Save Bar -->
    <div class="sticky-save-bar">
      <el-button type="primary" @click="saveAllConfig" :loading="savingAll" size="large">
        <el-icon><Check /></el-icon>
        保存所有配置
      </el-button>
    </div>

    <el-dialog v-model="modelDialogVisible" :title="editingModel ? '编辑模型' : '添加模型'" width="600px" :draggable="true" append-to-body>
      <el-form :model="modelForm" label-width="120px">
        <el-form-item label="AI 提供商">
          <el-radio-group v-model="modelForm.provider">
            <el-radio value="openai">OpenAI</el-radio>
            <el-radio value="ollama">Ollama</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="Base URL">
          <el-input v-model="modelForm.baseUrl" placeholder="https://ollama.com" />
        </el-form-item>
        <el-form-item label="Model">
          <el-input v-model="modelForm.model" placeholder="qwen3.5:2b" />
        </el-form-item>
        <el-form-item label="API Key">
          <el-input v-model="modelForm.apiKey" placeholder="sk-...(OpenAI 必填，Ollama 可留空)" show-password />
        </el-form-item>
        <el-form-item label="Temperature">
          <el-slider v-model="modelForm.temperature" :min="0" :max="2" :step="0.1" show-input />
        </el-form-item>
        <el-form-item label="频率惩罚">
          <el-slider v-model="modelForm.frequencyPenalty" :min="0" :max="2" :step="0.1" show-input />
          <span style="font-size: 12px; color: var(--text-tertiary);">按 token 出现频率施加惩罚，抑制重复内容生成（推荐 0.3~0.8）</span>
        </el-form-item>
        <el-form-item label="存在惩罚">
          <el-slider v-model="modelForm.presencePenalty" :min="0" :max="2" :step="0.1" show-input />
          <span style="font-size: 12px; color: var(--text-tertiary);">对已出现过的 token 施加固定惩罚，鼓励多样化表达（推荐 0.1~0.6）</span>
        </el-form-item>
        <el-form-item label="上下文窗口">
          <el-input-number v-model="modelForm.maxContextTokens" :min="0" :step="1000" placeholder="0=自动推断" />
          <span style="margin-left: 10px; font-size: 12px; color: var(--text-tertiary);">模型上下文窗口大小（tokens），0 表示使用默认值 128000</span>
        </el-form-item>
        <el-form-item label="思考模式">
          <el-switch v-model="modelForm.enableThinking" />
          <span style="margin-left: 10px; font-size: 12px; color: var(--text-tertiary);">启用后模型会输出思考过程</span>
        </el-form-item>
        <el-form-item label="模型能力">
          <div class="capability-group">
            <el-checkbox
              v-for="opt in capabilityOptions"
              :key="opt.value"
              :model-value="capabilityChecked(opt.value)"
              @update:model-value="(v) => toggleCapability(opt.value, v)"
            >
              {{ opt.label }}
            </el-checkbox>
            <div class="capability-hint">
              <template v-if="modelForm.capabilities === undefined">
                未配置：系统将按模型名自动推断（如 gpt-4o / qwen-vl 判定为支持图片）
              </template>
              <template v-else>
                已显式配置：仅勾选的能力会被放行，未勾选将拒绝对应用户上传
              </template>
              <el-button
                v-if="modelForm.capabilities !== undefined"
                link
                type="primary"
                size="small"
                @click="resetCapabilitiesToAuto"
              >
                恢复自动推断
              </el-button>
            </div>
            <div class="capability-hint">
              作用：AI 对话中上传图片/视频时的前置校验依据；不支持的能力会在选择文件阶段直接提示并拦截。
            </div>
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="modelDialogVisible = false">取消</el-button>
        <el-button type="primary" @click="testModelConfig" :loading="modelTesting">
          <el-icon><Connection /></el-icon>
          测试
        </el-button>
        <el-button type="primary" @click="saveModel">确定</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { getSystemConfig, saveSystemConfig, saveAIModel, deleteAIModel, selectAIModel, testOutterUser } from '@/api/system'
import { unwrap } from '@/utils/apiResult'
import { testAIConfig } from '@/api/ai'
import { saveUserBio } from '@/api/auth'
import { client, parsers, server } from '@passwordless-id/webauthn'
import { Check, Coin, Connection, Delete, Edit, HomeFilled, Link, Lock, Monitor, Plus, User } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { computed, inject, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useStorage } from '@/composables/useStorage'

const emit = defineEmits(['config-saved'])
const router = useRouter()
const currentUser = inject('currentUser')
const storage = useStorage()

const bioLocalStorageKey = "nway_websql_bio_credential_id"
const bioSupported = ref(false)
const bioRegistered = ref(false)
const bioRegistering = ref(false)
const bioRemoving = ref(false)

const pageLoading = ref(true)

const systemConfig = ref({
  outterUser: '',
  allowedIP: '127.0.0.1\n::1',
  aiModelList: [],
  selectedModelId: '',
  redisAddr: '',
  redisPassword: '',
  redisDB: 0,
  defaultHomepage: 'ai',
  roleCapabilityVersion: 1,
  aiPolicyEnforce: false
})

// IP 格式验证：兼容 IPv6 方括号写法（[::1]），保存前统一去掉方括号
const normalizeIpLine = (line) => {
  const value = String(line || '').trim()
  return value.startsWith('[') && value.endsWith(']') ? value.slice(1, -1).trim() : value
}
const ipError = computed(() => {
  const text = systemConfig.value.allowedIP
  if (!text || !text.trim()) return ''
  const lines = text.split('\n').map(l => l.trim()).filter(l => l !== '')
  const ipRegex = /^(::1|::|(\d{1,3}\.){3}\d{1,3}([\/\d]+)?|\[[0-9a-fA-F:]+\]|[0-9a-fA-F:]+)$/
  for (const line of lines) {
    if (!ipRegex.test(line)) {
      return `IP 格式错误："${line}"`
    }
  }
  return ''
})

const aiModelList = ref([])
const modelDialogVisible = ref(false)
const editingModel = ref(null)
const modelTesting = ref(false)
const testingOutterUser = ref(false)
const savingAll = ref(false)
const isRemote = ref(sessionStorage.getItem('isRemote') === 'true')

const knownContextWindows = {
  'deepseek-v4-flash': 1000000,
  'deepseek-v4-pro': 1000000,
  'gemma4:31b-cloud': 256000
}

const inferContextTokens = (model) => {
  if (!model) return 0
  const lower = model.toLowerCase()
  for (const [k, v] of Object.entries(knownContextWindows)) {
    if (lower.includes(k)) return v
  }
  return 0
}

const modelForm = ref({
  id: '',
  provider: 'ollama',
  baseUrl: '',
  model: '',
  apiKey: '',
  temperature: 0.7,
  frequencyPenalty: 0.5,
  presencePenalty: 0.3,
  maxContextTokens: 0,
  enableThinking: false,
  // capabilities：undefined = 未配置（后端按模型名自动推断）；数组 = 显式配置
  capabilities: undefined
})

// ── 模型能力（vision / video）────────────────────────────────
//
// 与后端 internal/app/system/ai_capability.go 的语义保持一致：
//   - undefined：未配置，由后端按模型名启发式推断（存量模型默认走这条路）；
//   - 数组：显式配置，空数组 = 明确声明仅文本能力（不再推断）。
const capabilityOptions = [
  { value: 'vision', label: '图片理解（vision）' },
  { value: 'video', label: '视频理解（video）' }
]

const capabilityLabel = (cap) => (cap === 'video' ? '视频' : cap === 'vision' ? '图片' : cap)

const capabilityChecked = (value) => {
  const caps = modelForm.value.capabilities
  return Array.isArray(caps) ? caps.includes(value) : false
}

const toggleCapability = (value, checked) => {
  const current = Array.isArray(modelForm.value.capabilities) ? [...modelForm.value.capabilities] : []
  let next = checked ? Array.from(new Set([...current, value])) : current.filter((c) => c !== value)
  // 与后端 NormalizeCapabilities 对齐：视频能力隐含图片能力；
  // 取消图片能力时同步取消视频，避免保存出自相矛盾的配置。
  if (checked && value === 'video' && !next.includes('vision')) next.push('vision')
  if (!checked && value === 'vision') next = next.filter((c) => c !== 'video')
  modelForm.value.capabilities = next
}

// 恢复「未配置」状态：保存时不下发 capabilities 字段，交回后端自动推断
const resetCapabilitiesToAuto = () => {
  modelForm.value.capabilities = undefined
}

watch(() => modelForm.value.model, (newModel) => {
  if (newModel && modelForm.value.maxContextTokens === 0) {
    const inferred = inferContextTokens(newModel)
    if (inferred > 0) {
      modelForm.value.maxContextTokens = inferred
    }
  }
})

const loadSystemConfig = () => {
  pageLoading.value = true
  getSystemConfig().then((resp) => {
    if (resp.data && resp.data.data) {
      const data = resp.data.data
      systemConfig.value.outterUser = data.outterUser || ''
      systemConfig.value.selectedModelId = data.selectedModelId || ''
      systemConfig.value.redisAddr = data.redisAddr || ''
      systemConfig.value.redisPassword = data.redisPassword || ''
      systemConfig.value.redisDB = data.redisDB !== undefined ? data.redisDB : 0
      systemConfig.value.defaultHomepage = data.defaultHomepage || 'ai'
      systemConfig.value.roleCapabilityVersion = data.roleCapabilityVersion ?? 1
      systemConfig.value.aiPolicyEnforce = !!data.aiPolicyEnforce

      if (data.allowedIP && Array.isArray(data.allowedIP)) {
        systemConfig.value.allowedIP = data.allowedIP.map(normalizeIpLine).join('\n')
      }

      if (data.aiModelList && Array.isArray(data.aiModelList)) {
        aiModelList.value = data.aiModelList
        systemConfig.value.aiModelList = data.aiModelList
      } else {
        aiModelList.value = []
        systemConfig.value.aiModelList = []
      }
    }
  }).finally(() => {
    pageLoading.value = false
  })
}

const saveAllConfig = async () => {
  if (ipError.value) {
    ElMessage.warning('请修正 IP 格式错误后再保存')
    return
  }
  savingAll.value = true
  const ips = systemConfig.value.allowedIP
    .split('\n')
    .map(normalizeIpLine)
    .filter(ip => ip !== '')

  try {
    unwrap(await saveSystemConfig({
      aiModelList: aiModelList.value,
      selectedModelId: systemConfig.value.selectedModelId,
      outterUser: systemConfig.value.outterUser,
      allowedIP: ips,
      redisAddr: systemConfig.value.redisAddr,
      redisPassword: systemConfig.value.redisPassword,
      redisDB: systemConfig.value.redisDB,
      defaultHomepage: systemConfig.value.defaultHomepage,
      roleCapabilityVersion: systemConfig.value.roleCapabilityVersion,
      aiPolicyEnforce: systemConfig.value.aiPolicyEnforce
    }))
    ElMessage.success("保存成功")
    storage.setItem('defaultHomepage', systemConfig.value.defaultHomepage)
    emit('config-saved', systemConfig.value)
  } catch (e) {
    ElMessage.error(e?.message || '保存失败')
  } finally {
    savingAll.value = false
  }
}

const showAddModelDialog = () => {
  editingModel.value = null
  modelForm.value = {
    id: '',
    provider: 'ollama',
    baseUrl: '',
    model: '',
    apiKey: '',
    temperature: 0.7,
    frequencyPenalty: 0.5,
    presencePenalty: 0.3,
    maxContextTokens: 0,
    enableThinking: false,
    capabilities: undefined
  }
  modelDialogVisible.value = true
}

const showEditModelDialog = (model) => {
  editingModel.value = model
  modelForm.value = {
    id: model.id,
    provider: model.provider,
    baseUrl: model.baseUrl,
    model: model.model,
    apiKey: model.apiKey || '',
    temperature: model.temperature || 0.7,
    frequencyPenalty: model.frequencyPenalty ?? 0.5,
    presencePenalty: model.presencePenalty ?? 0.3,
    maxContextTokens: model.maxContextTokens || 0,
    enableThinking: model.enableThinking || false,
    // 保留未配置状态（null/undefined）以免保存无关字段时把存量模型变成「显式仅文本」
    capabilities: Array.isArray(model.capabilities) ? [...model.capabilities] : undefined
  }
  modelDialogVisible.value = true
}

const saveModel = () => {
  if (!modelForm.value.baseUrl) {
    ElMessage.warning('请输入 Base URL')
    return
  }
  if (!modelForm.value.model) {
    ElMessage.warning('请输入 Model 名称')
    return
  }

  const payload = { ...modelForm.value }
  // 编辑模式保留原 id，新增模式清空由后端生成
  if (!editingModel.value) {
    payload.id = ''
  }

  saveAIModel(payload).then((resp) => {
    const saved = resp.data?.data
    if (editingModel.value) {
      const idx = aiModelList.value.findIndex(m => m.id === editingModel.value.id)
      if (idx !== -1 && saved) {
        aiModelList.value[idx] = saved
      }
    } else if (saved) {
      aiModelList.value.push(saved)
    }
    modelDialogVisible.value = false
    ElMessage.success(editingModel.value ? '模型已更新' : '模型已添加')
  }).catch(() => {
    ElMessage.error('保存失败')
  })
}

const removeModel = (model) => {
  ElMessageBox.confirm(
    `确定要删除模型 "${model.model}" 吗？`,
    '确认删除',
    { confirmButtonText: '确定', cancelButtonText: '取消', type: 'warning' }
  ).then(() => {
    deleteAIModel(model.id).then(() => {
      aiModelList.value = aiModelList.value.filter(m => m.id !== model.id)
      if (systemConfig.value.selectedModelId === model.id) {
        systemConfig.value.selectedModelId = aiModelList.value.length > 0 ? aiModelList.value[0].id : ''
      }
      ElMessage.success('模型已删除')
    }).catch(() => {
      ElMessage.error('删除失败')
    })
  }).catch(() => {})
}

const selectModel = (model) => {
  selectAIModel(model.id).then(() => {
    systemConfig.value.selectedModelId = model.id
    ElMessage.success(`已选择模型：${model.model}`)
  }).catch(() => {
    ElMessage.error('选择失败')
  })
}

const testModelConfig = () => {
  modelTesting.value = true
  testAIConfig({
    provider: modelForm.value.provider,
    baseUrl: modelForm.value.baseUrl,
    model: modelForm.value.model,
    apiKey: modelForm.value.apiKey
  }).then(() => {
    ElMessage.success("连接成功")
  }).finally(() => {
    modelTesting.value = false
  })
}

const handleTestOutterUser = () => {
  testingOutterUser.value = true
  testOutterUser(systemConfig.value.outterUser)
    .then((resp) => {
      if (resp.data.code === 200) {
        ElMessage.success("测试成功：" + JSON.stringify(resp.data.data))
      } else {
        console.error('[SystemConfig] 外部用户接口测试失败 - msg:', resp.data.msg)
        ElMessage.error("测试失败，请检查接口配置")
      }
    })
    .catch((err) => {
      console.error('[SystemConfig] 外部用户接口测试异常:', err)
      ElMessage.error("测试失败：接口无响应")
    })
    .finally(() => {
      testingOutterUser.value = false
    })
}

const checkBioSupport = () => {
  bioSupported.value = client.isAvailable()
}

const checkBioRegistered = () => {
  const credential = localStorage.getItem(bioLocalStorageKey)
  bioRegistered.value = !!credential
}

const registerBio = async () => {
  if (!bioSupported.value) {
    ElMessage({
      showClose: true,
      message: '您的设备不支持生物识别',
      type: 'error',
    })
    return
  }

  if (!currentUser.value || !currentUser.value.id) {
    console.error('[SystemConfig.vue] 用户未登录，无法注册生物识别')
    ElMessage.error("请先登录")
    return
  }

  bioRegistering.value = true
  let registration = await client.register({
    challenge: server.randomChallenge(),
    user: { id: currentUser.value.id, name: currentUser.value.name }
  })

  const parsed = parsers.parseRegistration(registration)

  storage.setItem(bioLocalStorageKey, JSON.stringify({ id: parsed.credential.id, transports: parsed.credential.transports }))

  saveUserBio(parsed.credential.id).then((resp) => {
    if (resp.data.code == 200) {
      ElMessage("注册成功")
      checkBioRegistered()
    } else {
      console.error('[SystemConfig] 生物识别注册失败 - code:', resp.data.code)
      ElMessage("注册失败")
    }
  }).catch((error) => {
    console.error('[SystemConfig] 生物识别注册异常:', error)
    ElMessage.error("注册失败")
  }).finally(() => {
    bioRegistering.value = false
  })
}

const removeBio = () => {
  storage.removeItem(bioLocalStorageKey)
  ElMessage.success("删除成功")
  checkBioRegistered()
}

onMounted(() => {
  loadSystemConfig()
  checkBioSupport()
  checkBioRegistered()
})
</script>

<style scoped>
/* 高度跟随父级（tab 面板）实际高度，避免用 vh 估算导致内容超出被父级 overflow:hidden 裁掉 */
.system-config {
  padding: 20px;
  max-height: calc(100vh - 95px);
  box-sizing: border-box;
  overflow-y: auto;
}

/* 保存栏左右满宽，视觉上与卡片区对齐 */
.sticky-save-bar {
  margin-left: -20px;
  margin-right: -20px;
}

.model-list-section {
  margin-bottom: 20px;
}

.model-list-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 16px;
  font-weight: 600;
  font-size: 14px;
}

.model-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.model-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 16px;
  border: 1px solid var(--border-primary);
  border-radius: 8px;
  background: var(--bg-secondary);
  transition: all 0.2s ease;
}

.model-item:hover {
  border-color: var(--accent-color);
  background: var(--bg-hover);
}

.model-item.is-selected {
  border-color: var(--success-color);
  background: var(--bg-inline-bar);
}

.model-item-info {
  display: flex;
  align-items: center;
  gap: 12px;
  flex: 1;
}

.model-model {
  font-weight: 600;
  color: var(--text-primary);
  font-size: 14px;
  font-family: monospace;
}

.model-provider {
  font-size: 12px;
  color: var(--text-tertiary);
  background: var(--bg-active);
  padding: 2px 8px;
  border-radius: 4px;
}

/* 模型能力徽标（列表） */
.model-caps {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

/* 模型能力勾选（编辑弹窗） */
.capability-group {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.capability-hint {
  font-size: 12px;
  color: var(--text-tertiary);
  line-height: 1.6;
}

.model-item-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.config-actions {
  margin-top: 20px;
  text-align: center;
  padding-top: 20px;
  border-top: 1px solid var(--border-primary);
}

.bio-section {
  margin-bottom: 20px;
}

:deep(.el-form-item) {
  margin-bottom: 20px;
}

:deep(.el-divider) {
  margin: 20px 0;
}
</style>
