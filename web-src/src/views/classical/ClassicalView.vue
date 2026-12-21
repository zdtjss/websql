<template>
  <div class="classical-layout">
    <!-- 对象面板 -->
    <ClassicalObjectPanel
      v-show="!focusMode && !panelCollapsed"
      ref="objectPanelRef"
      :style="{ width: panelWidth + 'px' }"
      :scope="scope"
      :schemas="currentSchemas"
      :schemas-loading="schemasLoading"
      :schemas-error="schemasError"
      :objects="objectsApi"
      :recent-objects="recentForCurrentConn"
      :active-table-key="activeBrowserKey"
      :can-manage-db="canManageDb"
      :can-open-settings="canOpenSettings"
      :refreshing="refreshing"
      :current-user="currentUser"
      :is-remote="isRemote"
      :login-succ="loginSucc"
      :show-login-btn="showLoginBtn"
      @open-connection-switcher="onPanelOpenSwitcher"
      @update:schema="onPanelSchemaChange"
      @new-query="openQueryForScope(scope)"
      @open-table-manager="openTableManagerForScope(scope)"
      @refresh="refreshCurrent"
      @open-data-browser="openDataBrowser"
      @remove-recent="onPanelRemoveRecent"
      @clear-recent="onPanelClearRecent"
      @generate-query="onPanelGenerateQuery"
      @view-table-info="onPanelViewTableInfo"
      @view-view-info="onPanelViewViewInfo"
      @view-object-ddl="onPanelViewObjectDdl"
      @tool="handleToolboxTool"
      @toggle-theme="toggleTheme"
      @login="toLogin"
      @logout="logout"
      @change-password="changePwdDialogVisible = true"
      @bio="bioDialogVisible = true"
    />

    <div
      v-show="!focusMode && !panelCollapsed"
      class="cv-resizer"
      role="separator"
      aria-orientation="vertical"
      title="拖动调整宽度，双击复位"
      @mousedown="onResizerMouseDown"
      @dblclick="resetPanelWidth"
    ></div>

    <!-- 工作区 -->
    <main class="cv-workspace">
      <ClassicalWorkBar
        :tabs="editableTabs"
        :active-tab-id="editableTabsValue"
        :scope="scope"
        :connections="connections"
        :schemas-by-conn="schemasByConn"
        :schemas-loading-by-conn="schemasLoadingByConn"
        :schemas-error-by-conn="schemasErrorByConn"
        :focus-mode="focusMode"
        @update:active-tab-id="onActivateTab"
        @create="onCreateQueryWithScope"
        @load-schemas="loadSchemasForConn"
        @close="closeTab"
        @close-others="closeOthers"
        @close-right="closeRight"
        @close-all="closeAll"
        @open-finder="openFinder"
        @toggle-focus="toggleFocusMode"
      />
      <div class="cv-workspace-body">
        <el-tabs v-if="editableTabs.length > 0" v-model="editableTabsValue" class="cv-tabs">
          <el-tab-pane v-for="item in editableTabs" :key="item.tabId" :name="item.tabId" lazy>
            <div class="cv-pane">
              <div v-if="item.loading" class="tab-loading">
                <el-icon class="is-loading" :size="24"><Loading /></el-icon>
                <span>正在加载表和字段数据...</span>
              </div>
              <component
                v-else
                :is="tabComponent(item)"
                v-bind="tabBindings(item)"
                :ref="(el) => setTabRef(item.tabId, el)"
              />
            </div>
          </el-tab-pane>
        </el-tabs>
        <EmptyWorkspace
          v-else
          :scope="scope"
          :can-create="canCreateQuery"
          :recent-objects="emptyRecentObjects"
          @new-query="newSqlTab"
          @open-finder="openFinder('jump')"
          @open-data-browser="openDataBrowser"
          @open-ai="openAiChat"
        />
      </div>
    </main>

    <!-- 连接切换浮层（点击固定） -->
    <ConnectionSwitcherPopover
      mode="full"
      :visible="switcher.visible"
      :connections="connections"
      :active-conn-id="scope.connId"
      :pinned-ids="pinnedConnIds"
      :left="switcher.left"
      :top="switcher.top"
      @select="onSwitcherSelect"
      @toggle-pin="onTogglePin"
      @close="switcher.visible = false"
    />

    <!-- 查找面板（跳转 / 全局搜索） -->
    <ClassicalFinder
      v-model:visible="finderVisible"
      :initial-tab="finderTab"
      :scope="scope"
      :connections="connections"
      :recent-objects="recentObjects"
      :objects="objectsApi"
      @select-connection="onFinderSelectConnection"
      @open-data-browser="openDataBrowser"
      @generate-query="onFinderGenerateQuery"
      @open-structure="onFinderOpenStructure"
      @run-command="onFinderRunCommand"
      @global-select="onGlobalSearchSelect"
    />

    <!-- 表管理对话框 -->
    <el-dialog v-model="tableMgntDialogVisible" :title="tableMgntTitle"
      @close="tableMgntDialogVisible = false; tableMeta = {}" :draggable="true" destroy-on-close width="1060px"
      class="classical-dialog">
      <TableEditor v-if="tableMgntDialogVisible" :tableMeta="tableMeta" @tableDrop="tableMgntDialogVisible = false; tableMeta = {}" />
      <template #footer>
        <el-button @click="tableMgntDialogVisible = false; tableMeta = {}">关闭</el-button>
      </template>
    </el-dialog>

    <!-- 视图查看对话框 -->
    <el-dialog v-model="viewDialogVisible" :title="tableMgntTitle" @close="viewDialogVisible = false; tableMeta = {}"
      :draggable="true" destroy-on-close width="1060px" class="classical-dialog">
      <ViewDialog v-if="viewDialogVisible" :tableMeta="tableMeta" />
      <template #footer>
        <el-button @click="viewDialogVisible = false; tableMeta = {}">关闭</el-button>
      </template>
    </el-dialog>

    <!-- 登录对话框 -->
    <el-dialog v-model="loginDialogVisible" @close="loginDialogVisible = false" width="380px" :draggable="true" @keyup.enter="login"
      @opened="focusLoginName" class="login-dialog">
      <template #header>
        <div class="login-header">
          <span class="login-icon">🔐</span>
          <span>登录</span>
        </div>
      </template>
      <el-form ref="loginFormRef" :model="loginForm" :rules="loginRules" label-width="80px">
        <el-form-item label="用户名" prop="name">
          <el-input ref="loginName" v-model="loginForm.name" placeholder="请输入用户名" />
        </el-form-item>
        <el-form-item label="密码" prop="password">
          <el-input v-model="loginForm.password" type="password" placeholder="请输入密码" show-password />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="loginDialogVisible = false">取消</el-button>
        <el-button type="primary" @click="login" :loading="logining">登录</el-button>
      </template>
    </el-dialog>

    <!-- 修改密码对话框 -->
    <el-dialog v-model="changePwdDialogVisible" width="400px" :draggable="true" @keyup.enter="submitChangePassword" class="login-dialog">
      <template #header>
        <div class="login-header">
          <span class="login-icon">🔑</span>
          <span>修改密码</span>
        </div>
      </template>
      <el-form ref="changePwdFormRef" :model="changePwdForm" :rules="changePwdRules" label-width="90px">
        <el-form-item label="旧密码" prop="oldPassword">
          <el-input v-model="changePwdForm.oldPassword" type="password" placeholder="请输入旧密码" show-password />
        </el-form-item>
        <el-form-item label="新密码" prop="newPassword">
          <el-input v-model="changePwdForm.newPassword" type="password" placeholder="请输入新密码（至少6位）" show-password />
        </el-form-item>
        <el-form-item label="确认密码" prop="confirmPassword">
          <el-input v-model="changePwdForm.confirmPassword" type="password" placeholder="请再次输入新密码" show-password />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="changePwdDialogVisible = false">取消</el-button>
        <el-button type="primary" @click="submitChangePassword" :loading="changingPwd">确认修改</el-button>
      </template>
    </el-dialog>

    <component
      :is="objectDdlDialogComp"
      v-if="objectDdlDialogMounted"
      v-model="objectDdlVisible"
      :conn-id="objectDdlConnId"
      :schema="objectDdlSchema"
      :obj-type="objectDdlObjType"
      :name="objectDdlName"
    />

    <component
      :is="monitorPanelComp"
      v-if="monitorPanelMounted"
      v-model="monitorPanelVisible"
      :conn-id="monitorConnId"
      :schema="monitorSchema"
      :initial-tab="monitorInitialTab"
    />

    <component
      :is="syncDialogComp"
      v-if="syncDialogMounted"
      v-model="syncDialogVisible"
      :conn-id="syncConnId"
      :schema="syncSchema"
    />
    <component
      :is="backupDialogComp"
      v-if="backupDialogMounted"
      v-model="backupDialogVisible"
      :conn-id="backupConnId"
      :schema="backupSchema"
    />
    <component
      :is="dictDialogComp"
      v-if="dictDialogMounted"
      v-model="dictDialogVisible"
      :conn-id="dictConnId"
      :schema="dictSchema"
    />
    <component
      :is="compareDialogComp"
      v-if="compareDialogMounted"
      v-model="compareDialogVisible"
      :conn-id="compareConnId"
      :schema="compareSchema"
    />

    <!-- 库与用户管理：连接内数据库用户、库/schema 管理（仅 MySQL/MariaDB/Oracle） -->
    <component
      :is="dbMgntComp"
      v-if="dbMgntDialogMounted"
      v-model="dbMgntDialogVisible"
      :conn-id="dbMgntConnId"
      :db-type="dbMgntDbType"
      :conn-name="dbMgntConnName"
      @schemas-changed="onSchemasChanged"
    />

    <!-- 个人生物识别 -->
    <BioAuthDialog v-if="bioDialogVisible" v-model="bioDialogVisible" />
  </div>
