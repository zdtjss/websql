<template>
  <el-config-provider :locale="zhCn">
    <router-view />
    <MouseGestureOverlay />
    <PageFindBar v-if="isDesktop" />
  </el-config-provider>
</template>

<script setup>
import { watch } from 'vue'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import MouseGestureOverlay from '@/components/common/MouseGestureOverlay.vue'
import PageFindBar from '@/components/common/PageFindBar.vue'
import { useAuthStore } from '@/stores/auth'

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
</script>
