<template>
  <!-- 管理员驾驶舱 - 数据库监控：连接/库选择 + 复用监控页签，样式与驾驶舱主题保持一致 -->
  <section class="admin-db-monitor" aria-label="数据库监控">
    <div class="section-head">
      <div class="section-head-main">
        <h2 class="section-title">数据库监控</h2>
        <span v-if="selectedIdentity" class="identity-chip">{{ selectedIdentity }}</span>
        <span v-if="selectedConn?.dirName" class="section-sub">{{ selectedConn.dirName }}</span>
      </div>
      <div class="monitor-controls">
        <el-select
          v-model="selectedConnId"
          class="conn-select"
          size="small"
          filterable
          :fit-input-width="false"
          :loading="connLoading"
          :disabled="connections.length === 0"
          placeholder="选择数据库连接"
          aria-label="选择数据库连接"
        >
          <el-option
            v-for="conn in connections"
            :key="conn.connId"
            :label="connLabel(conn)"
            :value="conn.connId"
          >
            <div class="conn-option">
              <span class="conn-option-name">{{ connLabel(conn) }}</span>
              <span v-if="connMeta(conn)" class="conn-option-meta">{{ connMeta(conn) }}</span>
            </div>
          </el-option>
        </el-select>
        <el-select
          v-if="showSchemaSelect"
          v-model="selectedSchema"
          class="schema-select"
          size="small"
          filterable
          clearable
          :value-on-clear="''"
          :loading="schemaLoading"
          placeholder="选择数据库"
          aria-label="选择数据库"
        >
          <el-option v-for="name in schemas" :key="name" :label="name" :value="name" />
        </el-select>
      </div>
    </div>

    <!-- 连接列表加载 / 失败 / 为空 -->
    <div v-if="connLoading && connections.length === 0" class="monitor-card monitor-placeholder">
      <el-icon class="is-loading" :size="20"><Loading /></el-icon>
      <span>正在加载数据库连接…</span>
    </div>
    <div v-else-if="connError && connections.length === 0" class="monitor-card monitor-placeholder is-error">
      <el-icon :size="22"><WarningFilled /></el-icon>
      <span>{{ connError }}</span>
      <el-button type="primary" size="small" @click="loadConnections()">重试</el-button>
    </div>
    <div v-else-if="connections.length === 0" class="monitor-card monitor-placeholder">
      <el-icon :size="22"><ConnectionIcon /></el-icon>
      <span>暂无可监控的数据库连接</span>
      <el-button size="small" @click="goConnSettings">前往连接管理</el-button>
    </div>
    <div v-else-if="!schemaReady" class="monitor-card monitor-placeholder">
      <el-icon class="is-loading" :size="20"><Loading /></el-icon>
      <span>正在加载数据库信息…</span>
    </div>

    <div v-else class="monitor-card">
      <div class="mon-tabs" role="tablist" aria-label="数据库监控页签">
        <button
          v-for="tab in visibleTabs"
          :key="tab.name"
          type="button"
          role="tab"
          class="mon-tab"
          :class="{ 'is-active': activeTab === tab.name }"
          :aria-selected="activeTab === tab.name"
          @click="activeTab = tab.name"
        >
          {{ tab.label }}
        </button>
      </div>
      <div class="mon-panels">
        <div
          v-for="tab in visibleTabs"
          v-show="activeTab === tab.name"
          :key="tab.name"
          class="mon-panel"
          role="tabpanel"
          :aria-label="tab.label"
        >
          <component
            :is="tab.component"
            :ref="tabRefSetter(tab.name)"
            :key="`${selectedConnId}::${selectedSchema}::${tab.name}`"
            :conn-id="selectedConnId"
            :schema="tab.schema ? selectedSchema : undefined"
            :active="activeTab === tab.name"
            :fill="true"
          />
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Connection as ConnectionIcon, Loading, WarningFilled } from '@element-plus/icons-vue'
import { listAdminSchemas, listUserConn, type UserConn } from '@/api/conn'
import { handleError } from '@/utils/errorHandler'
import { dbIdentityText } from '@/utils/dbType'
import { getVisibleMonitorTabs } from '@/components/db-tools/components/monitorTabs'

interface Refreshable {
  refresh?: () => unknown
}

const props = withDefaults(
  defineProps<{
    /** 驾驶舱手动刷新时递增，用于联动刷新连接列表与当前监控页签 */
    refreshTick?: number
  }>(),
  { refreshTick: 0 },
)

const router = useRouter()

const connections = ref<UserConn[]>([])
const connLoading = ref(true)
const connError = ref('')
const selectedConnId = ref('')

const schemas = ref<string[]>([])
const schemaLoading = ref(false)
const schemaReady = ref(false)
const selectedSchema = ref('')