</template>

<script setup>
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Loading } from '@element-plus/icons-vue'
import { getTableAccess } from '@/api/conn'
import {
  loginByPassword,
  loginByToken as loginByTokenApi,
  loginByBio as loginByBioApi,
  logout as logoutApi,
  changePassword as changePasswordApi,
  getSysMode,
} from '@/api/auth'
import { getPublicConfig } from '@/api/system'
import { useDbSchemaStore } from '@/stores/dbSchema'
import { useAuthStore } from '@/stores/auth'
import { useStorage, clearPendingSync } from '@/composables/useStorage'
import { useTheme } from '@/utils/useTheme.ts'
import { buildSelectSQL } from '@/utils/sqlHelper'
import { isUnauthorizedError } from '@/utils/errorHandler'
import { resetDefaultHomepageCache } from '@/router'
import { readStoredUser, resolveLandingPath } from '@/router/landing'

import ConnectionSwitcherPopover from './components/ConnectionSwitcherPopover.vue'
import ClassicalObjectPanel from './components/ClassicalObjectPanel.vue'
import ClassicalWorkBar from './components/ClassicalWorkBar.vue'
import ClassicalFinder from './components/ClassicalFinder.vue'
import EmptyWorkspace from './components/EmptyWorkspace.vue'

import { useClassicalWorkspace } from './composables/useClassicalWorkspace'
import { useClassicalObjects } from './composables/useClassicalObjects'
import { useClassicalTabs } from './composables/useClassicalTabs'

const router = useRouter()
const dbSchemaProxy = useDbSchemaStore()
const storage = useStorage()
const authStore = useAuthStore()
const { currentTheme, toggleTheme, initTheme } = useTheme()
const bioDialogVisible = ref(false)

// 重依赖组件按需加载：避免首次进入经典视图就下载编辑器 / 表格 / ER 图等大分包
const BioAuthDialog = defineAsyncComponent(() => import('@/components/auth/BioAuthDialog.vue'))
const TableEditor = defineAsyncComponent(() => import('@/components/data/TableEditor.vue'))
const ViewDialog = defineAsyncComponent(() => import('@/components/data/ViewDialog.vue'))
const DataBrowser = defineAsyncComponent(() => import('@/views/data/DataBrowser.vue'))
const SQLEditor2 = defineAsyncComponent(() => import('@/views/sql-editor/SQLEditor2.vue'))
const TableManager = defineAsyncComponent(() => import('@/views/data/TableManager.vue'))
const ERDiagramDialog = defineAsyncComponent(() => import('@/components/db-tools/ERDiagramDialog.vue'))

