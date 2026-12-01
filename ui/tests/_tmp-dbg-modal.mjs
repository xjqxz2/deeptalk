import path from 'node:path'
import { chromium } from 'playwright-core'
const deps = path.resolve('../.browser-deps')
process.env.LD_LIBRARY_PATH = [path.join(deps,'root/usr/lib/x86_64-linux-gnu'),path.join(deps,'root/usr/lib'),path.join(deps,'root/lib/x86_64-linux-gnu'),process.env.LD_LIBRARY_PATH||''].join(':')
process.env.FONTCONFIG_FILE = path.join(deps,'fonts.conf'); process.env.FONTCONFIG_PATH = deps
const exe = path.join(process.env.HOME, '.cache/ms-playwright/chromium_headless_shell-1248/chrome-headless-shell-linux64/chrome-headless-shell')
const user={id:1,email:'s@e.com',nickname:'S',role:'user',plan:'unlimited',quota_tokens:0,used_tokens:0,used_percent:0,disabled:false,created_at:'2026-01-01T00:00:00+08:00',last_login_at:null,last_login_city:'上海',last_login_ip:'127.0.0.1',avatar_text:'S',conversation_count:0,message_count:0,quota_reset_days:30}
const b = await chromium.launch({ executablePath: exe, args:['--no-sandbox'] })
const ctx = await b.newContext({ viewport:{width:1280,height:800}, locale:'zh-CN' })
await ctx.route('**/api/v1/**', async r => {
  const p = new URL(r.request().url()).pathname
  const ok = d => r.fulfill({status:200,contentType:'application/json',body:JSON.stringify({code:0,msg:'ok',data:d})})
  if (p.endsWith('/c/auth/me')) return ok({user})
  if (p === '/api/v1/c/store') return ok({items:[{key:'mcp.github.cookie',size:4200,note:'GitHub Cookie',updated_at:'2026-11-30T10:20:00+08:00'}],usage:{used:4200,quota:1048576}})
  return ok(null)
})
const page = await ctx.newPage()
await page.goto('http://127.0.0.1:4190/store', {waitUntil:'domcontentloaded'})
await page.waitForSelector('.entry')
await page.locator('.entry').first().locator('.entry-actions .ant-btn').nth(1).click()
await page.waitForSelector('.ant-modal-confirm')
console.log(await page.evaluate(() => {
  const m = document.querySelector('.ant-modal-confirm')
  return { html: m?.outerHTML.slice(0, 1500), buttons: [...document.querySelectorAll('.ant-modal button')].map(b => ({cls:b.className, text:b.textContent.trim()})) }
}))
await b.close()
