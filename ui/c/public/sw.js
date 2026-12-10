/**
 * 小橘 C 端 Service Worker。
 * 只缓存公开的静态资源与离线页，不缓存 /api（对话、SSE、账号数据永不落盘到 Cache Storage）。
 * 构建时由 config/vite.ts 注入本次构建版本。
 */
const VERSION = '__PWA_VERSION__'
const CACHE_PREFIX = 'deeptalk-c-'
const CACHE_NAME = `${CACHE_PREFIX}${VERSION}`
const OFFLINE_URL = '/offline.html'

/** 安装时直接缓存的最小离线资源。 */
const PRECACHE_URLS = [
  OFFLINE_URL,
  '/manifest.webmanifest',
  '/icons/favicon-64.png',
  '/icons/favicon-192.png',
  '/icons/icon-192.png',
  '/icons/icon-512.png',
  '/icons/icon-maskable-192.png',
  '/icons/icon-maskable-512.png',
  '/icons/apple-touch-icon.png',
]

/** 逐个缓存，单个资源失败不能导致整个 Service Worker 安装失败。 */
async function precache(cache, urls) {
  await Promise.allSettled(
    urls.map(async (url) => {
      const response = await fetch(new Request(url, { cache: 'reload' }))
      if (response.ok) await cache.put(url, response)
    }),
  )
}

/** 预缓存首屏 JS/CSS，减少再次打开时的等待；解析失败不影响安装。 */
async function precacheBuildAssets(cache) {
  try {
    const response = await fetch(new Request('/', { cache: 'reload' }))
    if (!response.ok) return
    const html = await response.text()
    const assets = new Set()
    const pattern = /(?:src|href)="(\/assets\/[^"]+)"/g
    let match = pattern.exec(html)
    while (match) {
      assets.add(match[1])
      match = pattern.exec(html)
    }
    await precache(cache, [...assets])
  } catch {
    // 首屏资源预缓存是增强项，失败时交给运行时缓存
  }
}

self.addEventListener('install', (event) => {
  event.waitUntil(
    (async () => {
      const cache = await caches.open(CACHE_NAME)
      await precache(cache, PRECACHE_URLS)
      await precacheBuildAssets(cache)
      // 新版本立即接管；旧缓存保留一代，避免旧页面懒加载 chunk 失效
      await self.skipWaiting()
    })(),
  )
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    (async () => {
      const keys = await caches.keys()
      const appCaches = keys.filter((key) => key.startsWith(CACHE_PREFIX) && key !== CACHE_NAME)
      const keep = new Set([CACHE_NAME, ...appCaches.slice(-1)])
      await Promise.all(
        keys.filter((key) => key.startsWith(CACHE_PREFIX) && !keep.has(key)).map((key) => caches.delete(key)),
      )
      await self.clients.claim()
    })(),
  )
})

/** 页面导航优先走网络，断网时返回离线说明页。 */
async function networkFirstNavigation(request) {
  try {
    return await fetch(request)
  } catch {
    const cached = await caches.match(OFFLINE_URL)
    if (cached) return cached
    return new Response('网络连接已断开，请恢复网络后重试。', {
      status: 503,
      headers: { 'Content-Type': 'text/plain; charset=utf-8' },
    })
  }
}

/** 带内容哈希的构建产物可以长期缓存，未命中时再请求网络并写回。 */
async function cacheFirst(request) {
  const cached = await caches.match(request)
  if (cached) return cached
  const response = await fetch(request)
  if (response.ok) {
    const cache = await caches.open(CACHE_NAME)
    await cache.put(request, response.clone())
  }
  return response
}

/** manifest 使用 stale-while-revalidate，更新后下次打开生效。 */
async function staleWhileRevalidate(request) {
  const cached = await caches.match(request)
  const network = fetch(request)
    .then(async (response) => {
      if (response.ok) {
        const cache = await caches.open(CACHE_NAME)
        await cache.put(request, response.clone())
      }
      return response
    })
    .catch(() => null)
  return cached || (await network) || Response.error()
}

self.addEventListener('fetch', (event) => {
  const request = event.request
  if (request.method !== 'GET') return

  const url = new URL(request.url)
  if (url.origin !== self.location.origin) return
  // 管理后台、接口、AI 应用都不进入 C 端缓存：
  // /apps/ 是 deepapps 反代出来的独立应用，被离线页顶掉会变成「网络已断开」的假象
  if (
    url.pathname.startsWith('/api/') ||
    url.pathname.startsWith('/admin') ||
    url.pathname.startsWith('/apps/')
  ) {
    return
  }

  if (request.mode === 'navigate') {
    event.respondWith(networkFirstNavigation(request))
    return
  }

  if (url.pathname.startsWith('/assets/') || url.pathname.startsWith('/icons/')) {
    event.respondWith(cacheFirst(request))
    return
  }

  if (url.pathname === '/manifest.webmanifest') {
    event.respondWith(staleWhileRevalidate(request))
  }
})

self.addEventListener('message', (event) => {
  if (event.data && event.data.type === 'SKIP_WAITING') self.skipWaiting()
})

/**
 * Web Push：服务端在对话生成完成、但用户不在前台时推一条通知。
 *
 * iOS 的硬性限制：
 * - 只能在「添加到主屏幕」的 PWA 里收到，Safari 标签页没有推送能力；
 * - 不支持 `new Notification()`，必须用 `registration.showNotification()`；
 * - Safari 规定推送到达后**必须立刻显示通知**，否则会撤销推送权限。
 *   所以这里任何异常都要兜底成一条最简通知，不能让 push 事件静默结束。
 */
self.addEventListener('push', (event) => {
  let payload = {}
  try {
    payload = event.data ? event.data.json() : {}
  } catch {
    // 负载不是 JSON（或为空）：用默认文案，绝不静默丢弃
    payload = {}
  }
  const title = typeof payload.title === 'string' && payload.title ? payload.title : '小橘'
  const options = {
    body: typeof payload.body === 'string' ? payload.body : '回答已完成',
    icon: payload.icon || '/icons/icon-192.png',
    badge: '/icons/favicon-64.png',
    // 同一个会话用同一个 tag：连推多条只会保留最新一条，不会堆一屏
    tag: payload.tag || 'deeptalk',
    renotify: true,
    data: { url: payload.url || '/' },
  }
  event.waitUntil(
    self.registration.showNotification(title, options).catch(async () => {
      // showNotification 失败时至少尝试一次最简形式，避免 Safari 判定「收到推送但没显示」
      await self.registration.showNotification(title, { body: options.body, tag: options.tag })
    }),
  )
})

/** 点通知：已经开着就聚焦并跳转，没开就开一个新窗口。 */
self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const target = (event.notification.data && event.notification.data.url) || '/'
  event.waitUntil(
    (async () => {
      const all = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
      for (const client of all) {
        if ('focus' in client) {
          await client.focus()
          // 已经在应用里就让它跳到对应会话，而不是重新加载整页
          if ('navigate' in client) {
            try {
              await client.navigate(target)
            } catch {
              // 某些浏览器不允许 SW 导航已有窗口，忽略即可（用户已经在前台）
            }
          }
          return
        }
      }
      if (self.clients.openWindow) await self.clients.openWindow(target)
    })(),
  )
})