/**
 * 工具弹窗按需加载：
 * 1. 先异步加载组件模块（首次打开才下载对应分包，如监控面板携带 ECharts）；
 * 2. 首次以 visible=false 挂载，待挂载完成后再置为 true，确保 el-dialog 的 open/opened 事件正常触发。
 */
function createLazyDialog(loader) {
  const component = shallowRef(null)
  const mounted = ref(false)
  const visible = ref(false)
  let loadPromise = null
  async function open() {
    try {
      if (!component.value) {
        if (!loadPromise) {
          loadPromise = loader().catch((err) => {
            loadPromise = null
            throw err
          })
        }
        const mod = await loadPromise
        component.value = mod?.default || mod
      }
      if (!component.value) return
      if (!mounted.value) {
        mounted.value = true
        await nextTick()
      }
      visible.value = true
    } catch (e) {
      console.error('[ClassicalView] 打开弹窗失败:', e)
      ElMessage.error('打开窗口失败，请重试')
    }
  }
  return { component, mounted, visible, open }
}

const {
  component: objectDdlDialogComp,
  mounted: objectDdlDialogMounted,
  visible: objectDdlVisible,
  open: openObjectDdlDialog,
} = createLazyDialog(() => import('@/components/db-tools/ObjectDdlDialog.vue'))
const {
  component: monitorPanelComp,
  mounted: monitorPanelMounted,
  visible: monitorPanelVisible,
  open: openMonitorPanelDialog,
} = createLazyDialog(() => import('@/components/db-tools/DatabaseMonitorPanel.vue'))
const {
  component: syncDialogComp,
  mounted: syncDialogMounted,
  visible: syncDialogVisible,
  open: openSyncDialogPanel,
} = createLazyDialog(() => import('@/components/db-tools/DataSyncDialog.vue'))
const {
  component: backupDialogComp,
  mounted: backupDialogMounted,
  visible: backupDialogVisible,
  open: openBackupDialogPanel,
} = createLazyDialog(() => import('@/components/db-tools/BackupRestoreDialog.vue'))
const {
  component: dictDialogComp,
  mounted: dictDialogMounted,
  visible: dictDialogVisible,
  open: openDictDialogPanel,
} = createLazyDialog(() => import('@/components/db-tools/DataDictDialog.vue'))
const {
  component: compareDialogComp,
  mounted: compareDialogMounted,
  visible: compareDialogVisible,
  open: openCompareDialogPanel,
} = createLazyDialog(() => import('@/components/db-tools/SchemaCompareDialog.vue'))
const {
  component: dbMgntComp,
  mounted: dbMgntDialogMounted,
  visible: dbMgntDialogVisible,
  open: openDbMgntDialogPanel,
} = createLazyDialog(() => import('@/components/db-tools/DbUserSchemaManager.vue'))

let webauthnModulePromise = null
function loadWebauthn() {
  if (!webauthnModulePromise) {
    webauthnModulePromise = import('@passwordless-id/webauthn')
  }
  return webauthnModulePromise
}

// ── 工作区 / 对象 / 页签 ──
const workspace = useClassicalWorkspace()
const connections = workspace.connections
const pinnedConnIds = workspace.pinnedConnIds
const scope = workspace.scope
const currentSchemas = workspace.currentSchemas
const schemasLoading = workspace.schemasLoading
const schemasError = workspace.schemasError
const schemasByConn = workspace.schemasByConn
const schemasLoadingByConn = workspace.schemasLoadingByConn
const schemasErrorByConn = workspace.schemasErrorByConn
const recentObjects = workspace.recentObjects
const recentForCurrentConn = workspace.recentForCurrentConn

const objectsApi = useClassicalObjects(scope)

const tabs = useClassicalTabs()
const editableTabs = tabs.editableTabs
const editableTabsValue = tabs.editableTabsValue
const { closeTab, closeOthers, closeRight, closeAll } = tabs

const tabComponents = {
  sql: SQLEditor2,
  databrowser: DataBrowser,
  tablemgr: TableManager,
  erdiagram: ERDiagramDialog,
}

// ── 用户 / 登录态 ──
const showLoginBtn = ref(true)
const loginForm = ref({ name: '', password: '' })
const loginDialogVisible = ref(false)
const loginName = ref()
const loginFormRef = ref()
const logining = ref(false)
const isRemote = ref(sessionStorage.getItem('isRemote') === 'true')
const loginSucc = ref(!!sessionStorage.getItem('authentication'))

function parseCurrentUser() {
  const user = readStoredUser()
  return { id: '', name: '', isAdmin: false, ...user }
}
const currentUser = ref(parseCurrentUser())

const bioLocalStorageKey = 'nway_websql_bio_credential_id'

const loginRules = reactive({
  name: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [{ required: true, message: '请输入密码', trigger: 'blur' }],
})

// ── 修改密码 ──
const changePwdDialogVisible = ref(false)
const changingPwd = ref(false)
const changePwdForm = ref({ oldPassword: '', newPassword: '', confirmPassword: '' })
const changePwdFormRef = ref()
const changePwdRules = reactive({
  oldPassword: [{ required: true, message: '请输入旧密码', trigger: 'blur' }],
  newPassword: [
    { required: true, message: '请输入新密码', trigger: 'blur' },
    { min: 6, message: '密码长度不能少于6位', trigger: 'blur' },
  ],
  confirmPassword: [
    { required: true, message: '请确认新密码', trigger: 'blur' },
    {
      validator: (rule, value, callback) => {
        if (value !== changePwdForm.value.newPassword) {
          callback(new Error('两次输入的密码不一致'))
        } else {
          callback()
        }
      },
      trigger: 'blur',
    },
  ],
})

