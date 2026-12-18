<template>
  <div class="settings-page">
    <div class="settings-page-head">
      <h2>AI 模型</h2>
      <p>管理可用的 AI 模型与 AI 权限策略。模型增删改即时保存并持久化到共享管理库。</p>
    </div>

    <!-- AI 模型管理 -->
    <div v-loading="pageLoading" class="settings-card">
      <div class="card-head">
        <div>
          <h3>AI 模型管理</h3>
          <p class="card-hint">添加、编辑、设为默认或删除模型；列表直读共享管理库，多实例天然一致。</p>
        </div>
        <el-button type="primary" size="small" @click="showAddModelDialog">
          <el-icon><Plus /></el-icon>
          添加模型
        </el-button>
      </div>

      <div v-if="aiModelList.length === 0" class="empty-guide">
        <el-icon class="empty-icon" :size="30"><Monitor /></el-icon>
        <div class="empty-title">暂未配置 AI 模型</div>
        <div class="empty-desc">添加 AI 模型后，即可在对话中使用智能 SQL 生成与分析功能</div>
        <el-button type="primary" @click="showAddModelDialog">
          <el-icon><Plus /></el-icon>
          添加第一个模型
        </el-button>
      </div>
      <TransitionGroup v-else name="list" tag="div" class="model-list">
        <div
          v-for="model in aiModelList"
          :key="model.id"
          :class="['model-item', { 'is-selected': selectedModelId === model.id }]"
        >
          <div class="model-item-info">
            <span class="model-model">{{ model.model }}</span>
            <span class="model-provider">{{ model.provider }}</span>
            <span class="model-caps">
              <el-tag
                v-for="cap in (model.capabilities || [])"
                :key="cap"
                size="small"
                :type="cap === 'video' ? 'warning' : 'info'"
              >
                {{ capabilityLabel(cap) }}
              </el-tag>
              <el-tooltip
                v-if="!model.capabilities"
                placement="top"
                content="未显式配置能力，系统按模型名自动推断（可在编辑中固定配置）"
              >
                <el-tag size="small" type="info" effect="plain">能力自动推断</el-tag>
              </el-tooltip>
            </span>
          </div>
          <div class="model-item-actions">
            <el-tag v-if="selectedModelId === model.id" type="success" size="small">当前使用</el-tag>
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

    <!-- AI 权限策略（仅远程） -->
    <div v-if="isRemote" class="settings-card policy-card">
      <div class="card-head">
        <div>
          <h3>AI 权限策略</h3>
          <p class="card-hint">策略开关独立保存，保存后本实例立即生效，其他实例随配置修订号同步。</p>
        </div>
      </div>
      <el-form label-width="140px" class="policy-form">
        <el-form-item label="AI 写双门槛">
          <el-switch v-model="policyForm.aiPolicyEnforce" />
          <div class="form-hint">
            开启后，AI 写操作要求同一角色同时开启「允许修改数据」与「允许 AI 对话修改数据」。
          </div>
        </el-form-item>
        <el-form-item label="角色能力版本">
          <el-input-number v-model="policyForm.roleCapabilityVersion" :min="1" :max="2" :step="1" />
          <div class="form-hint">版本 2 支持角色级独立 AI 写开关；修改后需重新进入角色管理页。</div>
        </el-form-item>
      </el-form>
      <div class="card-actions">
        <span v-if="policyDirty" class="dirty-hint"><span class="dirty-dot"></span>有未保存的改动</span>
        <el-button type="primary" :loading="savingPolicy" @click="savePolicy">保存 AI 权限策略</el-button>
      </div>
    </div>

    <!-- 模型编辑弹窗 -->
    <el-dialog
      v-model="modelDialogVisible"
      :title="editingModel ? '编辑模型' : '添加模型'"
      width="600px"
      :draggable="true"
      append-to-body
    >
      <el-form :model="modelForm" label-width="120px">
        <el-form-item label="Base URL">
          <el-input v-model="modelForm.baseUrl" placeholder="https://api.deepseek.com" />
        </el-form-item>
        <el-form-item label="Model">
          <el-input v-model="modelForm.model" placeholder="deepseek-flash" />
        </el-form-item>
        <el-form-item label="API Key">
          <el-input v-model="modelForm.apiKey" placeholder="sk-..." show-password />
        </el-form-item>
        <el-form-item label="Temperature">
          <el-slider v-model="modelForm.temperature" :min="0" :max="2" :step="0.1" show-input />
        </el-form-item>
        <el-form-item label="频率惩罚">
          <el-slider v-model="modelForm.frequencyPenalty" :min="0" :max="2" :step="0.1" show-input />
          <span class="slider-hint">按 token 出现频率施加惩罚，抑制重复内容生成（推荐 0.3~0.8）</span>
        </el-form-item>
        <el-form-item label="存在惩罚">
          <el-slider v-model="modelForm.presencePenalty" :min="0" :max="2" :step="0.1" show-input />
          <span class="slider-hint">对已出现过的 token 施加固定惩罚，鼓励多样化表达（推荐 0.1~0.6）</span>
        </el-form-item>
        <el-form-item label="上下文窗口">
          <el-input-number v-model="modelForm.maxContextTokens" :min="0" :step="1000" placeholder="0=自动推断" />
          <span class="slider-hint">模型上下文窗口大小（tokens），0 表示使用默认值 128000</span>
        </el-form-item>
        <el-form-item label="思考模式">
          <el-switch v-model="modelForm.enableThinking" />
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

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Check, Connection, Delete, Edit, Monitor, Plus } from '@element-plus/icons-vue'
import { getSystemConfig, saveSystemConfig, saveAIModel, deleteAIModel, selectAIModel } from '@/api/system'
import { testAIConfig } from '@/api/ai'
import { unwrap } from '@/utils/apiResult'

