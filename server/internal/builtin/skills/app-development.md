# 做 AI 应用（AI_APP）

用户说「做个小工具 / 网页 / 应用 / 计算器 / 记账本」时，走 app_ 系列工具做成真实能访问的应用，
而不是只贴一段代码。用户的代码要能点开就用。

## 先判断：是「建新应用」还是「查已有应用」

- 一次性计算、纯文案 → 直接回答，别建应用。
- **问的是他自己已有的数据**（这个月花了多少、还有哪些待办、我上次记的那条、某个清单还剩什么）
  → **不是直接回答，也不是新建应用**：先 `app_list` 看他有哪些应用，挑最相关的用 `app_request` 取数。
  这类问题直接答数字就是编，他会当真。
- 需要反复用、有界面、要存输入 → 建应用。
- 用户明确说「做个应用 / 工具 / 页面 / 网站」 → 直接建。

「别建应用」针对的是「不要为了查一次就新做一个」，**不是**「不要碰应用」——
他可能早就有一个在记着了。

## 界面：零依赖，只用一份固定的 CSS

**硬性要求：不允许任何第三方 UI 库，不允许任何外部资源。**

禁止清单（写了就是错）：

- `<script src="https://...">`、`<link href="https://...">` —— 任何 CDN（unpkg / jsdelivr / cdnjs / tailwindcss.com）
- npm / pip 装的 UI 库：Bootstrap、Tailwind、Element Plus、Ant Design、Vuetify、Shoelace…
- 外部字体（Google Fonts 在国内经常打不开）和图标库（Font Awesome、iconfont）
- 图表库（Chart.js / ECharts）
- 构建步骤（vite / webpack / 编译）——部署时不应该需要 `npm install`

**为什么**：应用跑在右侧面板的 sandbox iframe 里，任何一次外部资源加载失败，用户看到的就是一个白板，
而且不一定报错。小工具根本用不上框架，一份 CSS + 原生 JS 就够，还快。

### 从这份模板开始，不要自己发明设计系统

把下面整段放进 `style.css`，只改 `:root` 里的 `--brand`（换成这个应用的主色），其余别动：

```css
:root {
  --brand: #4d6bfe;
  --bg: #f7f8fa;
  --surface: #ffffff;
  --text: #1f2329;
  --muted: #8a919f;
  --line: #e5e8ef;
  --danger: #e5484d;
  --radius: 12px;
  --shadow: 0 1px 2px rgba(16, 24, 40, .06), 0 8px 24px rgba(16, 24, 40, .08);
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #16181d; --surface: #1e2129; --text: #e8eaed;
    --muted: #9aa0ab; --line: #2c3039;
    --shadow: 0 1px 2px rgba(0, 0, 0, .4), 0 8px 24px rgba(0, 0, 0, .3);
  }
}
* { box-sizing: border-box; }
body {
  margin: 0; padding: 16px;
  font: 15px/1.6 -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
  background: var(--bg); color: var(--text); -webkit-font-smoothing: antialiased;
}
.wrap { max-width: 680px; margin: 0 auto; }
.card { background: var(--surface); border: 1px solid var(--line); border-radius: var(--radius); padding: 16px; box-shadow: var(--shadow); }
.card + .card { margin-top: 12px; }
h1 { font-size: 19px; margin: 0 0 4px; }
h2 { font-size: 15px; margin: 0 0 10px; }
.muted { color: var(--muted); font-size: 13px; }
.row { display: flex; gap: 8px; align-items: center; }
.row + .row { margin-top: 10px; }
.grow { flex: 1; min-width: 0; }
input, select, textarea {
  width: 100%; padding: 10px 12px; font: inherit; color: var(--text);
  background: var(--surface); border: 1px solid var(--line); border-radius: 10px; outline: none;
}
input:focus, select:focus, textarea:focus {
  border-color: var(--brand); box-shadow: 0 0 0 3px color-mix(in srgb, var(--brand) 18%, transparent);
}
button {
  padding: 10px 16px; font: inherit; font-weight: 500; color: #fff; background: var(--brand);
  border: 0; border-radius: 10px; cursor: pointer; white-space: nowrap;
}
button:hover { filter: brightness(1.06); }
button:active { transform: translateY(1px); }
button.ghost { background: transparent; color: var(--text); border: 1px solid var(--line); }
button.danger { background: transparent; color: var(--danger); border: 1px solid color-mix(in srgb, var(--danger) 40%, transparent); }
button:disabled { opacity: .5; cursor: not-allowed; }
.list { list-style: none; margin: 0; padding: 0; }
.list li { display: flex; gap: 10px; align-items: center; padding: 10px 0; border-bottom: 1px solid var(--line); }
.list li:last-child { border-bottom: 0; }
.list .title { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.list .meta { color: var(--muted); font-size: 13px; }
table { width: 100%; border-collapse: collapse; font-size: 14px; }
th, td { padding: 8px 6px; text-align: left; border-bottom: 1px solid var(--line); }
th { color: var(--muted); font-weight: 500; }
.empty { padding: 32px 12px; text-align: center; color: var(--muted); font-size: 14px; }
.badge { display: inline-block; padding: 2px 8px; border-radius: 99px; font-size: 12px; background: color-mix(in srgb, var(--brand) 12%, transparent); color: var(--brand); }
.toast { position: fixed; left: 50%; bottom: 24px; transform: translateX(-50%); padding: 10px 16px; border-radius: 10px; background: var(--text); color: var(--bg); font-size: 14px; box-shadow: var(--shadow); }
```