// ── 弹窗宿主 ──
const tableMgntDialogVisible = ref(false)
const viewDialogVisible = ref(false)
const tableMgntTitle = ref('')
const tableMeta = ref({})
const objectDdlConnId = ref('')
const objectDdlSchema = ref('')
const objectDdlObjType = ref('')
const objectDdlName = ref('')
const monitorConnId = ref('')
const monitorSchema = ref('')
const monitorInitialTab = ref('overview')
const syncConnId = ref('')
const syncSchema = ref('')
const backupConnId = ref('')
const backupSchema = ref('')
const dictConnId = ref('')
const dictSchema = ref('')
const compareConnId = ref('')
const compareSchema = ref('')
const dbMgntConnId = ref('')
const dbMgntDbType = ref('')
const dbMgntConnName = ref('')

// ── 面板宽度 / 折叠 / 专注模式 ──
function clampPanelWidth(width) {
  const num = Number(width)
  if (!Number.isFinite(num)) return 300
  return Math.min(400, Math.max(180, num))
}
const panelWidth = ref(clampPanelWidth(storage.getItem('classicalSidebarWidth') || 300))
const panelCollapsed = ref(
  ['1', 'true'].includes(String(storage.getItem('classicalSidebarCollapsed') || ''))
)
const focusMode = ref(false)
const refreshing = ref(false)
const objectPanelRef = ref(null)

function persistPanelWidth() {
  try {
    storage.setItem('classicalSidebarWidth', String(panelWidth.value))
  } catch {
    // ignore
  }
}

function persistPanelCollapsed() {
  try {
    storage.setItem('classicalSidebarCollapsed', panelCollapsed.value ? '1' : '0')
  } catch {
    // ignore
  }
}

function togglePanelCollapsed() {
  panelCollapsed.value = !panelCollapsed.value
  persistPanelCollapsed()
}

function toggleFocusMode() {
  focusMode.value = !focusMode.value
}

let resizing = false
let resizeStartX = 0
let resizeStartWidth = 0

function onResizerMouseDown(e) {
  if (e.button !== 0) return
  e.preventDefault()
  resizing = true
  resizeStartX = e.clientX
  resizeStartWidth = panelWidth.value
  document.addEventListener('mousemove', onResizerMouseMove)
  document.addEventListener('mouseup', onResizerMouseUp)
  document.body.classList.add('cv-resizing')
}

function stopResizing() {
  resizing = false
  document.removeEventListener('mousemove', onResizerMouseMove)
  document.removeEventListener('mouseup', onResizerMouseUp)
  document.body.classList.remove('cv-resizing')
}

function onResizerMouseMove(e) {
  if (!resizing) return
  const raw = resizeStartWidth + e.clientX - resizeStartX
  // 拖到极窄时直接折叠面板
  if (raw < 140) {
    panelCollapsed.value = true
    persistPanelCollapsed()
    stopResizing()
    return
  }
  panelWidth.value = clampPanelWidth(raw)
}

function onResizerMouseUp() {
  if (!resizing) return
  stopResizing()
  persistPanelWidth()
}

function resetPanelWidth() {
  panelWidth.value = 300
  persistPanelWidth()
}

// ── 连接切换浮层 / 查找面板 ──
const switcher = reactive({ visible: false, left: 52, top: 60 })
const finderVisible = ref(false)
const finderTab = ref('jump')

function openSwitcher(pos) {
  const width = 320
  const height = 440
  let left = Number.isFinite(pos?.left) ? pos.left : 52
  let top = Number.isFinite(pos?.top) ? pos.top : 60
  left = Math.min(Math.max(8, left), Math.max(8, window.innerWidth - width - 8))
  top = Math.min(Math.max(8, top), Math.max(8, window.innerHeight - height - 8))
  switcher.left = left
  switcher.top = top
  switcher.visible = true
}

function openFinder(tab = 'jump') {
  finderTab.value = tab === 'global' ? 'global' : 'jump'
  finderVisible.value = true
}

function onPanelOpenSwitcher(rect) {
  openSwitcher({ left: rect.left, top: rect.bottom + 2 })
}

function onSwitcherSelect(connId) {
  switcher.visible = false
  onRailSelectConn(connId)
}

// ── 作用域相关计算 ──
const canCreateQuery = computed(() => !!scope.value.connId && !!scope.value.schema)

const canManageDb = computed(() => {
  if (!(currentUser.value?.isAdmin || !isRemote.value)) return false
  return ['mysql', 'mariadb', 'oracle'].includes(String(scope.value.dbType || '').toLowerCase())
})

const canOpenSettings = computed(() => !!(currentUser.value?.isAdmin || !isRemote.value))

const activeBrowserKey = computed(() => {
  const tab = editableTabs.value.find((t) => t.tabId === editableTabsValue.value)
  if (tab && tab.kind === 'databrowser') {
    return `${tab.connId}::${tab.schema}::${tab.tableName}`
  }
  return ''
})

const emptyRecentObjects = computed(() => {
  const knownConnIds = new Set(connections.value.map((c) => c.id))
  return recentObjects.value
    .filter((r) => !knownConnIds.size || knownConnIds.has(r.connId))
    .slice(0, 6)
    .map((r) => ({
      connId: r.connId,
      connName: workspace.getConnName(r.connId),
      schema: r.schema,
      tableName: r.tableName,
      dbType: workspace.getConnDbType(r.connId) || (r.connId === scope.value.connId ? scope.value.dbType : ''),
    }))
})

// ── 页签渲染辅助 ──
const tabRefs = new Map()

function setTabRef(tabId, el) {
  if (el) tabRefs.set(tabId, el)
  else tabRefs.delete(tabId)
}

function tabComponent(item) {
  return tabComponents[item.kind] || SQLEditor2
}

function schemaPathOf(item) {
  if (!item.connName) return item.schema || ''
  return `${item.connName}/${item.schema || ''}`
}

function tabBindings(item) {
  const base = {
    tabId: item.tabId,
    connId: item.connId,
    schema: item.schema,
    dbType: item.dbType,
    schemaPath: schemaPathOf(item),
    tableName: item.tableName,
  }
  const common = {
    ...base,
    onOpenDataBrowser: openDataBrowser,
    onViewTableInfo: viewTableInfoFromChild,
  }
  if (item.kind === 'sql') {
    return {
      ...common,
      connName: item.connName,
      onOpenTableManager: openTableManagerFromChild,
    }
  }
  if (item.kind === 'tablemgr') {
    return { ...common, onOpenTableManager: openTableManagerFromChild }
  }
  return common
}

