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
            删除生物识别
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
import { client, parsers, server } from '@passwordless-id/webauthn'
import { saveUserBio } from '@/api/auth'
import { useAuthStore } from '@/stores/auth'
import { useStorage } from '@/composables/useStorage'

const bioLocalStorageKey = 'nway_websql_bio_credential_id'

const visible = defineModel<boolean>({ default: false })
const authStore = useAuthStore()
const storage = useStorage()

const supported = ref(false)
const registered = ref(false)
const registering = ref(false)
const removing = ref(false)

const currentUser = computed(() => authStore.currentUser)
const currentUserId = computed(() => currentUser.value?.id || '')
const userName = computed(() => currentUser.value?.name || currentUser.value?.id || '')
const isCurrentUserAdmin = computed(() => !!currentUser.value?.isAdmin && authStore.isRemote)

function refreshState() {
  supported.value = client.isAvailable()
  registered.value = !!localStorage.getItem(bioLocalStorageKey)
}

// 兼容按需挂载（v-if）时组件带着 visible=true 首次挂载，open 事件不会补发
watch(
  visible,
  (opened) => {
    if (opened) refreshState()
  },
  { immediate: true }
)

async function register() {
  if (!supported.value) {
    ElMessage.error('您的设备不支持生物识别')
    return
  }
  if (!currentUser.value?.id) {
    ElMessage.error('请先登录')
    return
  }
  registering.value = true
  try {
    const registration = await client.register({
      challenge: server.randomChallenge(),
      user: { id: currentUser.value.id, name: currentUser.value.name || currentUser.value.id },
    })
    const parsed = parsers.parseRegistration(registration)
    storage.setItem(
      bioLocalStorageKey,
      JSON.stringify({ id: parsed.credential.id, transports: parsed.credential.transports }),
    )
    const resp = await saveUserBio(parsed.credential.id)
    if (resp.data.code === 200) {
      ElMessage.success('注册成功')
      refreshState()
    } else {
      ElMessage.error('注册失败')
    }
  } catch (e: any) {
    if (e?.name !== 'AbortError' && e?.name !== 'NotAllowedError') {
      ElMessage.error('注册失败')
    }
  } finally {
    registering.value = false
  }
}

function remove() {
  removing.value = true
  try {
    storage.removeItem(bioLocalStorageKey)
    ElMessage.success('删除成功')
    refreshState()
  } finally {
    removing.value = false
  }
}

void visible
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
