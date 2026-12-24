<template>
  <div class="admin-scope admin-overview">
    <div class="admin-shell">
      <!-- 顶部身份条 -->
      <header class="identity-bar admin-identity-bar">
        <div class="identity-left">
          <button type="button" class="identity-title" title="管理驾驶舱" @click="goDashboard">
            <span class="identity-diamond">◆</span>
            <span class="identity-name">管理驾驶舱</span>
          </button>
          <span class="role-badge role-badge--admin">管理员</span>
          <span class="identity-meta">
            {{ modeText }}
            <template v-if="overview"> · 实例 {{ overview.runtime.instancesOnline }}/{{ overview.runtime.instancesTotal }} 在线</template>
          </span>
        </div>
        <div class="identity-right">
          <div class="view-switch" role="tablist" aria-label="驾驶舱视图">
            <button
              type="button"
              role="tab"
              class="view-switch-btn"
              :class="{ 'is-active': view === 'overview' }"
              :aria-selected="view === 'overview'"
              @click="view = 'overview'"
            >
              总览
            </button>
            <button
              type="button"
              role="tab"
              class="view-switch-btn"
              :class="{ 'is-active': view === 'monitor' }"
              :aria-selected="view === 'monitor'"
              @click="view = 'monitor'"
            >
              数据库监控
            </button>
          </div>
          <AdminTopActions
            variant="bar"
            :show-audit-log="true"
            :show-settings="true"
            :show-refresh="true"
            :refreshing="refreshing"
            @refresh="manualRefresh"
          />
        </div>
      </header>

      <main class="overview-body">
        <div v-if="error && view === 'overview' && overview" class="inline-error">
          <span>{{ error }}</span>
          <el-button link type="primary" size="small" @click="load()">重试</el-button>
        </div>

        <!-- 数据库监控：整屏视图，保持现有连接/库选择与监控页签能力 -->
        <AdminDbMonitor v-if="view === 'monitor'" :refresh-tick="monitorRefreshTick" />

        <template v-else>
          <!-- 首屏骨架屏（与一屏布局同结构，避免布局跳动） -->
          <template v-if="initialLoading && !overview">
            <div class="skeleton-section">
              <div class="skeleton skeleton-title"></div>
              <div class="skeleton-kpis">
                <div v-for="i in 6" :key="i" class="skeleton skeleton-kpi"></div>
              </div>
            </div>
            <div class="skeleton-section">
              <div class="skeleton skeleton-title"></div>
              <div class="skeleton-charts">
                <div class="skeleton skeleton-chart"></div>
                <div class="skeleton skeleton-chart"></div>
              </div>
              <div class="skeleton skeleton-main"></div>
            </div>
          </template>

          <!-- 接口失败且无数据：卡片内错误提示 + 重试 -->
          <div v-else-if="error && !overview" class="error-card">
            <el-icon :size="28"><WarningFilled /></el-icon>
            <div class="error-title">加载概览数据失败</div>
            <div class="error-desc">{{ error }}</div>
            <el-button type="primary" @click="load()">重试</el-button>
          </div>

          <template v-else-if="overview">
            <!-- 使用情况统计 -->
            <section class="overview-section">
              <div class="section-head">
                <h2 class="section-title">系统使用情况</h2>
                <span class="section-meta">更新于 {{ updatedText }}</span>
              </div>
              <OverviewStatCards :usage="overview.usage" />
            </section>

            <!-- 运行状态：一屏总览（实例状态 + 管理库 + 使用趋势），明细在抽屉下钻 -->
            <section class="overview-section">
              <div class="section-head">
                <h2 class="section-title">系统运行状态</h2>
              </div>
              <RuntimeStatusPanel
                :runtime="overview.runtime"
                :instances="overview.instances"
                :ai="overview.ai"
                :usage="overview.usage"
                :refresh-key="overview.generatedAt"
              />
            </section>
          </template>
        </template>
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { WarningFilled } from '@element-plus/icons-vue'
import { getAdminOverview, type AdminOverview } from '@/api/admin'
import { useTheme } from '@/utils/useTheme'
import AdminTopActions from './components/AdminTopActions.vue'
import OverviewStatCards from './components/OverviewStatCards.vue'
import RuntimeStatusPanel from './components/RuntimeStatusPanel.vue'
import AdminDbMonitor from './components/AdminDbMonitor.vue'

type CockpitView = 'overview' | 'monitor'

const router = useRouter()
const { initTheme } = useTheme()

const overview = ref<AdminOverview | null>(null)
const initialLoading = ref(true)
const refreshing = ref(false)
const error = ref('')
const lastUpdated = ref<Date | null>(null)
const view = ref<CockpitView>('overview')

let inFlight = false
let pollTimer: number | null = null
const POLL_INTERVAL = 30000
// 手动刷新联动信号：递增后驱动数据库监控区块刷新连接列表与当前页签
const monitorRefreshTick = ref(0)

async function load(opts: { manual?: boolean; initial?: boolean } = {}) {
  if (inFlight) return
  inFlight = true
  if (opts.manual) refreshing.value = true
  if (opts.initial) initialLoading.value = true
  try {
    const resp = await getAdminOverview()
    const data = resp.data?.data
    if (!data) throw new Error(resp.data?.msg || '响应数据为空')
    overview.value = data
    error.value = ''
    const ts = data.generatedAt ? new Date(data.generatedAt) : new Date()
    lastUpdated.value = Number.isNaN(ts.getTime()) ? new Date() : ts
  } catch (e: any) {
    if (opts.manual) {
      if (overview.value) ElMessage.error(e?.message || '刷新失败')
      else error.value = e?.message || '请求失败'
    } else if (!overview.value) {
      error.value = e?.message || '请求失败'
    }
    // 自动刷新失败且已有数据时静默保留旧数据
  } finally {
    inFlight = false
    if (opts.manual) refreshing.value = false
    if (opts.initial) initialLoading.value = false
  }
}

