<template>
  <div class="settings-page">
    <div class="settings-page-head">
      <h2>外部认证</h2>
      <p>配置外部用户认证接口，用于远程模式下的外部账号登录校验。</p>
    </div>

    <div v-if="!isRemote" class="settings-card">
      <el-empty description="外部认证仅在远程模式下可用" />
    </div>

    <div v-else v-loading="loading" class="settings-card">
      <div class="card-head">
        <h3>外部用户认证</h3>
        <p class="card-hint">
          保存后写入共享管理库，本实例立即刷新，其他实例将在数秒内同步生效。
        </p>
      </div>
      <el-form label-width="120px" class="auth-form">
        <el-form-item label="认证接口 URL">
          <el-input v-model="form.outterUser" placeholder="http://localhost:8081/api/login" clearable />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="testing" @click="handleTest">测试接口</el-button>
          <span class="test-hint">测试请求由当前响应实例发起，多实例部署下各实例网络环境可能不同，测试结果仅代表当前实例。</span>
        </el-form-item>
      </el-form>
      <div class="card-actions">
        <span v-if="dirty" class="dirty-hint"><span class="dirty-dot"></span>有未保存的改动</span>
        <el-button type="primary" :loading="saving" @click="save">保存外部认证</el-button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { getSystemConfig, saveSystemConfig, testOutterUser } from '@/api/system'
import { unwrap } from '@/utils/apiResult'

const isRemote = ref(sessionStorage.getItem('isRemote') === 'true')
const multiInstance = computed(() => isRemote.value && sessionStorage.getItem('isDesktop') !== 'true')

const loading = ref(false)
const saving = ref(false)
const testing = ref(false)
const initialValue = ref('')

const form = reactive({
  outterUser: '',
})

const dirty = computed(() => initialValue.value !== '' && form.outterUser.trim() !== initialValue.value)

async function load() {
  loading.value = true
  try {
    const resp = await getSystemConfig()
    const data = resp.data?.data || {}
    form.outterUser = data.outterUser || ''
    initialValue.value = form.outterUser.trim()
  } catch (e: any) {
    ElMessage.error(e?.message || '加载外部认证配置失败')
  } finally {
    loading.value = false
  }
}

async function save() {
  saving.value = true
  try {
    unwrap(await saveSystemConfig({ outterUser: form.outterUser.trim() }))
    ElMessage.success(multiInstance.value ? '已保存，所有实例将在数秒内生效' : '已保存')
    await load()
  } catch (e: any) {
    ElMessage.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}

function handleTest() {
  testing.value = true
  testOutterUser(form.outterUser.trim())
    .then((resp) => {
      if (resp.data.code === 200) {
        ElMessage.success('测试成功：' + JSON.stringify(resp.data.data))
      } else {
        ElMessage.error('测试失败，请检查接口配置')
      }
    })
    .catch((err) => {
      ElMessage.error('测试失败：' + (err?.message || '接口无响应'))
    })
    .finally(() => {
      testing.value = false
    })
}

onMounted(() => {
  void load()
})
</script>

<style scoped>
.settings-page {
  height: 100%;
  overflow-y: auto;
  box-sizing: border-box;
  padding-right: 4px;
  max-width: 920px;
}

.settings-page-head {
  margin-bottom: 16px;
}

.settings-page-head h2 {
  margin: 0 0 6px;
  font-size: 20px;
  font-weight: 600;
  color: var(--text-primary);
}

.settings-page-head p {
  margin: 0;
  font-size: 12.5px;
  color: var(--text-tertiary);
  line-height: 1.6;
}

.settings-card {
  border-radius: 12px;
  border: 1px solid var(--border-primary);
  background: var(--bg-primary);
  padding: 22px 24px;
}

.card-head {
  margin-bottom: 16px;
}

.card-head h3 {
  margin: 0 0 4px;
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
}

.card-hint {
  margin: 0;
  font-size: 12px;
  color: var(--text-tertiary);
  line-height: 1.6;
}

.auth-form :deep(.el-form-item) {
  margin-bottom: 18px;
}

.test-hint {
  margin-left: 12px;
  font-size: 12px;
  color: var(--text-tertiary);
  line-height: 1.6;
}

.card-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 12px;
  padding-top: 16px;
  border-top: 1px solid var(--border-secondary);
}

.dirty-hint {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--admin-accent);
}

.dirty-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--admin-accent);
}
</style>