function onActivateTab(tabId) {
  tabs.activateTab(tabId)
  const tab = tabs.findTab(tabId)
  if (tab) workspace.syncFromTab(tab)
}

watch(editableTabsValue, (id) => {
  const tab = tabs.findTab(id)
  if (tab) workspace.syncFromTab(tab)
})

// ── SQL 页签创建 / 查询生成 ──
async function createSqlTab(targetScope, options = {}) {
  const s = targetScope || scope.value
  if (!s?.connId || !s?.schema) {
    ElMessage.warning('请先选择连接与 Schema')
    return null
  }
  const alreadyLoaded = dbSchemaProxy.getTable(s.schema).length > 0
  const tab = tabs.openSqlTab(s, { loading: !alreadyLoaded })
  if (options.initialSql) {
    try {
      storage.setItem('go-web-sql-' + tab.tabId, options.initialSql)
    } catch {
      // ignore
    }
  }
  if (!alreadyLoaded) {
    try {
      await objectsApi.ensureSchemaLoaded(s.connId, s.schema, s.dbType)
    } catch (e) {
      console.error('[ClassicalView] 预加载schema数据失败:', e)
      // 登录过期由请求层统一提示，避免叠加业务错误提示
      if (!isUnauthorizedError(e)) ElMessage.warning('加载表结构失败，自动补全信息可能不可用')
    } finally {
      const target = tabs.findTab(tab.tabId)
      if (target) target.loading = false
    }
  }
  return tab
}

function newSqlTab() {
  return createSqlTab(scope.value)
}

async function loadSchemasForConn(connId, force = false) {
  if (!connId) return
  try {
    await workspace.loadSchemas(connId, force)
  } catch {
    // 错误由 schemasErrorByConn 展示，弹层内可点击重试
  }
}

function onCreateQueryWithScope(selectedScope) {
  if (!selectedScope?.connId || !selectedScope?.schema) return null
  return createSqlTab(selectedScope)
}

function openQueryForScope(s) {
  if (!s?.connId || !s?.schema) return null
  const existing = tabs.findSqlTabByScope(s.connId, s.schema)
  if (existing) {
    if (editableTabsValue.value === existing.tabId) {
      ElMessage.info(`当前显示的就是`)
      return existing
    }
    tabs.activateTab(existing.tabId)
    return existing
  }
  return createSqlTab(s)
}

async function openGeneratedQuery(payload) {
  const connId = payload?.connId || scope.value.connId
  const schema = payload?.schema || scope.value.schema
  const tableName = payload?.tableName
  if (!connId || !schema || !tableName) return
  const dbType = payload?.dbType || workspace.getConnDbType(connId) || dbSchemaProxy.getDbType(schema) || ''
  const sql = buildSelectSQL(tableName, dbType)
  const active = tabs.activeTab.value
  if (active && active.kind === 'sql' && active.connId === connId && active.schema === schema) {
    const editor = tabRefs.get(active.tabId)
    const content = String(
      editor?.getContent?.() ?? localStorage.getItem('go-web-sql-' + active.tabId) ?? ''
    )
    if (!content.trim()) {
      if (editor?.setContent) {
        editor.setContent(sql)
      } else {
        try {
          storage.setItem('go-web-sql-' + active.tabId, sql)
        } catch {
          // ignore
        }
      }
      return
    }
  }
  const connName = payload?.connName || workspace.getConnName(connId) || ''
  await createSqlTab({ connId, connName, dbType, schema }, { initialSql: sql })
}

// ── 数据浏览 / 表管理 / 工具弹窗 ──
function maybeShowColumnLevelHint(connId, schema, tableName) {
  if (!connId || !tableName) return
  const hintKey = `classic_column_only_hint::${connId}::${schema || ''}::${tableName}`
  if (sessionStorage.getItem(hintKey) === '1') return
  getTableAccess({ connId, schema: schema || '', table: tableName })
    .then((resp) => {
      const data = resp.data && resp.data.data
      if (!data || data.level !== 'column') return
      sessionStorage.setItem(hintKey, '1')
      ElMessage({
        type: 'warning',
        duration: 8000,
        showClose: true,
        message: `表「${tableName}」当前仅有列级授权：列级限制只约束 AI 对话，经典视图与 SQL 编辑器按表级授权放行。`,
      })
    })
    .catch(() => { /* 权限提示失败不影响正常浏览 */ })
}

function openDataBrowser(payload) {
  const connId = payload?.connId || scope.value.connId
  const schema = payload?.schema || scope.value.schema
  const tableName = payload?.tableName || ''
  if (!connId || !schema || !tableName) return
  const dbType =
    payload?.dbType || workspace.getConnDbType(connId) || dbSchemaProxy.getDbType(schema) || ''
  const connName = payload?.connName || workspace.getConnName(connId) || ''
  maybeShowColumnLevelHint(connId, schema, tableName)
  workspace.addRecentObject({ connId, schema, tableName })
  tabs.openDataBrowserTab({ connId, connName, schema, tableName, dbType })
}

function onPanelRemoveRecent(recent) {
  workspace.removeRecentObject(recent)
}

function onPanelClearRecent() {
  workspace.clearRecentObjects(scope.value.connId)
}

function resolveScopeFromPayload(payload) {
  const connId = payload?.connId || scope.value.connId
  const schema = payload?.schema || scope.value.schema
  const connName =
    payload?.connName ||
    workspace.getConnName(connId) ||
    (payload?.schemaPath ? String(payload.schemaPath).split('/')[0] : '')
  const dbType =
    payload?.dbType || workspace.getConnDbType(connId) || dbSchemaProxy.getDbType(schema) || ''
  return { connId, connName, dbType, schema }
}

function openTableManagerForScope(s) {
  if (!s?.connId || !s?.schema) return
  tabs.openTableManagerTab(s)
}

function openTableManagerFromChild(payload) {
  openTableManagerForScope(resolveScopeFromPayload(payload))
}

