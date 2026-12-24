<template>
  <div class="admin-scope admin-audit-log">
    <div class="admin-shell">
      <header class="identity-bar admin-identity-bar">
        <div class="identity-left">
          <button type="button" class="identity-title" title="返回管理驾驶舱" @click="goDashboard">
            <span class="identity-diamond">◆</span>
            <span class="identity-name">SQL 审计日志</span>
          </button>
          <span class="role-badge role-badge--admin">管理员</span>
          <span class="identity-meta">SQL 执行与操作全程留痕</span>
        </div>
        <AdminTopActions variant="bar" :show-dashboard="true" :show-settings="true" />
      </header>

      <main class="audit-panel">
        <el-form :inline="true" :model="queryParams" style="margin-bottom: 16px;">
      <el-form-item label="执行时间">
        <el-date-picker
          v-model="dateRange"
          type="datetimerange"
          range-separator="至"
          start-placeholder="开始时间"
          end-placeholder="结束时间"
          format="YYYY-MM-DD HH:mm:ss"
          value-format="YYYY-MM-DD HH:mm:ss"
        />
      </el-form-item>
      <!-- <el-form-item label="来源">
        <el-select v-model="queryParams.source" placeholder="全部" clearable style="width: 140px;">
          <el-option v-for="opt in sourceOptions" :key="opt.value" :label="opt.label" :value="opt.value" />
        </el-select>
      </el-form-item>
      <el-form-item label="SQL类型">
        <el-select v-model="queryParams.sqlType" placeholder="全部" clearable style="width: 120px;">
          <el-option label="SELECT" value="SELECT" />
          <el-option label="INSERT" value="INSERT" />
          <el-option label="UPDATE" value="UPDATE" />
          <el-option label="DELETE" value="DELETE" />
          <el-option label="DROP" value="DROP" />
          <el-option label="ALTER" value="ALTER" />
          <el-option label="TRUNCATE" value="TRUNCATE" />
          <el-option label="IMPORT" value="IMPORT" />
        </el-select>
      </el-form-item> -->
      <el-form-item label="风险等级">
        <el-select v-model="queryParams.riskLevel" placeholder="全部" clearable style="width: 100px;">
          <el-option label="高" value="high" />
          <el-option label="中" value="medium" />
          <el-option label="低" value="low" />
        </el-select>
      </el-form-item>
      <el-form-item label="用户" v-if="isRemote">
        <el-select
          v-model="queryParams.userId"
          placeholder="输入用户名搜索"
          clearable
          filterable
          remote
          :remote-method="searchUsers"
          :loading="userLoading"
          style="width: 220px;"
        >
          <el-option v-for="user in userList" :key="user.id" :label="`${user.name} (${user.loginName})`" :value="user.id" />
        </el-select>
      </el-form-item>
      <el-form-item label="关键词">
        <el-input v-model="queryParams.keyword" placeholder="SQL 关键字" clearable style="width: 180px;" />
      </el-form-item>
      <el-form-item>
        <el-button type="primary" @click="handleSearch">查询</el-button>
        <el-button @click="handleReset">重置</el-button>
      </el-form-item>
    </el-form>

    <div class="table-wrapper">
      <el-table :data="logs" stripe border style="width: 100%" height="100%" v-loading="loading">
        <el-table-column prop="execTime" label="执行时间" width="160" sortable resizable />
        <el-table-column prop="source" label="来源" width="110" resizable>
          <template #default="{ row }">
            <el-tag :type="row.source === 'agent' ? 'primary' : 'info'" size="small">
              {{ sourceLabel(row.source) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="userName" label="用户" width="90" resizable v-if="isRemote"/>
        <el-table-column prop="connName" label="连接" min-width="120" resizable show-overflow-tooltip>
          <template #default="{ row }">
            <span :title="row.connName">{{ row.connName || '-' }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="schemaName" label="Schema" min-width="100" resizable show-overflow-tooltip>
          <template #default="{ row }">
            <span :title="row.schemaName">{{ row.schemaName || '-' }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="sqlType" label="类型" width="90" resizable>
          <template #default="{ row }">
            <el-tag :type="getTypeTag(row.sqlType)" size="small">{{ row.sqlType }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="status" label="状态" width="70" resizable>
          <template #default="{ row }">
            <el-tag :type="row.status === 'success' ? 'success' : 'danger'" size="small">
              {{ row.status === 'success' ? '成功' : '失败' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="execTimeMs" label="耗时(ms)" width="90" resizable />
        <el-table-column prop="affectedRows" label="影响行数" width="90" resizable />
        <el-table-column prop="sqlText" label="SQL 语句" min-width="300" resizable>
          <template #default="{ row }">
            <div class="sql-cell" @click="showSqlDetail(row)" style="cursor: pointer;">
              <span class="sql-preview" :title="row.sqlText">{{ row.sqlText }}</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="errorMsg" label="错误信息" min-width="200" resizable>
          <template #default="{ row }">
            <div v-if="row.errorMsg" class="error-cell" @click="showErrorDetail(row)" style="cursor: pointer;">
              <span class="error-preview" :title="row.errorMsg">{{ row.errorMsg }}</span>
            </div>
          </template>
        </el-table-column>
      </el-table>
      <el-empty v-if="!loading && logs.length === 0" description="暂无审计日志" />
    </div>

        <div v-if="total > 0" class="pagination-bar">
          <el-pagination
            v-model:current-page="currentPage"
            v-model:page-size="pageSize"
            :page-sizes="[20, 50, 100]"
            :total="total"
            layout="total, sizes, prev, pager, next"
            @current-change="loadLogs"
            @size-change="onSizeChange"
            size="small"
          />
        </div>
      </main>
    </div>
    <el-dialog v-model="sqlDialogVisible" title="SQL 详情" width="700px" :draggable="true" destroy-on-close class="sql-detail-dialog">
      <div style="margin-bottom: 8px; color: var(--text-tertiary); font-size: 13px;">
        {{ isRemote ? sqlDetail.userName : "" }}<span v-if="sqlDetail.connName"> | {{ sqlDetail.connName }}</span><span v-if="sqlDetail.schemaName"> | {{ sqlDetail.schemaName }}</span> | {{ sqlDetail.execTime || '' }} | {{ sourceLabel(sqlDetail.source) }}
      </div>
      <pre class="sql-full-text" v-html="highlightedSql"></pre>
    </el-dialog>

    <el-dialog v-model="errorDialogVisible" title="错误详情" width="700px" :draggable="true" destroy-on-close>
      <pre class="error-full-text">{{ errorDetail }}</pre>
    </el-dialog>
  </div>
</template>

<script setup>
import { getAuditLogs, findUserBase } from '@/api/system'
import { highlightSql } from '@/utils/lazyDeps.js'
import { useTheme } from '@/utils/useTheme'
import AdminTopActions from '@/views/admin/components/AdminTopActions.vue'
import { ElMessage } from 'element-plus'
import { onMounted, ref, reactive, computed, watch } from 'vue'
import { useRouter } from 'vue-router'

const router = useRouter()
const { initTheme } = useTheme()

function goDashboard() {
  if (router.currentRoute.value.path !== '/admin') router.push('/admin')
}

const logs = ref([])
const loading = ref(false)
const userList = ref([])
const userLoading = ref(false)
const sourceOptions = [
  { label: 'Agent', value: 'agent' },
  { label: 'SQL编辑器', value: 'sqleditor' },
  { label: '数据导出', value: 'export' },
  { label: '数据导入', value: 'import' },
  { label: '表结构变更', value: 'ddl' },
  { label: '模型设计', value: 'modeler' },
  { label: '备份恢复', value: 'backup' },
  { label: '数据同步', value: 'datasync' },
  { label: '数据同步回滚', value: 'datasync-rollback' },
  { label: '结构同步', value: 'schemasync' },
  { label: '权限变更', value: 'permission' },
  { label: '库账号管理', value: 'dbadmin' },
]

function sourceLabel(source) {
  return sourceOptions.find((opt) => opt.value === source)?.label || source || '-'
}

const queryParams = reactive({ userId: '', source: '', sqlType: '', riskLevel: '', keyword: '' })
const dateRange = ref([])
const currentPage = ref(1)
const pageSize = ref(20)
const total = ref(0)

const sqlDialogVisible = ref(false)
const sqlDetail = ref({})
const highlightedSql = ref('')

const isRemote = ref(sessionStorage.getItem('isRemote') === 'true')

watch(sqlDialogVisible, async (visible) => {
  if (visible && sqlDetail.value.sqlText) {
    highlightedSql.value = await highlightSql(sqlDetail.value.sqlText)
  } else {
    highlightedSql.value = ''
  }
})

const errorDialogVisible = ref(false)
const errorDetail = ref('')

async function loadLogs() {
  loading.value = true
  try {
    const params = { page: currentPage.value, pageSize: pageSize.value }
    if (queryParams.userId) params.userId = queryParams.userId
    if (queryParams.source) params.source = queryParams.source
    if (queryParams.sqlType) params.sqlType = queryParams.sqlType
    if (queryParams.riskLevel) params.riskLevel = queryParams.riskLevel
    if (queryParams.keyword) params.keyword = queryParams.keyword
    if (dateRange.value && dateRange.value.length === 2) {
      params.startTime = dateRange.value[0]
      params.endTime = dateRange.value[1]
    }
    const resp = await getAuditLogs(params)
    logs.value = resp.data.data.data || []
    total.value = resp.data.data.total || 0
  } catch (e) {
    console.error('[SQLAuditLog] 加载审计日志失败:', e)
    ElMessage.error('加载审计日志失败')
  } finally {
    loading.value = false
  }
}

function handleSearch() {
  currentPage.value = 1
  loadLogs()
}

async function searchUsers(query) {
  if (!query) {
    userList.value = []
    return
  }
  userLoading.value = true
  try {
    const resp = await findUserBase(query)
    userList.value = resp.data.data || []
  } catch (e) {
    console.error('[SQLAuditLog] 搜索用户失败:', e)
  } finally {
    userLoading.value = false
  }
}

function handleReset() {
  queryParams.userId = ''
  queryParams.source = ''
  queryParams.sqlType = ''
  queryParams.riskLevel = ''
  queryParams.keyword = ''
  dateRange.value = []
  currentPage.value = 1
  loadLogs()
}

function onSizeChange() {
  currentPage.value = 1
  loadLogs()
}

function getTypeTag(type_) {
  const map = {
    DROP: 'danger', TRUNCATE: 'danger', DELETE: 'warning', ALTER: 'warning', UPDATE: 'info', INSERT: 'success',
    SELECT: 'info', CREATE: 'info', IMPORT: 'warning', SHOW: 'info', DESCRIBE: 'info', EXPLAIN: 'info',
    EXPORT: 'warning', DDL: 'warning', RESTORE: 'danger', SYNC: 'warning', PERMISSION_CHANGE: 'danger',
    DB_PRIVILEGE: 'danger', SHELL: 'danger', CODEGEN: 'warning', FS_WRITE: 'info', PERM_DENIED: 'danger',
  }
  return map[type_] || 'info'
}

function getRiskTag(level) {
  const map = { high: 'danger', medium: 'warning', low: 'info' }
  return map[level] || 'info'
}

function getRiskLabel(level) {
  const map = { high: '高', medium: '中', low: '低' }
  return map[level] || level
}

function showSqlDetail(row) {
  sqlDetail.value = row
  sqlDialogVisible.value = true
}

function showErrorDetail(row) {
  errorDetail.value = row.errorMsg
  errorDialogVisible.value = true
}

onMounted(() => {
  initTheme()
  loadLogs()
})
</script>

<style scoped>
.admin-audit-log {
  height: 100vh;
  background: var(--bg-tertiary);
  overflow: hidden;
}

.admin-shell {
  max-width: 1580px;
  height: 100%;
  margin: 0 auto;
  padding: 16px 28px 24px;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

/* 身份条 */
.identity-bar {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 14px 20px;
  border-radius: 12px;
  background: var(--admin-gradient);
  color: #ffffff;
  box-shadow: 0 8px 24px rgba(76, 29, 149, 0.18);
}

.identity-left {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
  flex-wrap: wrap;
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

.audit-panel {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: 16px;
  border-radius: 12px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
  box-sizing: border-box;
  overflow: hidden;
}

.table-wrapper {
  flex: 1;
  min-height: 0;
  overflow: hidden;
}

.pagination-bar {
  display: flex;
  justify-content: flex-end;
  height: 60px;
  flex-shrink: 0;
}

.sql-cell {
  max-width: 100%;
  overflow: hidden;
}

.sql-preview {
  display: inline-block;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--accent-color);
  font-family: 'Consolas', 'Courier New', monospace;
  font-size: 13px;
}

.sql-preview:hover {
  text-decoration: underline;
}

.sql-full-text {
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: 4px;
  padding: 12px;
  font-family: 'Consolas', 'Courier New', monospace;
  font-size: 13px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-all;
  max-height: 520px;
  overflow-y: auto;
  color: var(--text-primary);
}

.error-cell {
  max-width: 100%;
  overflow: hidden;
}

.error-preview {
  display: inline-block;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--el-color-danger);
  font-family: 'Consolas', 'Courier New', monospace;
  font-size: 13px;
}

.error-preview:hover {
  text-decoration: underline;
}

.error-full-text {
  background: var(--bg-secondary);
  border: 1px solid var(--border-primary);
  border-radius: 4px;
  padding: 12px;
  font-family: 'Consolas', 'Courier New', monospace;
  font-size: 13px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-all;
  max-height: 500px;
  overflow-y: auto;
  color: var(--el-color-danger);
}

@media (max-width: 767px) {
  .admin-shell {
    padding: 16px 14px 20px;
  }

  .identity-bar {
    flex-wrap: wrap;
    padding: 12px 14px;
  }

  .identity-title {
    font-size: 18px;
  }
}
</style>

<style>
.sql-detail-dialog .el-dialog__body {
  max-height: 70vh;
  overflow-y: auto;
}
</style>