function manualRefresh() {
  monitorRefreshTick.value++
  void load({ manual: true })
}

function startPolling() {
  stopPolling()
  pollTimer = window.setInterval(() => {
    if (!document.hidden) void load()
  }, POLL_INTERVAL)
}

function stopPolling() {
  if (pollTimer !== null) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

function onVisibilityChange() {
  if (!document.hidden) void load()
}

const modeText = computed(() => {
  if (overview.value) {
    if (overview.value.runtime.isDesktop) return '桌面模式'
    if (overview.value.runtime.mode === 'remote') return '远程模式'
    return '本地模式'
  }
  if (sessionStorage.getItem('isDesktop') === 'true') return '桌面模式'
  return sessionStorage.getItem('isRemote') === 'true' ? '远程模式' : '本地模式'
})

const updatedText = computed(() => {
  const d = lastUpdated.value
  if (!d) return '—'
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
})

function goDashboard() {
  if (router.currentRoute.value.path !== '/admin') router.push('/admin')
}

onMounted(() => {
  initTheme()
  void load({ initial: true })
  startPolling()
  document.addEventListener('visibilitychange', onVisibilityChange)
})

onBeforeUnmount(() => {
  stopPolling()
  document.removeEventListener('visibilitychange', onVisibilityChange)
})
</script>

<style scoped>
/* 一屏驾驶舱：页面自身不滚动，内容区超出时在 overview-body 内部滚动 */
.admin-overview {
  height: 100vh;
  background: var(--bg-tertiary);
  overflow: hidden;
}

.admin-shell {
  width: 100%;
  max-width: 1580px;
  height: 100%;
  margin: 0 auto;
  padding: 12px 24px 14px;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
}

/* 身份条 */
.identity-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px 16px;
  padding: 10px 18px;
  border-radius: 12px;
  background: var(--admin-gradient);
  color: #ffffff;
  box-shadow: 0 8px 24px rgba(76, 29, 149, 0.18);
  flex-shrink: 0;
}

.identity-left {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
  flex-wrap: wrap;
}

.identity-right {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
  flex-wrap: wrap;
  justify-content: flex-end;
}

.identity-title {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 0;
  border: none;
  background: transparent;
  color: inherit;
  cursor: pointer;
  font-size: 20px;
  font-weight: 600;
  letter-spacing: 0.3px;
  line-height: 1.2;
}

.identity-title:hover {
  opacity: 0.9;
}

.identity-diamond {
  font-size: 16px;
  color: rgba(255, 255, 255, 0.82);
}

.identity-meta {
  font-size: 12.5px;
  color: rgba(255, 255, 255, 0.78);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

/* 总览 / 数据库监控 视图切换 */
.view-switch {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border-radius: 8px;
  background: rgba(255, 255, 255, 0.12);
  border: 1px solid rgba(255, 255, 255, 0.24);
}

.view-switch-btn {
  height: 26px;
  padding: 0 12px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: rgba(255, 255, 255, 0.82);
  font-size: 12.5px;
  line-height: 1;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.view-switch-btn:hover {
  color: #ffffff;
}

.view-switch-btn.is-active {
  background: rgba(255, 255, 255, 0.92);
  color: #4c1d95;
  font-weight: 600;
}

.overview-body {
  margin-top: 10px;
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.overview-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
  flex-shrink: 0;
}

.section-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.section-title {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
  letter-spacing: 0.2px;
}

.section-meta {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  color: var(--text-tertiary);
  font-variant-numeric: tabular-nums;
}

/* 骨架屏 */
.skeleton-section {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.skeleton {
  border-radius: 12px;
  background: linear-gradient(90deg, var(--bg-secondary) 25%, var(--bg-primary) 37%, var(--bg-secondary) 63%);
  background-size: 400% 100%;
  animation: skeleton-shimmer 1.4s ease infinite;
}

.skeleton-title {
  width: 140px;
  height: 18px;
}

.skeleton-kpis {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 12px;
}

.skeleton-kpi {
  height: 68px;
}

.skeleton-charts {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 12px;
}

.skeleton-chart {
  height: clamp(180px, 26vh, 260px);
}

.skeleton-main {
  height: clamp(320px, 48vh, 560px);
}

@keyframes skeleton-shimmer {
  0% {
    background-position: 100% 50%;
  }
  100% {
    background-position: 0 50%;
  }
}

/* 错误态 */
.error-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 56px 24px;
  border-radius: 12px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
  color: var(--text-tertiary);
}

.error-card .el-icon {
  color: var(--danger-color, #f56c6c);
}

.error-title {
  font-size: 15px;
  font-weight: 600;
  color: var(--text-primary);
}

.error-desc {
  font-size: 12.5px;
  color: var(--text-tertiary);
  margin-bottom: 6px;
}

.inline-error {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 14px;
  border-radius: 8px;
  background: var(--admin-accent-soft);
  border: 1px solid var(--admin-accent-border);
  color: var(--admin-accent);
  font-size: 12.5px;
  flex-shrink: 0;
}

@media (max-width: 1023px) {
  .skeleton-kpis {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .skeleton-charts {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 767px) {
  .admin-shell {
    padding: 10px 12px 14px;
  }

  .identity-bar {
    flex-wrap: wrap;
    padding: 10px 12px;
  }

  .identity-title {
    font-size: 18px;
  }

  .skeleton-kpis {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