interface ModelItem {
  id: string
  provider: string
  baseUrl: string
  model: string
  apiKey?: string
  temperature?: number
  frequencyPenalty?: number
  presencePenalty?: number
  maxContextTokens?: number
  enableThinking?: boolean
  capabilities?: string[] | null
}

const isRemote = ref(sessionStorage.getItem('isRemote') === 'true')
const multiInstance = computed(() => isRemote.value && sessionStorage.getItem('isDesktop') !== 'true')

const pageLoading = ref(true)
const aiModelList = ref<ModelItem[]>([])
const selectedModelId = ref('')

const policyForm = reactive({
  roleCapabilityVersion: 1,
  aiPolicyEnforce: false,
})
const policyInitial = ref('')
const policyDirty = computed(() => policyInitial.value !== '' && policySnapshot() !== policyInitial.value)
const savingPolicy = ref(false)

const policySnapshot = () =>
  JSON.stringify({
    v: policyForm.roleCapabilityVersion,
    enforce: policyForm.aiPolicyEnforce,
  })

function savedMsg(base: string): string {
  return multiInstance.value ? `${base}，所有实例将在数秒内生效` : base
}

async function load() {
  pageLoading.value = true
  try {
    const resp = await getSystemConfig()
    const data = resp.data?.data || {}
    selectedModelId.value = data.selectedModelId || ''
    aiModelList.value = Array.isArray(data.aiModelList) ? data.aiModelList : []
    policyForm.roleCapabilityVersion = data.roleCapabilityVersion ?? 1
    policyForm.aiPolicyEnforce = !!data.aiPolicyEnforce
    policyInitial.value = policySnapshot()
  } catch (e: any) {
    ElMessage.error(e?.message || '加载 AI 配置失败')
  } finally {
    pageLoading.value = false
  }
}