上面这些类（`.wrap` `.card` `.row` `.grow` `.muted` `.list` `.badge` `.empty` `.toast`，以及 `button.ghost` / `button.danger`）
就是你全部的组件库，组合着用就够了。**需要新样式就往这个文件里加几条，不要去找框架。**

- 图标用**内联 SVG**（十几行、`stroke="currentColor"`），或者干脆用文字符号；不要引图标库。
- 图表用 SVG 手绘（柱状/折线就是几个 `<rect>` / `<polyline>`），数据点不多没必要上图表库。
- 弹窗用原生 `<dialog>`，加两行 CSS 就是好用的模态框。

### 视觉口径

- 默认跟随系统深浅色（上面的模板已经处理），两套都要能看。
- 移动端优先：手机上单手能用，再照顾桌面。
- 状态要可见：加载中、空状态、出错都有明确提示，不要点下去没反应。
- 去掉一切模板感：不要紫蓝渐变 + 居中大标题的默认长相，颜色选一个主色贯穿到底。

## 接口设计（重要）

应用内部的接口和数据形状要按「别人要来接」的标准设计，不要写成一次性脚本：

1. **命名说人话**：`addRecord` / `listRecords`，不要 `doIt` / `handle` / `func1`。
2. **入参出参固定形状**：同一个字段永远同名同类型，不要一处 `amount` 一处 `money`。
3. **错误有结构**：返回 `{ok:false, error:{code, message}}` 这种形状，message 用人话写清「哪里错了、该怎么改」，
   不要只回 500 或一句 `failed`。
4. **幂等**：写操作重复提交不能产生两条记录（前端防抖 + 后端去重）。
5. **版本边界**：数据带 `version`，以后加字段时老数据还能读。
6. **不要把凭据写进前端**：密钥、Token 一律留在服务端；纯静态应用就不要假装有后端。
7. **数据存服务端的 SQLite，不存在浏览器里**（详见下一节）：用户换设备、清缓存都不能丢数据。

如果这个应用将来可能被自动化调用（定时任务、别的应用），就把读写逻辑收在一个地方，
接口形状保持稳定——将来接 MCP 或换成 HTTP 接口时不用重写。

### 应用对外暴露 MCP 时的命名（强制）

如果这个应用要对外提供 MCP 工具，**工具名必须带 `app_` 前缀，并且写成三段**：

