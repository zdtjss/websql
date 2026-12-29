<template>
  <el-dialog v-model="visible" title="生物识别" width="460px" :draggable="true" append-to-body>
    <div class="bio-body">
      <el-alert title="生物识别登录" type="info" :closable="false" show-icon>
        <template #default>
          使用指纹或面容识别快速登录系统，仅在当前设备支持生物识别时可用。凭证仅保存在当前设备与当前账号下。
        </template>
      </el-alert>

      <div class="bio-user">
        <span class="bio-user-label">当前账号</span>
        <span class="bio-user-name">{{ userName || '未登录' }}</span>
        <span v-if="isCurrentUserAdmin" class="role-badge role-badge--admin">管理员</span>
      </div>

      <el-form label-width="90px" class="bio-form">
        <el-form-item label="设备支持">
          <el-tag :type="supported ? 'success' : 'danger'" size="small">
            {{ supported ? '支持' : '不支持' }}
          </el-tag>
        </el-form-item>
        <el-form-item label="已注册">
          <el-tag :type="registered ? 'success' : 'info'" size="small">
            {{ registered ? '已注册' : '未注册' }}
          </el-tag>
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            :disabled="!supported || !currentUserId || registering"
            :loading="registering"
            @click="register"
          >
            <el-icon><User /></el-icon>
            {{ registered ? '重新注册' : '注册生物识别' }}
          </el-button>
          <el-button v-if="registered" type="danger" :loading="removing" @click="remove">
            <el-icon><Delete /></el-icon>
            解绑生物识别
          </el-button>
        </el-form-item>
      </el-form>
    </div>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Delete, User } from '@element-plus/icons-vue'
import { getBioStatus, unbindBio } from '@/api/auth'
import { useAuthStore } from '@/stores/auth'
import {
  clearStoredBioCredential,
  isBioCancelError,
  isPlatformAuthenticatorAvailable,
  performBioRegistration,
} from '@/utils/bioAuth'

const visible = defineModel<boolean>({ default: false })
const authStore = useAuthStore()

const supported = ref(false)
const registered = ref(false)
const registering = ref(false)
const removing = ref(false)

const currentUser = computed(() => authStore.currentUser)
const currentUserId = computed(() => currentUser.value?.id || '')
const userName = computed(() => currentUser.value?.name || currentUser.value?.id || '')
const isCurrentUserAdmin = computed(() => !!currentUser.value?.isAdmin && authStore.isRemote)

function showBioError(error: any, fallback: string) {
  // http 拦截器已对 HTTP 错误弹过提示，仅客户端本地异常或业务 code 需要兜底展示
  if (!error?.response) {
    ElMessage(error?.message || fallback)
  }
}

async function refreshState() {
  supported.value = await isPlatformAuthenticatorAvailable()
  try {
    const resp = await getBioStatus('pc')
    registered.value = resp.data?.code === 200 && resp.data?.data?.bound === true
  } catch {
    registered.value = false
  }
}

// 兼容按需挂载（v-if）时组件带着 visible=true 首次挂载，open 事件不会补发
watch(
  visible,
  (opened) => {
    if (opened) void refreshState()
  },
  { immediate: true }
)

async function register() {
  if (!supported.value) {
    ElMessage.error('您的设备不支持指纹/面容识别')
    return
  }
  if (!currentUser.value?.id) {
    ElMessage.error('请先登录')
    return
  }
  registering.value = true
  try {
    await performBioRegistration()
    ElMessage.success('注册成功')
    await refreshState()
  } catch (e: any) {
    if (isBioCancelError(e)) {
      ElMessage('已取消生物识别注册')
      return
    }
    showBioError(e, '注册失败')
  } finally {
    registering.value = false
  }
}

async function remove() {
  removing.value = true
  try {
    const resp = await unbindBio('pc')
    if (resp.data?.code !== 200) {
      ElMessage.error(resp.data?.msg || '解绑失败')
      return
    }
    clearStoredBioCredential()
    ElMessage.success('已解绑生物识别')
    await refreshState()
  } catch (e: any) {
    showBioError(e, '解绑失败')
  } finally {
    removing.value = false
  }
}
</script>

<style scoped>
.bio-body {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.bio-user {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--text-secondary);
}

.bio-user-label {
  color: var(--text-tertiary);
}

.bio-user-name {
  color: var(--text-primary);
  font-weight: 500;
}

.bio-form :deep(.el-form-item) {
  margin-bottom: 14px;
}
</style>