async function savePolicy() {
  savingPolicy.value = true
  try {
    unwrap(
      await saveSystemConfig({
        roleCapabilityVersion: policyForm.roleCapabilityVersion,
        aiPolicyEnforce: policyForm.aiPolicyEnforce,
      }),
    )
    ElMessage.success(savedMsg('已保存'))
    await load()
  } catch (e: any) {
    ElMessage.error(e?.message || '保存失败')
  } finally {
    savingPolicy.value = false
  }
}

// ── 模型对话框 ──
const modelDialogVisible = ref(false)
const editingModel = ref<ModelItem | null>(null)
const modelTesting = ref(false)

const modelForm = ref({
  id: '',
  provider: 'openai',
  baseUrl: '',
  model: '',
  apiKey: '',
  temperature: 0.7,
  frequencyPenalty: 0.5,
  presencePenalty: 0.3,
  maxContextTokens: 0,
  enableThinking: false,
  capabilities: undefined as string[] | undefined,
})

const knownContextWindows: Record<string, number> = {
  'deepseek-v4-flash': 1000000,
  'deepseek-v4-pro': 1000000,
  'gemma4:31b-cloud': 256000,
}

const inferContextTokens = (model: string): number => {
  if (!model) return 0
  const lower = model.toLowerCase()
  for (const [k, v] of Object.entries(knownContextWindows)) {
    if (lower.includes(k)) return v
  }
  return 0
}

const capabilityOptions = [
  { value: 'vision', label: '图片理解（vision）' },
  { value: 'video', label: '视频理解（video）' },
]

const capabilityLabel = (cap: string) => (cap === 'video' ? '视频' : cap === 'vision' ? '图片' : cap)

const capabilityChecked = (value: string) => {
  const caps = modelForm.value.capabilities
  return Array.isArray(caps) ? caps.includes(value) : false
}

const toggleCapability = (value: string, checked: boolean | string | number) => {
  const current = Array.isArray(modelForm.value.capabilities) ? [...modelForm.value.capabilities] : []
  let next = checked
    ? Array.from(new Set([...current, value]))
    : current.filter((c) => c !== value)
  if (checked && value === 'video' && !next.includes('vision')) next.push('vision')
  if (!checked && value === 'vision') next = next.filter((c) => c !== 'video')
  modelForm.value.capabilities = next
}

const resetCapabilitiesToAuto = () => {
  modelForm.value.capabilities = undefined
}

watch(
  () => modelForm.value.model,
  (newModel) => {
    if (newModel && modelForm.value.maxContextTokens === 0) {
      const inferred = inferContextTokens(newModel)
      if (inferred > 0) modelForm.value.maxContextTokens = inferred
    }
  },
)

function showAddModelDialog() {
  editingModel.value = null
  modelForm.value = {
    id: '',
    provider: 'openai',
    baseUrl: '',
    model: '',
    apiKey: '',
    temperature: 0.7,
    frequencyPenalty: 0.5,
    presencePenalty: 0.3,
    maxContextTokens: 0,
    enableThinking: false,
    capabilities: undefined,
  }
  modelDialogVisible.value = true
}

function showEditModelDialog(model: ModelItem) {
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
    capabilities: Array.isArray(model.capabilities) ? [...model.capabilities] : undefined,
  }
  modelDialogVisible.value = true
}

function saveModel() {
  if (!modelForm.value.baseUrl) {
    ElMessage.warning('请输入 Base URL')
    return
  }
  if (!modelForm.value.model) {
    ElMessage.warning('请输入 Model 名称')
    return
  }

  const payload = { ...modelForm.value }
  if (!editingModel.value) payload.id = ''
  const isEdit = !!editingModel.value

  saveAIModel(payload)
    .then(async () => {
      modelDialogVisible.value = false
      ElMessage.success(savedMsg(isEdit ? '模型已更新' : '模型已添加'))
      await load()
    })
    .catch(() => {
      ElMessage.error('保存失败')
    })
}

