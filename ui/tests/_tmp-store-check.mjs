// 临时校验脚本：存储管理页（/store）的渲染、交互与适配；验证完即删除，不进仓库。
import path from 'node:path'
import { chromium } from 'playwright-core'

const deps = path.resolve('../.browser-deps')
process.env.LD_LIBRARY_PATH = [
  path.join(deps, 'root/usr/lib/x86_64-linux-gnu'),
  path.join(deps, 'root/usr/lib'),
  path.join(deps, 'root/lib/x86_64-linux-gnu'),
  process.env.LD_LIBRARY_PATH || '',
].join(':')
process.env.FONTCONFIG_FILE = path.join(deps, 'fonts.conf')
process.env.FONTCONFIG_PATH = deps

const base = process.env.BASE_URL || 'http://127.0.0.1:4190'
const exe = process.env.PW_CHROMIUM || path.join(process.env.HOME || '', '.cache/ms-playwright/chromium_headless_shell-1248/chrome-headless-shell-linux64/chrome-headless-shell')

const user = {
  id: 1, email: 'store@example.com', nickname: 'Store', role: 'user', plan: 'unlimited',
  quota_tokens: 0, used_tokens: 0, used_percent: 0, disabled: false,
  created_at: '2026-01-01T00:00:00+08:00', last_login_at: null, last_login_city: '上海',
  last_login_ip: '127.0.0.1', avatar_text: 'S', conversation_count: 0, message_count: 0, quota_reset_days: 30,
}
const conv = { id: 5, public_id: 'm5', title: '存储测试', model_id: 1, updated_at: '2026-11-20T10:00:00+08:00', message_count: 0 }

const LONG_KEY = 'mcp.very-long-key-name.with-a-really-long-suffix-and-more-characters.to-test-wrapping'
const entries = [
  { key: 'mcp.github.cookie', size: 4200, note: 'GitHub MCP 的会话 Cookie', updated_at: '2026-11-30T10:20:00+08:00' },
  { key: 'token.jira', size: 8400, note: '', updated_at: '2026-11-29T09:00:00+08:00' },
  { key: LONG_KEY, size: 98, note: '超长键名，验证不会撑出横向滚动', updated_at: '2026-11-28T08:00:00+08:00' },
]
const used = entries.reduce((s, e) => s + e.size, 0)
const quota = 1048576
const SECRET = 'ghu_1a2b3c4d5e6f7g8h9i0j-' + 'x'.repeat(140)
const values = {
  'mcp.github.cookie': SECRET,
  'token.jira': 'jira_pat_9f8e7d6c5b4a',
  [LONG_KEY]: 'tiny',
}

const deleted = []
const results = []
const check = (name, ok, extra) => {
  results.push({ name, ok: Boolean(ok), extra })
  if (!ok) throw new Error(`断言失败：${name} ${extra ?? ''}`)
}

const browser = await chromium.launch({ executablePath: exe, args: ['--no-sandbox'] })

async function makeContext(opts) {
  const ctx = await browser.newContext({ locale: 'zh-CN', ...opts })
  await ctx.route('**/api/v1/**', async (r) => {
    const url = new URL(r.request().url())
    const p = url.pathname
    const method = r.request().method()
    const ok = (d) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ code: 0, msg: 'ok', data: d }) })
    if (p.endsWith('/c/auth/me')) return ok({ user })
    if (p.endsWith('/c/usage')) return ok({ used_tokens: 0, quota_tokens: 0, used_percent: 0, reset_days: 30, plan: 'unlimited' })
    if (p.endsWith('/c/models')) return ok({ items: [{ id: 1, model_id: 'x', display_name: 'DeepSeek-V4', description: '', provider_name: 'D', context_window: 128000, is_default: true }] })
    if (p.includes('/c/conversations')) return ok({ items: [conv] })
    if (p === '/api/v1/c/store') return ok({ items: entries, usage: { used, quota } })
    if (p.startsWith('/api/v1/c/store/')) {
      const key = decodeURIComponent(p.slice('/api/v1/c/store/'.length))
      if (method === 'DELETE') {
        deleted.push(key)
        return ok(null)
      }
      return ok({ key, value: values[key] ?? '', note: '' })
    }
    return ok(null)
  })
  return ctx
}

// ---------- 桌面 1280 ----------
const ctx = await makeContext({ viewport: { width: 1280, height: 800 } })
const page = await ctx.newPage()
const pageErrors = []
page.on('pageerror', (e) => pageErrors.push(String(e)))
await page.goto(`${base}/store`, { waitUntil: 'domcontentloaded' })
await page.waitForSelector('.store-page', { timeout: 90000 })
await page.waitForSelector('.entry', { timeout: 30000 })

