import http from './index'
import type { AxiosResponse } from 'axios'

/** 通用接口响应结构 */
export interface ApiResponse<T = unknown> {
  code: number
  msg?: string
  data: T
}

/** 当前登录用户信息 */
export interface CurrentUser {
  id: string
  name: string
  isAdmin: boolean
}

/** 登录类型 */
export type LoginType = 'pwd' | 'token' | 'bio'

/** 密码登录参数 */
export interface LoginByPasswordParams {
  name: string
  password: string
}

/** WebAuthn 登录断言（navigator.credentials.get 结果） */
export interface BioAssertion {
  id: string
  rawId: string
  clientDataJSON: string
  authenticatorData: string
  signature: string
  userHandle?: string
}

/** 生物识别登录参数 */
export interface LoginByBioParams {
  key: string
  clientType: string
  challengeId: string
  bioAssertion: BioAssertion
}

/** 生物识别 challenge 响应 */
export interface BioChallengeResponse {
  challenge: string
  challengeId: string
  rpId: string
}

/** 生物识别注册 challenge 响应 */
export interface BioRegisterChallengeResponse extends BioChallengeResponse {
  userId: string
  userName: string
  displayName: string
}

/** 生物识别注册提交参数 */
export interface BioRegistrationPayload {
  clientType: string
  challengeId: string
  credentialId: string
  rawId: string
  clientDataJSON: string
  authenticatorData: string
  publicKey: string
  publicKeyAlgorithm: number
  transports: string[]
}

/** 系统模式信息 */
export interface SysModeInfo {
  isRemote: boolean
}

/** 权限检查结果 */
export interface PermissionResult {
  allowed: boolean
}

/** 登录响应（密码/生物识别）：token 在响应头 authentication 中 */
export interface LoginResponse {
  user: CurrentUser
  authentication: string
}

/** Token 登录响应：authentication 字段在响应体 data 中 */
export interface TokenLoginResponse {
  user: CurrentUser
  authentication: string
}

/**
 * 密码登录
 * 对应 POST /login，Content-Type: application/x-www-form-urlencoded
 * token 从响应头 authentication 获取
 */
export function loginByPassword(params: LoginByPasswordParams): Promise<AxiosResponse<ApiResponse<CurrentUser>>> {
  const body = new URLSearchParams()
  body.append('name', params.name)
  body.append('password', params.password)
  body.append('loginType', 'pwd')
  return http.post('/login', body, {
    headers: {
      'Content-Type': 'application/x-www-form-urlencoded'
    }
  })
}

/**
 * Token 登录
 * 对应 POST /login，token 从响应体 data.authentication 获取
 */
export function loginByToken(token: string): Promise<AxiosResponse<ApiResponse<CurrentUser & { authentication: string }>>> {
  const body = new URLSearchParams()
  body.append('key', token)
  body.append('loginType', 'token')
  return http.post('/login', body)
}

/**
 * 生物识别登录
 * 对应 POST /login（JSON），提交服务端 challenge 与完整 WebAuthn 断言；token 从响应头 authentication 获取
 */
export function loginByBio(params: LoginByBioParams): Promise<AxiosResponse<ApiResponse<CurrentUser>>> {
  return http.post('/login', {
    key: params.key,
    loginType: 'bio',
    clientType: params.clientType,
    challengeId: params.challengeId,
    bioAssertion: params.bioAssertion,
  })
}

/** 获取生物识别登录 challenge（匿名接口） */
export function getBioLoginChallenge(
  clientType = 'pc',
  credentialId?: string,
): Promise<AxiosResponse<ApiResponse<BioChallengeResponse>>> {
  return http.post('/login/bio/challenge', { clientType, credentialId })
}

/** 获取生物识别注册 challenge（需登录） */
export function getBioRegisterChallenge(
  clientType = 'pc',
): Promise<AxiosResponse<ApiResponse<BioRegisterChallengeResponse>>> {
  return http.post('/login/bio/register/challenge', { clientType })
}

/** 提交生物识别注册响应（需登录） */
export function registerBio(
  payload: BioRegistrationPayload,
): Promise<AxiosResponse<ApiResponse<unknown>>> {
  return http.post('/login/bio/register', payload)
}

/** 解绑当前终端的生物识别凭证（需登录） */
export function unbindBio(clientType = 'pc'): Promise<AxiosResponse<ApiResponse<unknown>>> {
  return http.post('/login/bio/unbind', { clientType })
}

/** 查询当前终端是否已绑定生物识别凭证（需登录） */
export function getBioStatus(
  clientType = 'pc',
): Promise<AxiosResponse<ApiResponse<{ bound: boolean }>>> {
  return http.get('/login/bio/status', { params: { clientType } })
}

/** 登出，对应 POST /logout */
export function logout(): Promise<AxiosResponse<ApiResponse<string>>> {
  return http.post('/logout')
}

/**
 * 修改密码
 * 对应 POST /changePassword，使用 URLSearchParams 传参
 */
export function changePassword(oldPassword: string, newPassword: string): Promise<AxiosResponse<ApiResponse<unknown>>> {
  const body = new URLSearchParams()
  body.append('oldPassword', oldPassword)
  body.append('newPassword', newPassword)
  return http.post('/changePassword', body)
}

/** 获取系统模式（是否远程模式），对应 GET /sysMode */
export function getSysMode(): Promise<AxiosResponse<unknown>> {
  return http.get('/sysMode')
}

/** 检查是否可使用经典视图，对应 GET /canUseClassicView */
export function canUseClassicView(): Promise<AxiosResponse<ApiResponse<PermissionResult>>> {
  return http.get('/canUseClassicView')
}

/** 检查是否可修改数据，对应 GET /canModifyData */
export function canModifyData(): Promise<AxiosResponse<ApiResponse<PermissionResult>>> {
  return http.get('/canModifyData')
}