const activeTab = ref('overview')

// 页签组件实例缓存：供驾驶舱刷新联动调用各组件的 refresh
const tabRefs: Record<string, Refreshable | null> = {}

function setTabRef(name: string, el: unknown) {
  tabRefs[name] = (el as Refreshable | null) || null
}

function tabRefSetter(name: string) {
  return (el: unknown) => setTabRef(name, el)
}

const selectedConn = computed(
  () => connections.value.find((c) => c.connId === selectedConnId.value) || null,
)

// 按当前连接数据库类型裁剪页签（如 InnoDB 仅 MySQL/MariaDB 支持）
const visibleTabs = computed(() => getVisibleMonitorTabs(selectedConn.value?.dbType))

const selectedIdentity = computed(() => {
  const c = selectedConn.value
  if (!c) return ''
  return dbIdentityText(c.dbType, c.dbVersion) || c.dbType || ''
})

const isSqliteConn = computed(() => (selectedConn.value?.dbType || '').toLowerCase() === 'sqlite')

const showSchemaSelect = computed(
  () => !isSqliteConn.value && (schemas.value.length > 0 || !!selectedConn.value?.dbSchema),
)

function connLabel(c: UserConn): string {
  return c.name || c.connId
}

function connMeta(c: UserConn): string {
  return [dbIdentityText(c.dbType, c.dbVersion), c.dirName].filter(Boolean).join(' · ')
}

async function loadConnections(silent = false) {
  if (!silent) connLoading.value = true
  try {
    const res = await listUserConn({ skipGlobalError: true })
    const list = Array.isArray(res.data?.data) ? (res.data.data as UserConn[]) : []
    connections.value = list
    connError.value = ''
    if (!list.some((c) => c.connId === selectedConnId.value)) {
      selectedConnId.value = list[0]?.connId || ''
    }
  } catch (e) {
    if (!silent || connections.value.length === 0) {
      connError.value = handleError(e, '加载数据库连接', { silent: true })
    }
  } finally {
    if (!silent) connLoading.value = false
  }
}

let schemaSeq = 0

// 加载当前连接的库列表并确定默认 schema；SQLite 无需 schema 选择，直接放行
async function loadSchemas(connId: string) {
  const seq = ++schemaSeq
  const conn = connections.value.find((c) => c.connId === connId)
  const dbType = (conn?.dbType || '').toLowerCase()
  const preferred = (conn?.dbSchema || '').trim()

  schemaLoading.value = false
  schemas.value = []
  selectedSchema.value = preferred
  schemaReady.value = false

  if (!connId || dbType === 'sqlite') {
    schemaReady.value = true
    return
  }

  schemaLoading.value = true
  try {
    const res = await listAdminSchemas(connId, { skipGlobalError: true })
    if (seq !== schemaSeq) return
    const fetched = Array.isArray(res.data?.data) ? (res.data.data as string[]) : []
    const list = preferred && !fetched.includes(preferred) ? [preferred, ...fetched] : fetched
    schemas.value = list
    if (!preferred) {
      // MySQL/MariaDB 未配置默认库时优先选择首个业务库，避免落到系统库
      const systemSchemas = new Set(['information_schema', 'mysql', 'performance_schema', 'sys'])
      const isMysql = dbType === 'mysql' || dbType === 'mariadb'
      selectedSchema.value = isMysql
        ? list.find((name) => !systemSchemas.has(name.toLowerCase())) || ''
        : ''
    }
  } catch {
    if (seq !== schemaSeq) return
    // 连接异常或数据库不支持列举 schema 时保留连接默认 schema
  } finally {
    if (seq === schemaSeq) {
      schemaLoading.value = false
      schemaReady.value = true
    }
  }
}

watch(selectedConnId, (id) => {
  void loadSchemas(id)
})

// 切换连接后若当前页签对新数据库类型不可见，回退到首个可见页签
watch(visibleTabs, (tabs) => {
  if (tabs.length && !tabs.some((tab) => tab.name === activeTab.value)) {
    activeTab.value = tabs[0].name
  }
})

async function refreshFromParent() {
  const before = selectedConnId.value
  await loadConnections(true)
  if (selectedConnId.value !== before) return
  const inst = tabRefs[activeTab.value]
  if (inst && typeof inst.refresh === 'function') {
    try {
      await inst.refresh()
    } catch {
      // 子组件内部已展示错误
    }
  }
}

watch(
  () => props.refreshTick,
  () => {
    void refreshFromParent()
  },
)

function goConnSettings() {
  void router.push('/admin/settings/connections')
}

onMounted(() => {
  void loadConnections()
})
</script>