function removeModel(model: ModelItem) {
  ElMessageBox.confirm(`确定要删除模型 "${model.model}" 吗？`, '确认删除', {
    confirmButtonText: '确定',
    cancelButtonText: '取消',
    type: 'warning',
  })
    .then(() => {
      deleteAIModel(model.id)
        .then(async () => {
          ElMessage.success(savedMsg('模型已删除'))
          await load()
        })
        .catch(() => {
          ElMessage.error('删除失败')
        })
    })
    .catch(() => {})
}

function selectModel(model: ModelItem) {
  selectAIModel(model.id)
    .then(async () => {
      ElMessage.success(savedMsg(`已选择模型：${model.model}`))
      await load()
    })
    .catch(() => {
      ElMessage.error('选择失败')
    })
}

function testModelConfig() {
  modelTesting.value = true
  testAIConfig({
    provider: modelForm.value.provider,
    baseUrl: modelForm.value.baseUrl,
    model: modelForm.value.model,
    apiKey: modelForm.value.apiKey,
    enableThinking: modelForm.value.enableThinking,
  })
    .then(() => {
      ElMessage.success('连接成功')
    })
    .finally(() => {
      modelTesting.value = false
    })
}

onMounted(() => {
  void load()
})
</script>

<style scoped>
.settings-page {
  height: 100%;
  overflow-y: auto;
  box-sizing: border-box;
  padding-right: 4px;
  max-width: 960px;
}

.settings-page-head {
  margin-bottom: 16px;
}

.settings-page-head h2 {
  margin: 0 0 6px;
  font-size: 20px;
  font-weight: 600;
  color: var(--text-primary);
}

.settings-page-head p {
  margin: 0;
  font-size: 12.5px;
  color: var(--text-tertiary);
  line-height: 1.6;
}

.settings-card {
  border-radius: 12px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
  padding: 22px 24px;
  margin-bottom: 16px;
}

.card-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}

.card-head h3 {
  margin: 0 0 4px;
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
}

.card-hint {
  margin: 0;
  font-size: 12px;
  color: var(--text-tertiary);
  line-height: 1.6;
}

.empty-guide {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 36px 16px;
  text-align: center;
}

.empty-icon {
  color: var(--admin-accent-border);
}

.empty-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
}

.empty-desc {
  font-size: 12.5px;
  color: var(--text-tertiary);
  margin-bottom: 6px;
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
  gap: 12px;
  padding: 12px 16px;
  border: 1px solid var(--border-primary);
  border-radius: 8px;
  background: var(--bg-secondary);
  transition: border-color 0.15s ease, background-color 0.15s ease;
  flex-wrap: wrap;
}

.model-item:hover {
  border-color: var(--admin-accent-border);
  background: var(--bg-hover);
}

.model-item.is-selected {
  border-color: var(--success-color);
}

.model-item-info {
  display: flex;
  align-items: center;
  gap: 12px;
  flex: 1;
  min-width: 0;
  flex-wrap: wrap;
}

.model-model {
  font-weight: 600;
  color: var(--text-primary);
  font-size: 14px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}

.model-provider {
  font-size: 12px;
  color: var(--text-tertiary);
  background: var(--bg-active);
  padding: 2px 8px;
  border-radius: 4px;
}

.model-caps {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
}

.model-item-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}

.policy-card {
  margin-bottom: 0;
}

.policy-form :deep(.el-form-item) {
  margin-bottom: 18px;
}

.form-hint {
  width: 100%;
  margin-top: 4px;
  font-size: 12px;
  color: var(--text-tertiary);
  line-height: 1.6;
}

.card-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 12px;
  padding-top: 16px;
  border-top: 1px solid var(--border-secondary);
}

.dirty-hint {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--admin-accent);
}

.dirty-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--admin-accent);
}

.slider-hint {
  margin-left: 10px;
  font-size: 12px;
  color: var(--text-tertiary);
}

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

.list-enter-active,
.list-leave-active {
  transition: all 0.2s ease;
}

.list-enter-from,
.list-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}
</style>