const title = (await page.textContent('.chat-topbar .title'))?.trim()
check('顶栏标题为「存储管理」', title === '存储管理', title)

const norm = (t) => (t || '').replace(/\s+/g, ' ').replace(/\s*\/\s*/g, ' / ').trim()
const usageValue = norm(await page.textContent('.store-usage-value'))
check('用量显示 12.4 KB / 1 MB', usageValue === '12.4 KB / 1 MB', usageValue)
const percentText = (await page.textContent('.store-usage-percent'))?.trim()
check('百分比显示 1%', percentText === '1%', percentText)
check('渲染 3 条记录', (await page.locator('.entry').count()) === 3)
check('空备注显示「无备注」', (await page.locator('.entry').nth(1).locator('.entry-note').textContent())?.trim() === '无备注')
const keyFont = await page.locator('.entry-key').first().evaluate((el) => getComputedStyle(el).fontFamily)
check('键名使用等宽字体', /mono|Menlo|Consolas/i.test(keyFont), keyFont)

// 桌面溢出检查
let metrics = await page.evaluate(() => ({ sw: document.documentElement.scrollWidth, iw: window.innerWidth }))
check('1280 无横向溢出', metrics.sw <= metrics.iw, JSON.stringify(metrics))

// 查看 → 默认遮住
await page.locator('.entry').first().locator('.entry-actions .ant-btn').first().click()
await page.waitForSelector('.value-panel .value-body')
let body = (await page.textContent('.value-panel .value-body'))?.trim()
check('默认遮住显示点阵', body === '••••••••', body)
const inner = await page.textContent('.store-page')
check('遮住时 DOM 里没有明文', !inner.includes(SECRET))
check('展开后按钮变「收起」', (await page.locator('.entry').first().locator('.entry-actions .ant-btn').first().textContent())?.includes('收起'))
await page.screenshot({ path: '/tmp/store-1280-masked.png' })

// 显示 → 原文
await page.locator('.value-panel .link-btn').click()
body = (await page.textContent('.value-panel .value-body'))?.trim()
check('点「显示」后看到原文', body === SECRET, body.slice(0, 20))
const wrap = await page.locator('.value-panel .value-body').evaluate((el) => {
  const s = getComputedStyle(el)
  return { wb: s.wordBreak, ws: s.whiteSpace, ff: s.fontFamily }
})
check('值使用等宽 + 任意断行', /break-all/.test(wrap.wb) && /mono|Menlo|Consolas/i.test(wrap.ff), JSON.stringify(wrap))
metrics = await page.evaluate(() => ({ sw: document.documentElement.scrollWidth, iw: window.innerWidth }))
check('长值展开后仍无横向溢出', metrics.sw <= metrics.iw, JSON.stringify(metrics))
await page.screenshot({ path: '/tmp/store-1280-revealed.png' })

// 隐藏 → 再遮住
await page.locator('.value-panel .link-btn').click()
body = (await page.textContent('.value-panel .value-body'))?.trim()
check('点「隐藏」后重新遮住', body === '••••••••', body)

// 切到另一行，默认仍是遮住的
await page.locator('.entry').nth(1).locator('.entry-actions .ant-btn').first().click()
await page.waitForFunction(() => {
  const keys = [...document.querySelectorAll('.entry')]
  const second = keys[1]
  return Boolean(second?.querySelector('.value-panel .value-body'))
})
body = (await page.textContent('.entry:nth-child(2) .value-panel .value-body'))?.trim()
check('切换行后默认遮住（状态不复用）', body === '••••••••', body)
check('同时只展开一行', (await page.locator('.value-panel').count()) === 1)

// 删除：先取消
await page.locator('.entry').first().locator('.entry-actions .ant-btn').nth(1).click()
await page.waitForSelector('.ant-modal-confirm', { timeout: 10000 })
await page.locator('.ant-modal-confirm-btns button').first().click()
await page.waitForTimeout(400)
check('点取消不删除', deleted.length === 0 && (await page.locator('.entry').count()) === 3, `deleted=${deleted.length}`)
check('取消后弹窗关闭', (await page.locator('.ant-modal-confirm').count()) === 0)