<style scoped>
.admin-db-monitor {
  /* 将 db-tools 变量映射到管理员主题令牌，使复用页签与驾驶舱视觉一致 */
  --db-accent: var(--admin-accent);
  --db-card-bg: var(--bg-primary);
  --db-card-border: var(--border-primary);
  --db-card-shadow: none;
  --db-text-primary: var(--text-primary);
  --db-text-secondary: var(--text-secondary);
  --db-text-tertiary: var(--text-tertiary);
  --db-bg-secondary: var(--bg-secondary);
  --db-bg-hover: var(--admin-accent-soft);
  --db-border-light: var(--border-primary);
  --db-code-bg: var(--bg-secondary);
  --db-code-border: var(--border-primary);
  --db-success: var(--success-color, #67c23a);
  --db-warning: var(--warning-color, #e6a23c);
  --db-danger: var(--danger-color, #f56c6c);
  --db-info: var(--text-tertiary);

  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.section-head {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px 16px;
  flex-wrap: wrap;
}

.section-head-main {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 8px;
  min-width: 0;
}

.section-title {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
  letter-spacing: 0.2px;
  white-space: nowrap;
}

.identity-chip {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  color: var(--admin-accent);
  background: var(--admin-accent-soft);
  border: 1px solid var(--admin-accent-border);
  white-space: nowrap;
}

.section-sub {
  font-size: 12px;
  color: var(--text-tertiary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.monitor-controls {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-left: auto;
}

.conn-select {
  width: 260px;
  max-width: 260px;
}

.schema-select {
  width: 150px;
  max-width: 150px;
}

.conn-select :deep(.el-select__wrapper),
.schema-select :deep(.el-select__wrapper) {
  min-height: 30px;
  padding: 0 10px;
  border-radius: 8px;
  border: 1px solid var(--border-secondary);
  background: var(--bg-primary);
  box-shadow: none;
  font-size: 12.5px;
}

.conn-select :deep(.el-select__wrapper:hover),
.conn-select :deep(.el-select__wrapper.is-focused),
.schema-select :deep(.el-select__wrapper:hover),
.schema-select :deep(.el-select__wrapper.is-focused) {
  border-color: var(--admin-accent-border);
  box-shadow: none;
}

.conn-select :deep(.el-select__placeholder),
.schema-select :deep(.el-select__placeholder) {
  color: var(--text-secondary);
}

.conn-option {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  min-width: 0;
}

.conn-option-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-primary);
  font-size: 12.5px;
}

.conn-option-meta {
  flex-shrink: 0;
  color: var(--text-tertiary);
  font-size: 11px;
  white-space: nowrap;
}

.monitor-card {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: 12px 14px;
  border-radius: 12px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
  overflow: hidden;
}

.monitor-placeholder {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: 180px;
  color: var(--text-tertiary);
  font-size: 12.5px;
  text-align: center;
}

.monitor-placeholder .el-icon {
  color: var(--admin-accent-border);
}

.monitor-placeholder.is-error .el-icon {
  color: var(--danger-color, #f56c6c);
}

/* 页签：胶囊按钮风格，与驾驶舱实例切换保持一致 */
.mon-tabs {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding-bottom: 10px;
  margin-bottom: 12px;
  border-bottom: 1px dashed var(--border-secondary);
}

.mon-tab {
  display: inline-flex;
  align-items: center;
  height: 30px;
  padding: 0 12px;
  border-radius: 999px;
  border: 1px solid var(--border-primary);
  background: var(--bg-secondary);
  color: var(--text-secondary);
  font-size: 12.5px;
  line-height: 1;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 0.15s ease, background-color 0.15s ease, color 0.15s ease, box-shadow 0.15s ease;
}

.mon-tab:hover {
  border-color: color-mix(in srgb, var(--admin-accent) 55%, var(--border-primary));
  color: var(--text-primary);
}

.mon-tab.is-active {
  border-color: var(--admin-accent);
  background: color-mix(in srgb, var(--admin-accent) 12%, var(--bg-primary));
  color: color-mix(in srgb, var(--admin-accent) 76%, var(--text-primary));
  font-weight: 600;
  box-shadow: 0 2px 8px color-mix(in srgb, var(--admin-accent) 16%, transparent);
}

.mon-panels {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.mon-panel {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

@media (max-width: 1023px) {
  .monitor-controls {
    width: 100%;
    margin-left: 0;
  }

  .conn-select {
    flex: 1 1 220px;
    width: auto;
    max-width: none;
  }

  .schema-select {
    flex: 0 1 160px;
    width: auto;
    max-width: none;
  }
}

@media (max-width: 767px) {
  .monitor-card {
    padding: 10px;
  }

  .conn-select,
  .schema-select {
    flex: 1 1 100%;
    width: 100%;
  }
}
</style>
