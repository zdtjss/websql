import type { ExtendedAuthenticatorTransport } from '@passwordless-id/webauthn'
import {
  getBioLoginChallenge,
  getBioRegisterChallenge,
  registerBio,
  type BioRegistrationPayload,
  type LoginByBioParams,
} from '@/api/auth'

/** 本机保存的生物识别凭证提示（仅用于登录时提示允许的 credentialId，不包含私钥） */
export const bioLocalStorageKey = 'nway_websql_bio_credential_id'
/** 显式退出登录后写入 sessionStorage 的标记：回登录入口时只展示密码登录，不自动唤起识别框 */
export const bioSkipAutoLoginKey = 'nway_websql_bio_skip_auto_login'

const BIO_CLIENT_TYPE = 'pc'

export interface StoredBioCredential {
  id: string
  transports: ExtendedAuthenticatorTransport[]
}

let webauthnModulePromise: Promise<typeof import('@passwordless-id/webauthn')> | null = null

function loadWebauthn() {
  if (!webauthnModulePromise) {
    webauthnModulePromise = import('@passwordless-id/webauthn')
  }
  return webauthnModulePromise
}

/** 读取本机保存的凭证提示，兼容旧版直接存储裸 credentialId 字符串 */
export function readStoredBioCredential(): StoredBioCredential | null {
  const raw = window.localStorage.getItem(bioLocalStorageKey)
  if (!raw) return null
  try {
    const parsed = JSON.parse(raw)
    if (typeof parsed === 'string' && parsed) {
      return { id: parsed, transports: [] }
    }
    if (parsed && typeof parsed.id === 'string' && parsed.id) {
      return {
        id: parsed.id,
        transports: Array.isArray(parsed.transports)
          ? (parsed.transports as ExtendedAuthenticatorTransport[])
          : [],
      }
    }
  } catch {
    return { id: raw, transports: [] }
  }
  return null
}

export function saveStoredBioCredential(credential: StoredBioCredential) {
  window.localStorage.setItem(bioLocalStorageKey, JSON.stringify({
    id: credential.id,
    transports: credential.transports || [],
  }))
}

export function clearStoredBioCredential() {
  window.localStorage.removeItem(bioLocalStorageKey)
}

/** 仅检测平台认证器（Windows Hello / Touch ID / Face ID 等），避免无指纹设备的浏览器误显示生物识别入口 */
export async function isPlatformAuthenticatorAvailable(): Promise<boolean> {
  try {
    const { client } = await loadWebauthn()
    if (!client.isAvailable()) return false
    return await client.isLocalAuthenticator()
  } catch {
    return false
  }
}

export function isBioCancelError(error: unknown): boolean {
  const name = (error as { name?: string } | null)?.name
  return name === 'NotAllowedError' || name === 'AbortError'
}

/** 服务端已不存在该凭证（如升级后需重新注册），清理失效的本地提示 */
export function handleBioCredentialMissing(message?: string): boolean {
  if (message === '无法获取用户信息') {
    clearStoredBioCredential()
    return true
  }
  return false
}

/**
 * 发起生物识别登录：
 * 1. 向服务端申请一次性 challenge（绑定本机凭证提示）
 * 2. 调用平台认证器签名 challenge
 * 3. 返回提交给 /login 的完整断言参数
 */
export async function createBioAssertion(): Promise<LoginByBioParams> {
  const { client } = await loadWebauthn()
  if (!client.isAvailable()) {
    throw new Error('当前浏览器不支持生物识别')
  }
  const stored = readStoredBioCredential()
  const allowCredentials = stored ? [{ id: stored.id, transports: stored.transports || [] }] : []

  const challengeResp = await getBioLoginChallenge(BIO_CLIENT_TYPE, stored?.id)
  const challengeData = challengeResp.data?.data
  if (challengeResp.data?.code !== 200 || !challengeData?.challenge) {
    throw new Error(challengeResp.data?.msg || '获取生物识别验证信息失败')
  }

  const authentication = await client.authenticate({
    challenge: challengeData.challenge,
    domain: challengeData.rpId || undefined,
    allowCredentials,
    userVerification: 'required',
    hints: ['client-device'],
  })

  return {
    key: authentication.id,
    clientType: BIO_CLIENT_TYPE,
    challengeId: challengeData.challengeId,
    bioAssertion: {
      id: authentication.id,
      rawId: authentication.rawId,
      clientDataJSON: authentication.response.clientDataJSON,
      authenticatorData: authentication.response.authenticatorData,
      signature: authentication.response.signature,
      userHandle: authentication.response.userHandle,
    },
  }
}

/**
 * 发起生物识别注册：
 * 1. 向服务端申请一次性 challenge 与服务端分配的不透明 userHandle
 * 2. 调用平台认证器创建凭证
 * 3. 将完整注册响应提交服务端验签并保存公钥
 * 4. 仅在服务端保存成功后才写入本地凭证提示
 */
export async function performBioRegistration(): Promise<StoredBioCredential> {
  const { client } = await loadWebauthn()
  if (!client.isAvailable()) {
    throw new Error('当前浏览器不支持生物识别')
  }
  const challengeResp = await getBioRegisterChallenge(BIO_CLIENT_TYPE)
  const challengeData = challengeResp.data?.data
  if (challengeResp.data?.code !== 200 || !challengeData?.challenge) {
    throw new Error(challengeResp.data?.msg || '获取生物识别注册信息失败')
  }

  const registration = await client.register({
    challenge: challengeData.challenge,
    domain: challengeData.rpId || undefined,
    user: {
      id: challengeData.userId,
      name: challengeData.userName,
      displayName: challengeData.displayName || challengeData.userName,
    },
    userVerification: 'required',
    hints: ['client-device'],
    attestation: false,
    discoverable: 'preferred',
    customProperties: {
      authenticatorSelection: {
        authenticatorAttachment: 'platform',
        userVerification: 'required',
        residentKey: 'preferred',
      },
    },
  })

  const transports: ExtendedAuthenticatorTransport[] = registration.response.transports || []
  const payload: BioRegistrationPayload = {
    clientType: BIO_CLIENT_TYPE,
    challengeId: challengeData.challengeId,
    credentialId: registration.id,
    rawId: registration.rawId,
    clientDataJSON: registration.response.clientDataJSON,
    authenticatorData: registration.response.authenticatorData,
    publicKey: registration.response.publicKey,
    publicKeyAlgorithm: registration.response.publicKeyAlgorithm,
    transports,
  }
  const saveResp = await registerBio(payload)
  if (saveResp.data?.code !== 200) {
    throw new Error(saveResp.data?.msg || '注册失败')
  }
  const credential = { id: registration.id, transports }
  saveStoredBioCredential(credential)
  return credential
}
