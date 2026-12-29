<template>
  <el-dialog v-model="dialogVisible" @close="handleClose" width="350px" :draggable="true" @keyup.enter="login" @opened="loginNameInput?.focus()">
    <el-form ref="loginFormRef" :model="loginForm" :rules="loginRules" label-width="80px">
      <el-form-item label="用户名" prop="name">
        <el-input ref="loginNameInput" v-model="loginForm.name" />
      </el-form-item>
      <el-form-item label="密&nbsp;&nbsp;&nbsp;码" prop="password">
        <el-input v-model="loginForm.password" type="password" />
      </el-form-item>
    </el-form>
    <template #footer>
      <span class="dialog-footer">
        <el-button type="primary" @click="login" :loading="logining">登录</el-button>
        <el-button @click="handleClose">关闭</el-button>
      </span>
    </template>
  </el-dialog>
</template>

<script setup>
import { getPublicConfig } from '@/api/system'
import { loginByBio as loginByBioApi } from '@/api/auth'
import http from '@/api/index'
import { ElMessage } from 'element-plus'
import { reactive, ref, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { resetDefaultHomepageCache } from '@/router'
import { readStoredUser, resolveLandingPath } from '@/router/landing'
import { useStorage, restoreFromBackend } from '@/composables/useStorage'
import { useAuthStore } from '@/stores/auth'
import {
  bioSkipAutoLoginKey,
  createBioAssertion,
  handleBioCredentialMissing,
  isBioCancelError,
  isPlatformAuthenticatorAvailable,
  readStoredBioCredential,
  saveStoredBioCredential,
} from '@/utils/bioAuth'

const router = useRouter()
const storage = useStorage()
const authStore = useAuthStore()

const dialogVisible = defineModel({ default: false })

const emit = defineEmits(['login-success', 'login-cancel'])

const loginFormRef = useTemplateRef('loginFormRef')
const loginNameInput = useTemplateRef('loginNameInput')
const loginForm = ref({ name: '', password: '' })
const logining = ref(false)

const loginRules = reactive({
  name: [
    { required: true, message: '请输入用户名', trigger: 'blur' }
  ],
  password: [
    { required: true, message: '请输入密码', trigger: 'blur' }
  ]
})

// 生物识别自动登录失败/取消后需要回落到密码表单，避免 watch 再次触发自动登录形成循环
let suppressAutoLogin = false
// 自动登录（含平台认证器检测）进行中：避免重复触发产生并发的生物识别弹框
let autoLoginPending = false

watch(dialogVisible, (newVal) => {
  if (!newVal) return
  if (suppressAutoLogin) {
    suppressAutoLogin = false
    return
  }
  tryAutoLogin()
})

function handleClose() {
  dialogVisible.value = false
  emit('login-cancel')
}

function applyLanding(homepage) {
  const user = readStoredUser()
  const isRemote = sessionStorage.getItem('isRemote') === 'true'
  const target = resolveLandingPath({
    isAdmin: !!user.isAdmin,
    isRemote,
    defaultHomepage: homepage === 'classical' ? 'classical' : 'ai',
  })
  if (router.currentRoute.value.path !== target) {
    router.push(target)
  }
}

function navigateAfterLogin() {
  resetDefaultHomepageCache()
  // 只读默认首页偏好：必须用公开配置接口。管理员专属的 /system/config/all/get
  // 对普通用户返回 403，登录后会误弹「无权访问」。
  getPublicConfig().then(resp => {
    const homepage = resp.data?.data?.defaultHomepage || storage.getItem('defaultHomepage') || 'ai'
    storage.setItem('defaultHomepage', homepage)
    applyLanding(homepage)
  }).catch(() => {
    applyLanding(storage.getItem('defaultHomepage') || 'ai')
  })
}

function login() {
  loginFormRef.value.validate(isValid => {
    if (isValid) {
      logining.value = true
      const params = new URLSearchParams()
      params.append('name', loginForm.value.name)
      params.append('password', loginForm.value.password)
      params.append('loginType', 'pwd')
      http.post('/login', params, {
        headers: {
          'Content-Type': 'application/x-www-form-urlencoded'
        }
      }).then((resp) => {
        if (resp.data.code !== 200) {
          ElMessage.error(resp.data.msg || '登录失败')
          return
        }
        const token = resp.headers.get('authentication')
        if (token) authStore.setToken(token)
        authStore.setUser(resp.data.data)
        loginForm.value = {}
        dialogVisible.value = false
        emit('login-success', resp.data.data)
        ElMessage('登录成功')
        restoreFromBackend().then(navigateAfterLogin)
      }).catch(() => {
      }).finally(() => {
        logining.value = false
      })
    }
  })
}

function loginByToken(token) {
  const params = new URLSearchParams()
  params.append('key', token)
  params.append('loginType', 'token')
  http.post('/login', params).then((resp) => {
    if (resp.data.code == 200) {
      authStore.setToken(resp.data.data['authentication'])
      authStore.setUser(resp.data.data)
      loginForm.value = {}
      logining.value = false
      dialogVisible.value = false
      emit('login-success', resp.data.data)
      ElMessage('登录成功')
      navigateAfterLogin()
    } else {
      console.error('[LoginDialog] 登录失败 - code:', resp.data.code)
      ElMessage.error(resp.data.msg || '登录失败')
      dialogVisible.value = true
    }
  }).catch((error) => {
    console.error('[LoginDialog] 登录异常:', error)
    ElMessage.error('登录失败')
    dialogVisible.value = true
  })
}

async function loginBio() {
  try {
    const params = await createBioAssertion()
    const resp = await loginByBioApi(params)
    if (resp.data.code == 200) {
      const token = resp.headers.get('authentication')
      if (token) authStore.setToken(token)
      authStore.setUser(resp.data.data)
      const stored = readStoredBioCredential()
      saveStoredBioCredential({
        id: params.key,
        transports: stored?.id === params.key ? stored.transports : [],
      })
      loginForm.value = {}
      logining.value = false
      dialogVisible.value = false
      emit('login-success', resp.data.data)
      ElMessage('登录成功')
      navigateAfterLogin()
    } else {
      const msg = resp.data.msg || '登录失败'
      if (handleBioCredentialMissing(msg)) {
        ElMessage.error('本机指纹/面容凭证已失效，请使用密码登录后重新注册')
      } else {
        ElMessage.error(msg)
      }
      suppressAutoLogin = true
      dialogVisible.value = true
    }
  } catch (error) {
    // 用户取消系统验证框时静默返回并回到密码登录
    if (isBioCancelError(error)) {
      suppressAutoLogin = true
      dialogVisible.value = true
      return
    }
    console.error('[LoginDialog] bio登录异常:', error)
    if (!error?.response) {
      ElMessage.error(error?.message || '登录失败')
    }
    suppressAutoLogin = true
    dialogVisible.value = true
  }
}

async function tryAutoLogin() {
  if (autoLoginPending) return
  const searchParams = new URLSearchParams(window.location.search)
  const authorization = searchParams.get('authorization')
  if (authorization) {
    loginByToken(authorization)
    return
  }
  // 显式退出登录后（成功登录前）：只展示密码登录，不自动唤起生物识别
  if (sessionStorage.getItem(bioSkipAutoLoginKey)) return
  const credential = readStoredBioCredential()
  if (!credential) return
  autoLoginPending = true
  try {
    if (!(await isPlatformAuthenticatorAvailable())) return
    dialogVisible.value = false
    await loginBio()
  } finally {
    autoLoginPending = false
  }
}

defineExpose({
  tryAutoLogin
})
</script>