// 删除：确认
await page.locator('.entry').first().locator('.entry-actions .ant-btn').nth(1).click()
await page.waitForSelector('.ant-modal-confirm')
await page.locator('.ant-modal-confirm-btns button.ant-btn-dangerous').click()
await page.waitForFunction(() => document.querySelectorAll('.entry').length === 2, null, { timeout: 10000 })
check('确认后删除该行', deleted.length === 1 && deleted[0] === 'mcp.github.cookie', JSON.stringify(deleted))
const usageAfter = norm(await page.textContent('.store-usage-value'))
check('删除后用量同步减少到 8.3 KB', usageAfter === '8.3 KB / 1 MB', usageAfter)
await page.screenshot({ path: '/tmp/store-1280-after-delete.png' })

// 刷新按钮
await page.locator('.page-head .ant-btn').click()
await page.waitForTimeout(600)
check('刷新后恢复 3 条', (await page.locator('.entry').count()) === 3)

// ---------- 移动端 375 ----------
await page.setViewportSize({ width: 375, height: 812 })
await page.waitForTimeout(400)
metrics = await page.evaluate(() => ({ sw: document.documentElement.scrollWidth, iw: window.innerWidth, bw: document.body.scrollWidth }))
check('375 无横向溢出', metrics.sw <= metrics.iw && metrics.bw <= metrics.iw, JSON.stringify(metrics))
await page.locator('.entry').first().locator('.entry-actions .ant-btn').first().click()
await page.waitForSelector('.value-panel .value-body')
await page.locator('.value-panel .link-btn').click()
metrics = await page.evaluate(() => ({ sw: document.documentElement.scrollWidth, iw: window.innerWidth }))
check('375 展开长值后无横向溢出', metrics.sw <= metrics.iw, JSON.stringify(metrics))
const actionsBox = await page.locator('.entry').first().locator('.entry-actions').boundingBox()
check('375 操作按钮独占一行且不超出', actionsBox && actionsBox.width <= 375 - 20, JSON.stringify(actionsBox))
await page.screenshot({ path: '/tmp/store-375.png', fullPage: true })

// ---------- 深色 375 ----------
const darkCtx = await makeContext({ viewport: { width: 375, height: 812 }, colorScheme: 'dark' })
const darkPage = await darkCtx.newPage()
await darkPage.goto(`${base}/store`, { waitUntil: 'domcontentloaded' })
await darkPage.waitForSelector('.entry', { timeout: 90000 })
const colors = await darkPage.evaluate(() => {
  const pageEl = document.querySelector('.store-page')
  const keyEl = document.querySelector('.entry-key')
  const noteEl = document.querySelector('.entry')
  const cs = (el) => (el ? getComputedStyle(el) : null)
  return {
    pageBg: cs(pageEl)?.backgroundColor,
    keyColor: cs(keyEl)?.color,
    entryBg: cs(noteEl)?.backgroundColor,
    entryBorder: cs(noteEl)?.borderColor,
  }
})
const lum = (rgb) => {
  const m = /rgba?\((\d+), (\d+), (\d+)/.exec(rgb || '')
  if (!m) return NaN
  const [r, g, b] = [m[1], m[2], m[3]].map((v) => {
    const c = Number(v) / 255
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}
check('深色下页面背景为深色', lum(colors.pageBg) < 0.1, JSON.stringify(colors))
check('深色下键名文字为浅色', lum(colors.keyColor) > 0.4, JSON.stringify(colors))
await darkPage.screenshot({ path: '/tmp/store-dark-375.png', fullPage: true })

// ---------- 空状态 ----------
const emptyCtx = await browser.newContext({ viewport: { width: 1280, height: 800 }, locale: 'zh-CN' })
await emptyCtx.route('**/api/v1/**', async (r) => {
  const p = new URL(r.request().url()).pathname
  const ok = (d) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ code: 0, msg: 'ok', data: d }) })
  if (p.endsWith('/c/auth/me')) return ok({ user })
  if (p === '/api/v1/c/store') return ok({ items: [], usage: { used: 0, quota: 1048576 } })
  return ok(null)
})
const emptyPage = await emptyCtx.newPage()
await emptyPage.goto(`${base}/store`, { waitUntil: 'domcontentloaded' })
await emptyPage.waitForSelector('.state-card', { timeout: 90000 })
const emptyText = norm(await emptyPage.textContent('.state-card'))
check('空状态文案正确', emptyText.includes('还没有存储内容') && emptyText.includes('在对话里让小橘记住'), emptyText)
const emptyUsage = norm(await emptyPage.textContent('.store-usage-value'))
check('空状态用量显示 0 B / 1 MB', emptyUsage === '0 B / 1 MB', emptyUsage)
await emptyPage.screenshot({ path: '/tmp/store-empty.png' })

check('无未捕获页面错误', pageErrors.length === 0, pageErrors.join(' | '))

console.log(JSON.stringify({ results, pageErrors, colors }, null, 2))
await browser.close()
