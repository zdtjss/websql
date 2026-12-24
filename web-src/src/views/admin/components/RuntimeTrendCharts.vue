<template>
  <div class="runtime-trends">
    <RuntimeTrendChart
      v-for="item in RUNTIME_METRIC_TABS"
      :key="item.key"
      :metric="item.key"
      :points="points"
      :loading="loading"
      :range="range"
      :snapshot="snapshot"
      height="180px"
    />
  </div>
</template>

<script setup lang="ts">
import type { InstanceMetrics, OverviewHistoryMetricsPoint, OverviewHistoryRange } from '@/api/admin'
import RuntimeTrendChart from './RuntimeTrendChart.vue'
import { RUNTIME_METRIC_TABS } from './runtimeFormat'

defineProps<{
  points: OverviewHistoryMetricsPoint[]
  loading: boolean
  range: OverviewHistoryRange
  snapshot?: InstanceMetrics
}>()
</script>

<style scoped>
.runtime-trends {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

@media (max-width: 1279px) {
  .runtime-trends {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 767px) {
  .runtime-trends {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
