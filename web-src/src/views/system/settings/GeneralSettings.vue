<template>
  <div class="settings-page">
    <div class="settings-page-head">
      <h2>通用设置</h2>
      <p>配置系统默认首页与本地模式访问控制。每张卡片独立保存，仅提交本卡片字段。</p>
    </div>

    <div v-loading="loading" class="settings-card">
      <section class="card-section">
        <div class="section-head">
          <h3>默认首页</h3>
          <span class="section-hint">用户登录后默认进入的页面（远程管理员默认进入管理驾驶舱，不受此项影响）</span>
        </div>
        <el-radio-group v-model="form.defaultHomepage" class="homepage-group">
          <el-radio value="ai">AI 对话</el-radio>
          <el-radio value="classical">经典视图</el-radio>
        </el-radio-group>
      </section>

      <section class="card-section">
        <div class="section-head">
          <h3>驾驶舱运行指标保留</h3>
          <span class="section-hint">
            运行状态与连接池趋势的采样数据最多保留 7 天，可按需设置为 1-7 天；过期数据每小时自动清理
          </span>
        </div>
        <div class="retention-row">
          <el-input-number v-model="form.metricRetentionDays" :min="1" :max="7" :step="1" step-strictly />
          <span class="retention-unit">天</span>
        </div>
      </section>

      <section v-if="!isRemote" class="card-section">
        <div class="section-head">
          <h3>IP 访问控制（仅本地模式生效）</h3>
          <span class="section-hint">每行一个 IP 地址，例如：127.0.0.1 或 ::1；远程模式不读取该白名单</span>
        </div>
        <el-input
          v-model="form.allowedIP"
          type="textarea"
          :rows="5"
          placeholder="请输入 IP 地址，每行一个"
          class="ip-textarea"
        />
        <div v-if="ipError" class="field-error">{{ ipError }}</div>
      </section>

      <div class="card-actions">
        <span v-if="dirty" class="dirty-hint"><span class="dirty-dot"></span>有未保存的改动</span>
        <el-button type="primary" :loading="saving" @click="save">保存通用设置</el-button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { getSystemConfig, saveSystemConfig } from '@/api/system'
import { unwrap } from '@/utils/apiResult'
import { useStorage } from '@/composables/useStorage'
import { resetDefaultHomepageCache } from '@/router'

const storage = useStorage()
const isRemote = ref(sessionStorage.getItem('isRemote') === 'true')
const multiInstance = computed(() => isRemote.value && sessionStorage.getItem('isDesktop') !== 'true')

const loading = ref(false)
const saving = ref(false)
const initialSnapshot = ref('')

const form = reactive({
  defaultHomepage: 'ai',
  metricRetentionDays: 7,
  allowedIP: '127.0.0.1\n::1',
})

const normalizeIpLine = (line: string) => {
  const value = String(line || '').trim()
  return value.startsWith('[') && value.endsWith(']') ? value.slice(1, -1).trim() : value
}

const parsedIPs = computed(() =>
  form.allowedIP
    .split('\n')
    .map(normalizeIpLine)
    .filter((ip) => ip !== ''),
)

const ipError = computed(() => {
  if (isRemote.value) return ''
  const lines = parsedIPs.value
  if (lines.length === 0) return ''
  const ipRegex = /^(::1|::|(\d{1,3}\.){3}\d{1,3}([\/\d]+)?|\[[0-9a-fA-F:]+\]|[0-9a-fA-F:]+)$/
  for (const line of lines) {
    if (!ipRegex.test(line)) return `IP 格式错误："${line}"`
  }
  return ''
})

const snapshot = computed(() =>
  JSON.stringify({
    homepage: form.defaultHomepage,
    metricRetentionDays: form.metricRetentionDays,
    allowedIP: isRemote.value ? '' : parsedIPs.value.join('\n'),
  }),
)
const dirty = computed(() => initialSnapshot.value !== '' && snapshot.value !== initialSnapshot.value)

async function load() {
  loading.value = true
  try {
    const resp = await getSystemConfig()
    const data = resp.data?.data || {}
    form.defaultHomepage = data.defaultHomepage === 'classical' ? 'classical' : 'ai'
    const retentionDays = Number(data.metricRetentionDays)
    form.metricRetentionDays =
      Number.isFinite(retentionDays) && retentionDays >= 1 && retentionDays <= 7 ? Math.round(retentionDays) : 7
    if (Array.isArray(data.allowedIP)) {
      form.allowedIP = data.allowedIP.map(normalizeIpLine).join('\n')
    }
    initialSnapshot.value = snapshot.value
  } catch (e: any) {
    ElMessage.error(e?.message || '加载通用设置失败')
  } finally {
    loading.value = false
  }
}

async function save() {
  if (ipError.value) {
    ElMessage.warning('请修正 IP 格式错误后再保存')
    return
  }
  saving.value = true
  try {
    const payload: Record<string, unknown> = {
      defaultHomepage: form.defaultHomepage,
      metricRetentionDays: form.metricRetentionDays,
    }
    if (!isRemote.value) payload.allowedIP = parsedIPs.value
    unwrap(await saveSystemConfig(payload))
    storage.setItem('defaultHomepage', form.defaultHomepage)
    resetDefaultHomepageCache()
    ElMessage.success(multiInstance.value ? '已保存，所有实例将在数秒内生效' : '已保存')
    // 保存后重新拉取当前卡片最新值（多实例并发编辑 last-write-wins）
    await load()
  } catch (e: any) {
    ElMessage.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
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
  max-width: 920px;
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
}

.card-section {
  padding-bottom: 20px;
  margin-bottom: 20px;
  border-bottom: 1px solid var(--border-secondary);
}

.section-head {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin-bottom: 12px;
}

.section-head h3 {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
}

.section-hint {
  font-size: 12px;
  color: var(--text-tertiary);
  line-height: 1.6;
}

.homepage-group {
  margin-top: 4px;
}

.retention-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.retention-unit {
  font-size: 13px;
  color: var(--text-secondary);
}

.ip-textarea :deep(.el-textarea__inner) {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 13px;
}

.field-error {
  margin-top: 8px;
  font-size: 12px;
  color: var(--danger-color, #f56c6c);
}

.card-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 12px;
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
</style>