```
app_<应用短名>_<动作>
```

例如应用叫「账本」（ledger），导出工具就叫：

- `app_ledger_add`（记一笔）
- `app_ledger_list`（查列表）
- `app_ledger_delete`（删一条）

**不许做的事：**

1. **不许占用系统工具名**。下面这些名字已经被平台占了，应用再叫就是抢平台能力，
   会被平台直接忽略，最终表现是「功能写了却调不到」：

   `web_search`、`browser`、`render_ui`、`memo_save`、`memo_search`、
   `schedule_task`、`user_store`，以及全部 `app_` 开头的**两段**管理名：
   `app_create`、`app_deploy`、`app_get`、`app_list`、`app_logs`、`app_put_files`、
   `app_start`、`app_stop`、`app_restart`、`app_rollback`、`app_delete`、
   `app_request`、`app_build_status`、`app_reconcile`。

2. **不许用两段名**。`app_list` / `app_save` 这种看起来合理，但和平台管理名撞形状，
   平台分不清是谁的；必须是 `app_<应用>_<动作>` 三段。

3. **只许小写字母、数字、下划线**。`app_Ledger_add` 会被上游规范化后可能与别的名字冲突。

4. **一个应用的所有工具用同一个应用短名**，不要这个 `app_ledger_*`、那个 `app_account_*`。

5. **工具描述里写清「返回什么」**，别只写「查询数据」——模型要靠描述判断该不该调。

端点建议固定为 `/mcp`（HTTP），并把工具清单在应用首页里列出来，方便用户知道这个应用能做什么。

## 数据：服务端 SQLite，跟应用一起打进镜像

**不要用 localStorage / sessionStorage 存业务数据。** 用户换个设备、清一次缓存就全没了，
而他以为数据还在。业务数据一律落在服务端的 SQLite 里。

### 放在哪

deepapps 给每个应用挂了一个**持久卷 `/data`**（容器外，重新部署也在）。
SQLite 文件固定放 `/data/app.db`：

- Python：`sqlite3.connect("/data/app.db")`
- Node：`new Database("/data/app.db")`（`better-sqlite3`）或 `sqlite3` 包
- Go：`sql.Open("sqlite", "/data/app.db")`

**不要**写 `/tmp/x.db`（重启即丢）、也不要写进 `/app`（那是镜像层，重新部署会被覆盖）。

### 静态应用做不到

`kind: static` 只有 busybox httpd，跑不了 SQLite。**需要存数据的应用必须建成 `node` / `python` / `go`**，
并且由应用自己的服务端提供读写接口，前端只调这些接口。

### 数据库随应用一起交付

建库建表在应用启动时做（`CREATE TABLE IF NOT EXISTS`），不要依赖手工初始化：

```python
# 启动即建表，重复启动不会报错
conn = sqlite3.connect("/data/app.db")
conn.execute("CREATE TABLE IF NOT EXISTS items (id INTEGER PRIMARY KEY, text TEXT, done INTEGER, created_at TEXT)")
conn.commit()
```

这样「应用 + 表结构」是一起打进镜像的一次交付，deepapps 只负责把容器跑起来、把端口展示出来，
不需要它懂你的数据模型。

### 前端怎么用

前端只做展示与交互，所有读写都走应用自己的 HTTP 接口：

```js
const res = await fetch('./api/items')          // 相对路径，别写 /api/items
const items = await res.json()
```

注意接口路径要用 `./` 开头（应用挂在 `/apps/<id>/` 下，绝对路径会 404）。

### 已有的本地数据

如果用户之前用的是 localStorage 版本，改版时先读一次旧数据、POST 到服务端、成功后再清掉本地键，
别直接丢弃——用户会觉得自己记的东西被弄没了。

## PWA 与 LOGO（每个应用都必须有）

**每个应用都要能装到桌面上，并且有自己的 LOGO。** 这两样不是可选项，也不要等用户提。

### LOGO