function viewTableInfoFromChild(payload) {
  if (!payload?.tableName) return
  const s = resolveScopeFromPayload(payload)
  tableMgntTitle.value = payload.tableName
  tableMeta.value = { connId: s.connId, schema: s.schema, tableName: payload.tableName }
  tableMgntDialogVisible.value = true
}

function viewViewInfoFromChild(payload) {
  if (!payload?.tableName) return
  const s = resolveScopeFromPayload(payload)
  tableMgntTitle.value = payload.tableName
  tableMeta.value = { connId: s.connId, schema: s.schema, tableName: payload.tableName }
  viewDialogVisible.value = true
}

function openObjectDdl(payload, objType, name) {
  const s = resolveScopeFromPayload(payload)
  objectDdlConnId.value = s.connId
  objectDdlSchema.value = s.schema
  objectDdlObjType.value = objType
  objectDdlName.value = name
  void openObjectDdlDialog()
}

function objectPayloadFromItem(item) {
  return {
    connId: scope.value.connId,
    connName: scope.value.connName,
    schema: scope.value.schema,
    tableName: item?.name || '',
    dbType: scope.value.dbType,
    objType: item?.objType,
  }
}

function onPanelGenerateQuery(item) {
  openGeneratedQuery(objectPayloadFromItem(item))
}

function onPanelViewTableInfo(item) {
  viewTableInfoFromChild(objectPayloadFromItem(item))
}

function onPanelViewViewInfo(item) {
  viewViewInfoFromChild(objectPayloadFromItem(item))
}

function onPanelViewObjectDdl(item) {
  const payload = objectPayloadFromItem(item)
  openObjectDdl(payload, item.objType, item.name)
}

function onPanelSchemaChange(schema) {
  workspace.switchSchema(schema)
}

function onRailSelectConn(connId) {
  if (!connId) return
  if (panelCollapsed.value) {
    panelCollapsed.value = false
    persistPanelCollapsed()
  }
  workspace.switchConnection(connId)
}

function onTogglePin(connId) {
  const pinned = workspace.togglePinConn(connId)
  ElMessage.success(pinned ? '已置顶该连接' : '已取消置顶')
}

async function refreshConnection(connId) {
  if (!connId) return
  objectsApi.clearConnectionCache(connId)
  try {
    await workspace.refreshSchemas(connId)
    if (connId === scope.value.connId && scope.value.schema) {
      await objectsApi.reloadCurrent()
    }
  } catch (e) {
    console.error('[ClassicalView] refresh connection failed:', e)
    if (!isUnauthorizedError(e)) ElMessage.warning('刷新连接失败，请重试')
  }
}

async function refreshCurrent() {
  if (refreshing.value) return
  const s = scope.value
  if (!s.connId) return
  refreshing.value = true
  try {
    objectsApi.clearConnectionCache(s.connId)
    await workspace.refreshSchemas(s.connId)
    if (scope.value.schema) {
      await objectsApi.reloadCurrent()
    }
  } catch (e) {
    console.error('[ClassicalView] refresh current failed:', e)
    if (!isUnauthorizedError(e)) ElMessage.warning('刷新失败，请重试')
  } finally {
    refreshing.value = false
  }
}

// ── 工具（统一消费 Scope） ──
function openDictDialog(s) {
  if (!s?.schema) return
  dictConnId.value = s.connId
  dictSchema.value = s.schema
  void openDictDialogPanel()
}

function openSyncDialog(s) {
  if (!s?.schema) return
  syncConnId.value = s.connId
  syncSchema.value = s.schema
  void openSyncDialogPanel()
}

function openBackupDialog(s) {
  if (!s?.schema) return
  backupConnId.value = s.connId
  backupSchema.value = s.schema
  void openBackupDialogPanel()
}

function openCompareDialog(s) {
  if (!s?.schema) return
  compareConnId.value = s.connId
  compareSchema.value = s.schema
  void openCompareDialogPanel()
}

function openMonitorPanel(s, initialTab = 'performance') {
  if (!s?.connId) return
  monitorConnId.value = s.connId
  monitorSchema.value = s.schema || ''
  monitorInitialTab.value = initialTab
  void openMonitorPanelDialog()
}

function openDbUserManager(s) {
  if (!s?.connId) return
  dbMgntConnId.value = s.connId
  dbMgntDbType.value = String(s.dbType || '').toLowerCase()
  dbMgntConnName.value = s.connName || ''
  void openDbMgntDialogPanel()
}

function viewERDiagram(s) {
  if (!s?.connId || !s?.schema) return
  tabs.openErTab(s)
}

function handleToolboxTool(tool) {
  const s = scope.value
  switch (tool) {
    case 'viewERDiagram':
      viewERDiagram(s)
      break
    case 'openDictDialog':
      openDictDialog(s)
      break
    case 'openCompareDialog':
      openCompareDialog(s)
      break
    case 'openSyncDialog':
      openSyncDialog(s)
      break
    case 'openBackupDialog':
      openBackupDialog(s)
      break
    case 'openMonitorPanel':
      openMonitorPanel(s, 'performance')
      break
    case 'viewServerStatus':
      openMonitorPanel(s, 'overview')
      break
    case 'openDbUserManager':
      if (canManageDb.value) openDbUserManager(s)
      break
    case 'openAdminOverview':
      if (canOpenSettings.value) router.push('/admin')
      break
    case 'openSystemSettings':
      if (canOpenSettings.value) openSystemManagement()
      break
  }
}

function onSchemasChanged() {
  if (dbMgntConnId.value) refreshConnection(dbMgntConnId.value)
}

// ── 查找面板事件 ──
function onFinderSelectConnection(connId) {
  workspace.switchConnection(connId)
}

function onFinderGenerateQuery(payload) {
  openGeneratedQuery(payload)
}

function onFinderOpenStructure(payload) {
  if (!payload?.tableName) return
  if (payload.objType === 'view') {
    viewViewInfoFromChild(payload)
  } else if (!payload.objType || payload.objType === 'table') {
    viewTableInfoFromChild(payload)
  } else {
    openObjectDdl(payload, payload.objType, payload.tableName)
  }
}

