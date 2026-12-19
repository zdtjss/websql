<template>
  <el-config-provider :locale="zhCn">
    <div v-if="routeLoading" class="route-progress" role="progressbar" aria-label="页面加载中">
      <div class="route-progress-bar"></div>
    </div>
    <router-view />
    <MouseGestureOverlay />
    <PageFindBar v-if="isDesktop" />
  </el-config-provider>
</template>

<script setup>
import { onBeforeUnmount, ref, watch } from 'vue'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import MouseGestureOverlay from '@/components/common/MouseGestureOverlay.vue'
import PageFindBar from '@/components/common/PageFindBar.vue'
import { useAuthStore } from '@/stores/auth'
import router from '@/router'

// 桌面模式才挂载页面内查找栏（Ctrl/Cmd+F 触发）
const isDesktop = sessionStorage.getItem('isDesktop') === 'true'

// 全局角色皮肤：仅远程模式管理员挂载 data-role="admin"（浅/深色主题切换与 data-role 正交互不影响）
const authStore = useAuthStore()
watch(
  () => [authStore.isRemote, authStore.currentUser?.isAdmin],
  () => {
    if (authStore.isRemote && authStore.currentUser?.isAdmin) {
      document.documentElement.setAttribute('data-role', 'admin')
    } else {
      document.documentElement.removeAttribute('data-role')
    }
  },
  { immediate: true }
)

// 路由切换顶部进度条：首次进入懒加载页面（下载/解析大分包）时给出明确等待反馈
const routeLoading = ref(false)
let routeShowTimer = null
const ROUTE_LOADING_DELAY = 120

function clearRouteTimer() {
  if (routeShowTimer !== null) {
    window.clearTimeout(routeShowTimer)
    routeShowTimer = null
  }
}

router.beforeEach((to, from) => {
  clearRouteTimer()
  if (to.path !== from.path && !routeLoading.value) {
    routeShowTimer = window.setTimeout(() => {
      routeShowTimer = null
      routeLoading.value = true
    }, ROUTE_LOADING_DELAY)
  }
})

function finishRouteLoading() {
  clearRouteTimer()
  routeLoading.value = false
}

router.afterEach(() => finishRouteLoading())
router.onError(() => finishRouteLoading())

onBeforeUnmount(() => {
  clearRouteTimer()
})
</script>

<style scoped>
.route-progress {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  height: 2px;
  z-index: 4000;
  overflow: hidden;
  pointer-events: none;
  background: color-mix(in srgb, var(--accent-color) 16%, transparent);
}

.route-progress-bar {
  width: 40%;
  height: 100%;
  border-radius: 0 2px 2px 0;
  background: linear-gradient(90deg, transparent 0%, var(--accent-color) 35%, var(--accent-color) 100%);
  animation: route-progress-slide 1.05s ease-in-out infinite;
}

@keyframes route-progress-slide {
  0% {
    transform: translateX(-100%);
  }
  100% {
    transform: translateX(280%);
  }
}
</style>
