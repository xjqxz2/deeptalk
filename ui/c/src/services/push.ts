/**
 * Web Push 客户端：申请权限、订阅、退订、上报可见性。
 *
 * iOS 的硬性前提（缺一条就拿不到通知，且**不会报错**，只是永远收不到）：
 * 1. iOS 16.4+；
 * 2. 必须「添加到主屏幕」，从主屏图标启动——Safari 标签页里 PushManager 根本不存在；
 * 3. 权限申请必须由用户手势触发，页面加载时自动调用会被静默拒绝；
 * 4. 必须 HTTPS。
 *
 * 所以这里所有函数都设计成「可失败、可解释」：返回具体原因，让界面能告诉用户
 * 该怎么改，而不是转圈或静默失败。
 */
import { del, get, post } from '@deeptalk/shared'

/** 订阅配置。 */
export interface PushConfig {
  enabled: boolean
  public_key: string
  /** 当前账号是否已经有订阅 */
  subscribed?: boolean
}

/** 订阅能力检测结果。 */
export type PushSupport =
  | { ok: true }
  | { ok: false; reason: string; recoverable: boolean }

/** 当前是否以 PWA 独立窗口运行（iOS 只有这种形态才有推送）。 */
export function isStandalone(): boolean {
  if (typeof window === 'undefined') return false
  const displayMode = window.matchMedia?.('(display-mode: standalone)').matches
  // iOS Safari 用的是 navigator.standalone，标准里没有
  const iosStandalone = (window.navigator as unknown as { standalone?: boolean }).standalone === true
  return Boolean(displayMode || iosStandalone)
}

/** 是否 iOS / iPadOS。 */
export function isIOS(): boolean {
  if (typeof navigator === 'undefined') return false
  const ua = navigator.userAgent
  // iPadOS 13+ 的 UA 伪装成 Mac，用触点数补判
  const iPadOS = /Macintosh/.test(ua) && typeof document !== 'undefined' && 'ontouchend' in document
  return /iPad|iPhone|iPod/.test(ua) || iPadOS
}

/**
 * 检测推送能力。返回不可用的具体原因，供界面提示。
 * 注意：iOS 上「没添加到主屏幕」是**可恢复**的（引导安装即可），
 * 而系统版本过低、浏览器不支持则是不可恢复的。
 */
export function checkSupport(): PushSupport {
  if (typeof window === 'undefined') return { ok: false, reason: '当前环境不支持通知', recoverable: false }
  if (!('serviceWorker' in navigator) || !('PushManager' in window)) {
    if (isIOS() && !isStandalone()) {
      // iOS 上 PushManager 只在安装后的 PWA 里存在
      return { ok: false, reason: '请先把小橘添加到主屏幕，再从主屏图标打开', recoverable: true }
    }
    return { ok: false, reason: '当前浏览器不支持通知', recoverable: false }
  }
  if (isIOS() && !isStandalone()) {
    return { ok: false, reason: '请先把小橘添加到主屏幕，再从主屏图标打开', recoverable: true }
  }
  if (!window.isSecureContext) {
    return { ok: false, reason: '通知需要 HTTPS 环境', recoverable: false }
  }
  return { ok: true }
}

/** 推送配置（VAPID 公钥、是否启用）。 */
export function fetchPushConfig(): Promise<PushConfig> {
  return get<PushConfig>('/c/push/config')
}

/** 把 base64url 公钥转成 PushManager 需要的字节数组。 */
function urlBase64ToUint8Array(base64Url: string): Uint8Array<ArrayBuffer> {
  const padding = '='.repeat((4 - (base64Url.length % 4)) % 4)
  const base64 = (base64Url + padding).replace(/-/g, '+').replace(/_/g, '/')
  const raw = window.atob(base64)
  const output = new Uint8Array(new ArrayBuffer(raw.length))
  for (let i = 0; i < raw.length; i += 1) output[i] = raw.charCodeAt(i)
  return output
}

/**
 * 申请权限并订阅。
 * **必须由点击等用户手势调用**，否则 iOS 会静默拒绝。
 */
export async function subscribe(): Promise<{ ok: boolean; reason?: string }> {
  const support = checkSupport()
  if (!support.ok) return { ok: false, reason: support.reason }

  const config = await fetchPushConfig()
  if (!config.enabled || !config.public_key) {
    return { ok: false, reason: '服务端未启用通知' }
  }

  const permission = await Notification.requestPermission()
  if (permission !== 'granted') {
    return { ok: false, reason: permission === 'denied' ? '通知权限已被拒绝，请在系统设置里开启' : '没有获得通知权限' }
  }

  const registration = await navigator.serviceWorker.ready
  const existing = await registration.pushManager.getSubscription()
  const subscription =
    existing ??
    (await registration.pushManager.subscribe({
      // 所有浏览器都要求 true：不允许静默推送
      userVisibleOnly: true,
      applicationServerKey: urlBase64ToUint8Array(config.public_key),
    }))

  const json = subscription.toJSON()
  await post('/c/push/subscribe', {
    endpoint: json.endpoint ?? '',
    p256dh: json.keys?.p256dh ?? '',
    auth: json.keys?.auth ?? '',
  })
  return { ok: true }
}

/** 退订并通知服务端删除。 */
export async function unsubscribe(): Promise<void> {
  const registration = await navigator.serviceWorker.ready
  const subscription = await registration.pushManager.getSubscription()
  if (!subscription) return
  const endpoint = subscription.endpoint
  await del(`/c/push/unsubscribe?endpoint=${encodeURIComponent(endpoint)}`)
  await subscription.unsubscribe()
}

/** 是否已经在系统层面获得授权。 */
export function permissionState(): NotificationPermission | 'unsupported' {
  if (typeof Notification === 'undefined') return 'unsupported'
  return Notification.permission
}

/**
 * 上报「是否在前台」。
 *
 * 用 sendBeacon：切后台时页面可能马上被挂起，普通 fetch 有被丢掉的风险。
 * 服务端据此在生成完成时决定要不要推送。
 */
export function reportPresence(hidden: boolean): void {
  const body = JSON.stringify({ hidden })
  try {
    if (navigator.sendBeacon) {
      // sendBeacon 只能发 text/plain 或 form，这里用 Blob 明确类型
      const blob = new Blob([body], { type: 'application/json' })
      if (navigator.sendBeacon('/api/v1/c/push/presence', blob)) return
    }
  } catch {
    // 忽略：beacon 不可用时退回 fetch
  }
  void fetch('/api/v1/c/push/presence', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body,
    keepalive: true,
    credentials: 'include',
  }).catch(() => undefined)
}