function openToolboxFromCommand() {
  if (focusMode.value) focusMode.value = false
  if (panelCollapsed.value) {
    panelCollapsed.value = false
    persistPanelCollapsed()
  }
  nextTick(() => {
    objectPanelRef.value?.openToolbox?.()
  })
}

function onFinderRunCommand(command) {
  switch (command) {
    case 'new-query':
      newSqlTab()
      break
    case 'toggle-theme':
      toggleTheme()
      break
    case 'toggle-panel':
      togglePanelCollapsed()
      break
    case 'refresh-connection':
      refreshConnection(scope.value.connId)
      break
    case 'toggle-focus':
      toggleFocusMode()
      break
    case 'open-toolbox':
      openToolboxFromCommand()
      break
    case 'open-global-search':
      // 查找面板会在 emit 后关闭，延后一帧重新以全局搜索页签打开
      nextTick(() => openFinder('global'))
      break
    case 'open-settings':
      if (canOpenSettings.value) openSystemManagement()
      else ElMessage.warning('仅管理员可打开系统设置')
      break
  }
}

function onGlobalSearchSelect(obj) {
  if (!obj) return
  const fallback = scope.value
  if (!obj.connId && !fallback.connId) return
  if (!obj.schema && !fallback.schema) return
  const connId = obj.connId || fallback.connId
  const schema = obj.schema || fallback.schema
  const dbType = obj.dbType || workspace.getConnDbType(connId) || dbSchemaProxy.getDbType(schema) || ''
  if (obj.type === 'table' || obj.type === 'view') {
    const tableName = obj.name.includes('.') ? obj.name.split('.')[0] : obj.name
    openDataBrowser({ connId, schema, tableName, dbType, connName: workspace.getConnName(connId) })
  } else if (obj.type === 'column') {
    const parts = obj.name.split('.')
    if (parts.length >= 2) {
      viewTableInfoFromChild({ connId, schema, tableName: parts[0] })
    }
  }
}

// ── 登录 / 登出 / 主题 / 设置 ──
function openAiChat() {
  router.push('/ai')
}

function applyLanding(homepage) {
  const isRemoteNow = sessionStorage.getItem('isRemote') === 'true'
  const target = resolveLandingPath({
    isAdmin: !!currentUser.value?.isAdmin,
    isRemote: isRemoteNow,
    defaultHomepage: homepage === 'classical' ? 'classical' : 'ai',
  })
  if (router.currentRoute.value.path !== target) {
    router.push(target)
  }
}

function navigateAfterLogin() {
  resetDefaultHomepageCache()
  getPublicConfig().then((resp) => {
    const homepage = resp.data?.data?.defaultHomepage || storage.getItem('defaultHomepage') || 'ai'
    storage.setItem('defaultHomepage', homepage)
    applyLanding(homepage)
  }).catch(() => {
    applyLanding(storage.getItem('defaultHomepage') || 'ai')
  })
}

function openSystemManagement() {
  router.push('/admin/settings/general')
}

function focusLoginName() {
  loginName.value?.focus?.()
}

async function afterAuthChanged() {
  workspace.resetSchemaCache()
  objectsApi.clearAllCache()
  await workspace.loadConnections(true)
  tabs.patchTabsFromConnections(connections.value)
  const active = tabs.activeTab.value
  if (active) workspace.syncFromTab(active)
  objectsApi.reloadCurrent()
}

function submitChangePassword() {
  changePwdFormRef.value.validate((isValid) => {
    if (isValid) {
      changingPwd.value = true
      changePasswordApi(changePwdForm.value.oldPassword, changePwdForm.value.newPassword)
        .then(() => {
          ElMessage.success('密码修改成功，请重新登录')
          changePwdDialogVisible.value = false
          logout()
        })
        .finally(() => {
          changingPwd.value = false
        })
    }
  })
}

async function toLogin() {
  const searchParams = new URLSearchParams(window.location.search)
  const authorization = searchParams.get('authorization')
  if (authorization) {
    loginByToken(authorization)
    return
  }
  const credentialId = window.localStorage.getItem(bioLocalStorageKey)
  if (credentialId) {
    try {
      const { client } = await loadWebauthn()
      if (client.isAvailable()) {
        loginBio()
        return
      }
    } catch {
      // 生物识别模块加载失败时降级为账号密码登录
    }
  }
  loginDialogVisible.value = true
}

function loginByToken(token) {
  loginByTokenApi(token).then((resp) => {
    if (resp.data.code == 200) {
      currentUser.value = resp.data.data
      authStore.setToken(resp.data.data['authentication'])
      authStore.setUser(resp.data.data)
      authStore.setRemote(sessionStorage.getItem('isRemote') === 'true')
      loginForm.value = {}
      logining.value = false
      loginSucc.value = true
      loginDialogVisible.value = false
      ElMessage('登录成功')
      afterAuthChanged()
      navigateAfterLogin()
    } else {
      console.error('[ClassicalView] token登录失败 - code:', resp.data.code)
      ElMessage('登录失败')
    }
  }).catch((error) => {
    console.error('[ClassicalView] token登录异常:', error)
    ElMessage('登录失败')
  })
}

function login() {
  loginFormRef.value.validate((isValid) => {
    if (isValid) {
      logining.value = true
      loginByPassword({ name: loginForm.value.name, password: loginForm.value.password }).then((resp) => {
        if (resp.data?.code !== 200) {
          ElMessage.error(resp.data?.msg || '登录失败')
          return
        }
        const token = resp.headers.get('authentication')
        if (!token) {
          ElMessage.error('登录失败')
          return
        }
        currentUser.value = resp.data.data
        authStore.setToken(token)
        authStore.setUser(resp.data.data)
        authStore.setRemote(sessionStorage.getItem('isRemote') === 'true')
        loginForm.value = {}
        logining.value = false
        loginSucc.value = true
        loginDialogVisible.value = false
        ElMessage('登录成功')
        afterAuthChanged()
        navigateAfterLogin()
      }).catch(() => { /* 登录失败由请求层提示 */ }).finally(() => { logining.value = false })
    }
  })
}

