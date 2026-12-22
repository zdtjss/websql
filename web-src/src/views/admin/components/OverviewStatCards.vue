<template>
  <div class="stat-cards">
    <div v-for="card in cards" :key="card.key" class="stat-card">
      <div class="stat-label">{{ card.label }}</div>
      <div class="stat-value">{{ card.value }}</div>
      <div class="stat-hint">{{ card.hint }}</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { AdminOverviewUsage } from '@/api/admin'

const props = defineProps<{
  usage: AdminOverviewUsage
}>()

function fmtNum(v: unknown): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—'
  return v.toLocaleString('zh-CN')
}

const cards = computed(() => {
  const u = props.usage || ({} as AdminOverviewUsage)
  return [
    { key: 'users', label: '用户总数', value: fmtNum(u.users), hint: `含 ${fmtNum(u.admins)} 管理员` },
    { key: 'connections', label: '连接总数', value: fmtNum(u.connections), hint: '已配置数据源' },
    { key: 'aiSessions', label: 'AI 会话', value: fmtNum(u.aiSessions), hint: '累计会话' },
    { key: 'auditLast24h', label: '今日执行', value: fmtNum(u.auditLast24h), hint: '近 24 小时' },
    { key: 'auditFailed', label: '失败操作', value: fmtNum(u.auditFailed), hint: '历史累计' },
    { key: 'activeUsers24h', label: '活跃用户', value: fmtNum(u.activeUsers24h), hint: '近 24 小时' },
  ]
})
</script>

<style scoped>
.stat-cards {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 12px;
}

.stat-card {
  min-width: 0;
  padding: 10px 14px;
  border-radius: 10px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
  transition: border-color 0.18s ease, box-shadow 0.18s ease;
}

.stat-card:hover {
  border-color: var(--admin-accent-border);
  box-shadow: 0 6px 18px rgba(109, 40, 217, 0.06);
}

.stat-label {
  font-size: 12.5px;
  color: var(--text-secondary);
  line-height: 1.35;
}

.stat-value {
  margin-top: 4px;
  font-size: 24px;
  font-weight: 600;
  line-height: 1.15;
  color: var(--admin-accent);
  font-variant-numeric: tabular-nums;
  letter-spacing: -0.3px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.stat-hint {
  margin-top: 3px;
  font-size: 11.5px;
  color: var(--text-tertiary);
  line-height: 1.35;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

@media (max-width: 1279px) {
  .stat-cards {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@media (max-width: 767px) {
  .stat-cards {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
  }

  .stat-card {
    padding: 10px 12px;
  }

  .stat-value {
    font-size: 22px;
  }
}
</style>
