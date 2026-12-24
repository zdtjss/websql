<template>
  <!-- 统一数据库监控面板：合并自 EnhancedMonitorPanel + ServerStatusPanel -->
  <!-- 拆分原则：主容器仅负责对话框骨架、Tab 状态编排与数据透传；
       每个 Tab 的状态、数据加载、自动刷新、AI 分析均下沉到对应子组件。 -->
  <el-dialog
    v-model="visible"
    title="数据库监控"
    width="960px"
    :draggable="true"
    destroy-on-close
    class="classical-dialog db-monitor-dialog"
    aria-label="数据库监控对话框"
    @opened="onOpen"
  >
    <el-tabs v-model="activeTab" type="card">
      <el-tab-pane v-for="tab in visibleTabs" :key="tab.name" :label="tab.label" :name="tab.name">
        <component
          :is="tab.component"
          :conn-id="connId"
          :schema="tab.schema ? schema : undefined"
          :active="activeTab === tab.name"
        />
      </el-tab-pane>
    </el-tabs>

    <template #footer>
      <el-button @click="visible = false">关闭</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, ref } from 'vue'
import { getVisibleMonitorTabs } from './components/monitorTabs'

// 双向绑定可见性
const visible = defineModel({ default: false })
const { connId, schema, dbType, initialTab } = defineProps({
  connId: String,
  schema: String,
  // 当前连接数据库类型，用于裁剪不适用的页签（如 InnoDB 仅 MySQL/MariaDB 支持）
  dbType: { type: String, default: '' },
  // 打开时聚焦的 Tab：overview / sessions / performance / variables / status 等
  initialTab: { type: String, default: 'overview' },
})

// ============ 通用状态 ============
const activeTab = ref('overview')
const visibleTabs = computed(() => getVisibleMonitorTabs(dbType))

function onOpen() {
  // 应用初始 Tab（树节点的"服务器状态"/"实时监控"可指定聚焦 Tab）
  // destroy-on-close 保证每次打开时子组件重新挂载，无需手动重置数据
  const target = initialTab || 'overview'
  activeTab.value = visibleTabs.value.some((tab) => tab.name === target)
    ? target
    : visibleTabs.value[0]?.name || 'overview'
}
</script>