async function loginBio() {
  const credential = window.localStorage.getItem(bioLocalStorageKey)
  try {
    const { client, parsers, server } = await loadWebauthn()
    const authentication = await client.authenticate({
      allowCredentials: credential == null ? [] : [JSON.parse(credential)],
      challenge: server.randomChallenge(),
    })
    const authenticationParsed = await parsers.parseAuthentication(authentication)
    loginByBioApi(authenticationParsed.credentialId).then((resp) => {
      if (resp.data.code == 200) {
        currentUser.value = resp.data.data
        const token = resp.headers.get('authentication')
        if (token) authStore.setToken(token)
        authStore.setUser(resp.data.data)
        authStore.setRemote(sessionStorage.getItem('isRemote') === 'true')
        loginForm.value = {}
        logining.value = false
        loginSucc.value = true
        loginDialogVisible.value = false
        ElMessage('登录成功')
        afterAuthChanged()
        navigateAfterLogin()
      } else {
        console.error('[ClassicalView] bio登录失败 - code:', resp.data.code)
        ElMessage('登录失败')
        loginDialogVisible.value = true
      }
    }).catch((error) => {
      console.error('[ClassicalView] bio登录异常:', error)
      ElMessage('登录失败')
    })
  } catch (error) {
    console.error('[ClassicalView] 生物识别认证异常:', error)
    loginDialogVisible.value = true
  }
}

function logout() {
  logoutApi().then((resp) => {
    currentUser.value = { id: '', name: '', isAdmin: false }
    loginSucc.value = false
    ElMessage(resp.data.data)
    authStore.clearAuth()
    clearPendingSync()
    // 退出登录只重置本地状态，不再重新拉取连接/对象（凭证已失效，请求必然 401）
    workspace.reset()
    objectsApi.reset()
  })
}

function getSysModel() {
  getSysMode().then((resp) => {
    isRemote.value = resp.data.data.isRemote
    sessionStorage.setItem('isRemote', String(!!isRemote.value))
    authStore.setRemote(!!isRemote.value)
    if (!loginSucc.value && isRemote.value) {
      toLogin()
    }
  })
}

// ── 全局事件 ──
function handleSessionExpired(e) {
  const msg = e?.detail?.message
  if (msg) ElMessage.warning(msg)
  loginSucc.value = false
  currentUser.value = { id: '', name: '', isAdmin: false }
  authStore.clearAuth()
  if (isRemote.value) {
    toLogin()
  }
}

function handleGlobalKeydown(e) {
  const mod = e.ctrlKey || e.metaKey
  if (!mod || e.altKey) return
  const key = String(e.key || '').toLowerCase()
  if (!e.shiftKey && key === 'p') {
    e.preventDefault()
    e.stopPropagation()
    openFinder('jump')
  } else if (!e.shiftKey && key === 'k') {
    e.preventDefault()
    e.stopPropagation()
    openFinder('global')
  } else if (!e.shiftKey && key === 'b') {
    e.preventDefault()
    e.stopPropagation()
    togglePanelCollapsed()
  } else if (e.shiftKey && key === 'm') {
    e.preventDefault()
    e.stopPropagation()
    toggleFocusMode()
  }
}

onMounted(async () => {
  initTheme()
  authStore.refreshUser()
  authStore.setRemote(sessionStorage.getItem('isRemote') === 'true')
  const authorization = new URLSearchParams(window.location.search).get('authorization')
  showLoginBtn.value = !authorization
  if (sessionStorage.getItem('isRemote') === null) {
    getSysModel()
  }
  tabs.restoreTabs()
  window.addEventListener('session-expired', handleSessionExpired)
  window.addEventListener('keydown', handleGlobalKeydown, true)

  await workspace.loadConnections()
  tabs.patchTabsFromConnections(connections.value)
  const active = tabs.activeTab.value
  if (active) {
    workspace.syncFromTab(active)
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('session-expired', handleSessionExpired)
  window.removeEventListener('keydown', handleGlobalKeydown, true)
  if (resizing) {
    stopResizing()
  }
})
</script>

<style scoped>
.classical-layout {
  --cv-panel-bg: #f8fafd;
  --cv-chrome-bg: #fafbfc;
  --cv-border: var(--border-primary);
  height: 100vh;
  width: 100%;
  display: flex;
  overflow: hidden;
  background: var(--bg-main);
}

[data-theme='dark'] .classical-layout {
  --cv-panel-bg: #252526;
  --cv-chrome-bg: #252526;
  --cv-border: var(--border-primary);
}

.cv-resizer {
  position: relative;
  flex: 0 0 1px;
  width: 1px;
  height: 100%;
  background: var(--cv-border);
  cursor: col-resize;
  z-index: 10;
}

.cv-resizer::after {
  content: '';
  position: absolute;
  top: 0;
  bottom: 0;
  left: -3px;
  right: -3px;
}

.cv-resizer:hover {
  background: var(--accent-color);
}

.cv-workspace {
  flex: 1;
  min-width: 0;
  min-height: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--bg-main);
}

.cv-workspace-body {
  flex: 1;
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.cv-tabs {
  height: 100%;
  display: flex;
  flex-direction: column;
}

.cv-tabs :deep(.el-tabs__header) {
  display: none;
}

.cv-tabs :deep(.el-tabs__content) {
  flex: 1;
  min-height: 0;
  overflow: hidden;
}

.cv-tabs :deep(.el-tab-pane) {
  height: 100%;
}

.cv-pane {
  height: 100%;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.cv-pane > * {
  flex: 1;
  min-height: 0;
  min-width: 0;
}

.tab-loading {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  height: 100%;
  gap: 12px;
  color: var(--text-secondary);
  font-size: 14px;
}

.tab-loading .el-icon {
  color: var(--accent-color);
}

.login-header {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 16px;
  font-weight: 600;
}

.login-icon {
  font-size: 20px;
}

.classical-dialog :deep(.el-dialog__body) {
  padding: 12px 20px;
  max-height: 65vh;
  overflow-y: auto;
}
</style>

<style>
.global-cv-resizing,
body.cv-resizing {
  cursor: col-resize;
  user-select: none;
}

.cv-toolbox-popper {
  padding: 8px 10px !important;
}

.sql-scope-popover {
  padding: 10px 12px !important;
}
</style>