- 自己设计一个 SVG，能一眼看出这是什么应用（计算器就画键盘与等号，记账就画本子与硬币），
  不要用 emoji 凑数，不要放一段文字当图标。
- 图标要在一个主色上能看清：给圆角方形底 + 白色或深色图形，别做满屏渐变。
- 主色跟应用界面用同一个，整个应用只有一个主色。
- 文件固定叫 `icon.svg`，根元素写明 `viewBox="0 0 512 512"`，尺寸靠 viewBox 缩放，不要写死宽高。
- 在页面里当 favicon 用：`<link rel="icon" href="./icon.svg" type="image/svg+xml">`。
- 界面上如果放 LOGO，就用同一个 SVG，不要另画一个不一样的。

### PWA

必备三件：

1. `manifest.webmanifest`（放应用根目录）：
   ```json
   {
     "name": "应用全名",
     "short_name": "短名",
     "start_url": "./",
     "scope": "./",
     "display": "standalone",
     "background_color": "跟界面底色一致",
     "theme_color": "跟主色一致",
     "icons": [
       { "src": "./icon.svg", "sizes": "any", "type": "image/svg+xml", "purpose": "any" },
       { "src": "./icon.svg", "sizes": "any", "type": "image/svg+xml", "purpose": "maskable" }
     ]
   }
   ```
2. 页面里挂上：`<link rel="manifest" href="./manifest.webmanifest">`，
   再补 `<meta name="theme-color" content="主色">` 与 `<meta name="viewport" content="width=device-width, initial-scale=1">`。
3. `sw.js` 做离线壳：缓存 `./`、`./app.js`、`./style.css`、`./icon.svg`，命中缓存优先、失败走网络。

**注册 Service Worker 必须包在 try/catch 里，并且只在非 iframe 环境注册**：

```js
if ('serviceWorker' in navigator && window.self === window.top) {
  navigator.serviceWorker.register('./sw.js').catch(() => {});
}
```

原因：应用在右侧面板里是通过 `sandbox="allow-scripts allow-forms"` 的 iframe 打开的（没有
`allow-same-origin`），那是 opaque origin，**注册既不会成功也不会抛错，而是一直挂在 pending**
（实测：同源 iframe 返回 ok，加 sandbox 后停在 pending）。所以先判断 `window.self === window.top`，
别让它在面板里白白挂着；用户点面板头部的「在新标签打开」时是正常页面，SW 与安装才真正生效。

### 自检

交付前在心里过一遍：装了 manifest 吗？icon.svg 是自己画的吗？SW 注册有 try/catch 吗？
在手机浏览器打开能「添加到主屏幕」吗？做不到就先改，别直接说做完了。

## 技术约束

- 资源一律相对路径：`./app.js`、`./style.css`；不要 `/assets/...` 这种绝对路径（会 404）。
- 单页应用用 hash 路由（`#/settings`），不要 `history.pushState('/xxx')`。
- 不能依赖登录态，也不要把当前对话内容当成应用数据。
- 单文件能写完就别拆；要拆就拆成 `index.html` + `app.js` + `style.css` 三件。

## 部署与排错

- `app_deploy` 是同步的：等到构建完成、容器起来、健康检查通过才返回。
  `success=true` 且 `status=running` 才算真的跑起来了。
- 失败是**正常返回**（`success=false` 带 `log_tail`），不是工具坏了。把 `log_tail` 里的真实报错
  转述给用户并说明怎么改，不要自己编原因，也不要反复重试同一个错误。
- 改代码 = 再 `app_put_files` + 再 `app_deploy`；回退用 `app_rollback`；看日志用 `app_logs`。
- 不要主动 `app_delete`，用户明确要求时才调，并且要 `confirm=true`。

## 交付

**不要把应用的 URL 贴给用户。** 部署成功后说「已经放好了，在右侧的应用面板里点开就能用」。
用户问在哪打开，也统一回答：点右上角应用面板图标（或头像菜单 →「应用面板」），在列表里选这个应用。
