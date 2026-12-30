# AGENTS.md — 小橘（DeepTalk）

> **给 AI 代理和人类贡献者：动手前先读完本文件。**
> 本文件是项目的唯一事实来源（single source of truth）。任何改变**架构、流程、命令、约定、已知坑**的提交，**必须在同一提交内更新本文件**。
> 不要新建第二份说明文档来替代它；补充细节请链接到 `docs/`，并把入口写进第 11 节。

---

## 1. 项目是什么

「小橘」是一个带联网检索与思考链的个人 AI 对话工作台（内部代号 DeepTalk）。一个 Go 二进制同时提供 API、PWA、管理后台与小程序下载。

| 端 | 说明 |
| --- | --- |
| C 端 PWA | `ui/c`，移动优先，可安装，深色跟随系统 |
| B 端管理后台 | `ui/b`，挂在 `/admin/`，Ant Design Vue |
| 小程序 / APP | `ui/uniclient`（uni-app + `.nvue`），微信小程序与 H5 预览共用一套逻辑 |
| 后端 | `server`，Go 1.26 + Gin + GORM + SQLite |

核心能力：流式对话、思考链（始终开启）、联网检索（三种来源）、生成中插话、A2UI 卡片、图片附件、套餐与计费、会话分享、记忆（memo，手记）+ 长期记忆（memory，自动提炼）。

---

## 2. 技术栈

- **后端**：Go 1.26 / Gin / GORM / SQLite（WAL + busy_timeout）/ `log/slog` / `go:embed` 内嵌前端产物
- **前端**：Vue 3 + TypeScript + Vite + Pinia；C 端 PWA（Workbox），B 端 Ant Design Vue
- **共享包**：`@deeptalk/shared`（类型、请求封装、签名、主题令牌）
- **小程序**：uni-app（`.nvue` 编译为 WXSS/WXML）+ Vant（仅 H5 层）
- **镜像**：多阶段 Docker（Node 构建 UI → Go 编译 → Alpine + Obscura 运行时）

---

## 3. 目录结构

```text
server/
  apis/
    c/          C 端控制器（含 SSE 流与 WS）
    b/          管理后台控制器
    middleware/ 鉴权、签名、审计、限流
    requests/   入参 DTO（按业务域分文件）
    responses/  出参 DTO + 统一信封（按业务域分文件）
  bootstrap/    依赖装配：config、database、http、service 生命周期
  internal/
    chat/       会话、消息、流式生成、工具调用、上下文压缩
    speech/     语音输入：DeepSeek ASR 校验、代调与错误归类
    provider/   厂商与模型、三种上游协议适配、加解密
    search/     自建检索、DeepSeek 检索、抓页、MCP/Obscura
    billing/    用量与三段计价
    sshmcp/     只做 SSH 的 MCP server（`deeptalk ssh-mcp` 子命令）
    user/ setting/ audit/ attachment/ memo/ wechat/ security/ logging/ seed/ mcp/ compliance/
  web/          内嵌前端产物（dist/c、dist/b；仓库内是占位文件）
  configs/      app.yaml（默认配置）、secret.local.yaml（本地密钥，勿提交）
ui/
  c/            PWA
  b/            管理后台
  shared/       共享类型与请求层
  uniclient/    小程序 / APP / H5
docs/           DEPLOY.md、design/、requirements/、qa/（含 ux 截图与 regress 回归证据）
scripts/        deploy.sh 等
Dockerfile      ui 构建 → Go 编译 → 运行层
```

---

## 4. 本地开发

```bash
# 后端（默认 0.0.0.0:9821）
cd server && make dev

# C 端 PWA（:5173，代理到 9821）
cd ui && pnpm dev:c

# 管理后台（:5174，路径 /admin/）
cd ui && pnpm dev:b

# 小程序（微信开发者工具导入 dist/dev/mp-weixin）
cd ui/uniclient && pnpm dev:mp-weixin

# 小程序 H5 预览
cd ui/uniclient && pnpm build:h5 && pnpm preview:h5
```

- 配置：`server/configs/app.yaml` + `server/configs/secret.local.yaml`；生产用 `DEEPTALK_*` 环境变量覆盖。
- Go 缓存目录统一在仓库上一级（`.gocache` / `.gomodcache` / `.gopath`），Makefile 已设置，不要改用全局缓存。
- 本地数据库与日志在 `server/data/`（SQL 日志按天滚动到 `data/logs/`，保留 7 天）。

---

## 5. 构建、测试与检查

```bash
cd server && make test      # go test ./...
cd server && make vet       # go vet ./...
cd server && make fmt       # gofmt -w .

cd ui && pnpm typecheck     # vue-tsc，C/B 两端
cd ui && pnpm build         # 两端产物，内嵌前需要
cd server && make ui        # 构建前端并拷进 server/web/dist
```

- 后端单测与控制器测试在 `server/internal/**/**_test.go`、`server/apis/router_test.go`。改动路由或鉴权务必跑 `go test ./apis/...`（重复注册路由会 panic）。
- 前端回归用 Playwright（`ui/` 下运行，依赖 `.browser-deps` 与 `~/.cache/ms-playwright/chromium_headless_shell-1248`）：

```js
const deps = path.resolve('../.browser-deps')
process.env.LD_LIBRARY_PATH = [path.join(deps,'root/usr/lib/x86_64-linux-gnu'), path.join(deps,'root/usr/lib'),
  path.join(deps,'root/lib/x86_64-linux-gnu'), process.env.LD_LIBRARY_PATH || ''].join(':')
process.env.FONTCONFIG_FILE = path.join(deps,'fonts.conf'); process.env.FONTCONFIG_PATH = deps
```

- 回归证据统一放 `docs/qa/regress/<范围>/`，文件名用 `BUG代码-结论.png`。

---

## 6. 发布流程

```text
push main / 打 v* tag → GitHub Actions（.github/workflows/docker.yml）
                     → ghcr.nju.edu.cn/xjqxz2/deeptalk
                     → 打 v* tag 即自动执行 scripts/deploy.sh（不再有额外开关）
                     → curl http://127.0.0.1:9821/healthz
```

两种部署形态（详见 `docs/GETTING-STARTED.md` 第 6 节）：

| 文件 | 用途 | 数据 |
| --- | --- | --- |
| `docker-compose.yml` | 目标机本地构建镜像，适合内网/离线 | docker 卷 `deeptalk-data` |
| `docker-compose.prod.yml` | 只拉 GHCR 镜像，配合 `scripts/deploy.sh` | 宿主机目录 `${DEEPTALK_DATA_DIR}` |

`deploy.sh` 会先停容器备份数据（SQLite 的 db/wal/shm 一起），健康检查失败自动回滚到上一个 tag，并只清理本仓库的旧镜像（保留 3 个）。

- 生产目录 `/srv/deeptalk`；数据库 `/srv/deeptalk/data/deeptalk.db`；环境变量在 `/srv/deeptalk/.env`。
- 生产保留最近 3 个镜像（`KEEP_IMAGES=3`），旧镜像自动清理。
- 生产是**只读发布目标**：先在本地/CI 验证，再部署；**永远不要 reset 生产数据库**，`DEEPTALK_SECRET` 不得更换（换了等于作废所有厂商密钥与签名）。
- 拉镜像偶发 500，重试即可；部署后必须确认 `healthz` 返回 `{"code":0,...,"status":"ok"}`。
- 小程序包：`ui/uniclient` 构建后打包上传 `/srv/deeptalk/artifacts/deeptalk-mp-weixin.zip`。

---

## 7. 架构要点（改代码前必读）

### 7.0 配置的唯一真相

- **配置文件只有 `server/configs/app.yaml`**（可选 `app-{env}.yaml` / `secret.local.yaml` 覆盖），`DEEPTALK_*` 环境变量只做覆盖层。
- **后台能配的绝不写进配置文件**：厂商与模型（含 API Key）、输出预算、生成超时、注册开关、检索来源、套餐全部存数据库，在管理后台改。`upstream.max_output_tokens` / `first_byte_timeout_sec` / `deepseek_api_key` 已删除，不要再加回来。
- **管理员账号由迁移写入**：`user.Migrate` 里 `ensureInitialAdmin` 只在 `users` 表**完全为空**时插入 `admin/123456`，有数据就一行都不动。注册与微信首登都**不能**产出管理员，管理员只能在后台授予。
- **角色调整**：`PATCH /b/users/:id/role`，禁止取消自己、禁止取消最后一个管理员；`Auth` 每次请求实时查库，改角色立即生效。

### 7.1 请求链路

`Gin 路由（/api/v1/c|b）→ 中间件（鉴权 → 签名 → 审计）→ 控制器 → internal 服务 → GORM`。
响应统一信封 `{code,msg,data}`；错误走 `responses.Fail/FromError`，不要直接写 HTTP 状态码。

### 7.2 流式回答（SSE，带断线续传）

- 入口 `POST /api/v1/c/conversations/:id/stream`，事件：`meta / delta / reasoning / reasoning_reset / tool_call / tool_result / sources / notice / usage / done / error / ping`。
- **生成与 HTTP 连接解耦**：`apis/c/stream_hub.go` 为每个「用户+会话」维护一个 `streamRun`，事件带 `id: <seq>` 写入缓冲，后台 goroutine 继续生成。
- 断线后客户端带 `{resume:true, last_seq:N}` 重新 POST，服务端补发 N 之后的事件再实时推送；回答结束后缓冲保留 2 分钟。
- **没有监听者也不取消**：跑完照常落库，用户下次进入会话能看到完整回答。生成中每 ~2 秒把已产出内容写回数据库。
- 停止必须显式调用 `POST /c/conversations/:id/stop`（断连接已经停不掉生成）；`GET /c/conversations/:id/stream-state` 返回是否有后台生成。
- 进程启动时会把遗留的 `streaming` 消息收尾为 `stopped`（重启后没有对应后台任务）。

### 7.2.1 并发与锁

- **进程内共享状态才用锁**：`streamHub`、`busySet`、`interjection`、`search` 的 MCP 熔断、`security` 的签名缓存、`logging` 的按天文件、`mcp` 客户端、`wechat` manager、`sshmcp` 的密钥与会话表，都是 `sync.Mutex` / `RWMutex` / `atomic` / `sync.Map`。
- **跨请求的持久状态用 DB 事务，不用进程锁**：事务在 Service 里开，内部语句走 `dal*(ctx, tx, ...)`。进程锁在多副本部署下无效，不能拿来做正确性保证。
- **同一会话同时只允许一轮生成**，两道闸：控制器在 `hub.start` **之前**检查 `run.active()`，命中直接回 `409 / code 1005`（不能先 start，否则会把正在输出的那轮 finish 掉，客户端只收到空响应）；`chat.Service.busy.tryAdd` 作为第二道防线覆盖 WS 路径。断线续传走 `stream_hub.attach`，不受影响。
- **额度是软限制**：`billing.Check` 与 `Record` 之间不是原子事务，并发请求可能小幅超发，属预期行为。

### 7.2.2 地理位置（IP 定位）

- **只做城市级 IP 定位**，不采集浏览器精确坐标（评估后放弃，隐私与实现成本都不划算）。
- 客户端 IP 必须经过 Nginx 透传：`proxy_set_header X-Real-IP $remote_addr;` 与 `X-Forwarded-For $proxy_add_x_forwarded_for;`。
- Gin 只信任本机与私有网段代理（`SetTrustedProxies` 白名单），因此 `c.ClientIP()` 取到的是真实公网 IP，而外网直连伪造的头会被忽略。**不要改回 `SetTrustedProxies(nil)`**，那样所有 IP 都会变成 Docker 网关。
- 统一入口 `middleware.ClientIP(c)`，控制器不要自己读头。
- 定位实现在 `internal/geo`：**内嵌 ip2region 离线库**（`ip2region_v4.xdb`，约 11MB，`go:embed`），内存模式查询微秒级；**不再调用任何 HTTP 定位接口**（ipinfo 对中国移动 IP 判错、ipapi 会限流）。私网/查询失败走兜底（`app.location` / `app.timezone`）。
- 选 ip2region 而不是境外免费库的原因：实测同一批国内 IP，ipinfo 把宁波判成杭州、ipapi 直接限流；ip2region 对 `60.179.52.21` 判出「中国 浙江省 宁波市 电信」，还附带运营商字段，且完全离线。
- **不再支持手动填写位置**（原「账号设置 → 所在位置」已删除）：位置一律由 IP 判定。
- 用途：① 对话每轮注入「当前时间 + 当前位置」（`runtimeContext`）；② 登录写入 `last_login_city`。
- 移动网络 IP 仍可能被运营商登记在外地市（实测 `183.249.68.46` 的库记录就是温州），所以注入文本仍标注「按 IP 粗定位，运营商 IP 可能登记在外地市」。配置只有 `geo.enabled`，**没有 HTTP 端点、没有 `DEEPTALK_GEO_*` 覆盖项**。

### 7.2.3 会话有效期（滑动续期）

- 语义是**滑动窗口**：7 天没活动就失效；期间只要用过一次，就从那次活动重新算 7 天。
- 实现在 `user.Service.Authenticate` → `renewSession`：**剩余有效期不足 TTL 一半**才写库续期，避免每个请求都 UPDATE；续期成功时 `Auth` 中间件会重发 Cookie（`SetSessionCookie`），否则浏览器 Cookie 会先到期。
- 续期只延长 `expires_at`，不碰 `revoked_at` / `disabled`：被撤销的会话、被限制的账号不会因为续期复活。
- 调整时长只改 `auth.session_ttl_hours`（默认 168）或 `DEEPTALK_SESSION_TTL_HOURS`。

### 7.2.4 会话批量删除

`POST /api/v1/c/conversations/batch-delete`（body `{ids:[…]}`，上限 200）。服务端只删属于当前用户的会话，返回 `{deleted, ids}`；前端侧栏「管理」进入勾选模式，底部删除条二次确认后一次删完，被删的当前会话会清空右侧。

### 7.2.5 个人 MCP 与 Skill（用户自带能力）

- 目录 `internal/personal`：`personal_mcp_servers` / `personal_skills` 两张表，全部按 `user_id` 隔离，**读写都强制带 user_id**，越权一律返回 1004。
- **只支持 HTTP 传输**（`http` = Streamable HTTP，`sse` = 旧版）。**不提供 stdio**：那等于在服务进程里执行用户提交的命令。端点做 SSRF 校验：只允许 http/https（生产强制 https），DNS 解析后拒绝回环与私网地址。
- 会话按服务器缓存复用（`pool`），配置变更/关闭/删除时 `dropConnection` 丢弃，避免连着旧配置。
- 对话集成：`availableTools` 合并「内置 + SSH MCP + 用户自己的 MCP」，工具名冲突时保留先出现的；`skillPrompt` 把技能正文拼进 system prompt，总长上限 20000 字符。
- **技能分两层**：`internal/builtin`（`go:embed` 的 `skills/*.md`）是**产品口径，所有用户都生效**，用户看不到也改不了；`internal/personal` 是用户自己上传的技能。拼提示词时**内置在前**，避免被用户技能挤掉预算。新增产品级约定（例如「写应用要怎么设计接口」）放到内置层，不要让每个用户自己传一遍。
- **AI 应用的数据存服务端 SQLite，不存浏览器**：deepapps 给每个应用挂了持久卷 `/data`（宿主机 `dta-<appid>` 卷，重新部署不丢，已实测），技能要求 SQLite 固定放 `/data/app.db`。`kind: static` 只有 busybox httpd，**需要存数据的应用必须用 node/python/go**。应用 + 建表语句一起打进镜像交付，deepapps 只负责跑容器。
- **AI 应用禁止任何第三方 UI 库与外部资源**（写在内置技能里，有测试守着）：不引 CDN（unpkg/jsdelivr/cdnjs）、不装 Bootstrap/Tailwind/Element/Antd、不引 Google Fonts 与图标库、不引图表库、不加构建步骤。技能里给了**一份可直接复制的 CSS 模板**（设计令牌 + `.card/.row/.list/.badge/.empty/.toast` 等），图标用内联 SVG，图表用 SVG 手绘，弹窗用原生 `<dialog>`。理由：应用跑在 sandbox iframe 里，外部资源任何一次失败就是**白板且不报错**；小工具用不上框架。
- **每个 AI 应用都要带 PWA 与自己的 LOGO**（写在内置技能里）：`manifest.webmanifest`、自绘的 `icon.svg`、离线 `sw.js`。SW 注册必须 `try/catch` 且只在 `window.self === window.top` 时进行——面板 iframe 是 `sandbox="allow-scripts allow-forms"`（无 `allow-same-origin`），opaque origin 下注册**既不成功也不报错，会一直挂 pending**（实测），只有「在新标签打开」才是正常页面。
- 内置技能正文里的一级标题只用于取 `Name`，解析时会从 `Content` 里去掉，否则渲染成「#### 标题」紧跟「# 标题」的重复。
- 配额：免费版 MCP 5 个 / Skill 10 个，其余套餐不限（`-1` 表示不限）。Skill 上传 .zip ≤2MB，取 `SKILL.md`（或任一 .md），front matter 的 `description` 作为描述。
- **前端入口**：`PersonalPage.vue` 一个组件、两条路由——`/personal/mcp`（MCP 管理）与 `/personal/skills`（Skill 管理），`/personal` 重定向到 MCP。菜单里是**两个独立项**（顶栏头像菜单与侧栏用户卡片各一处），点谁就直达对应 Tab；切 Tab 时用 `router.replace` 同步地址栏，刷新与分享链接保持状态。
- 请求头**不回填**（`has_headers` 只给布尔）：里面通常是 API Key，编辑时留空表示不改，传 `{}` 才是清空。
- **坑**：`Enabled bool` 字段不能带 `gorm:"default:true"`——GORM 会把零值 `false` 当「未设置」而写成默认值，导致关闭状态存不进去。改成 `not null` + 代码显式赋值，并用 `Select("*")` 创建。

### 7.2.6 侧栏手势（悬停 + 滑动）

- **桌面端**：侧栏收起后是 64px 窄条；鼠标移到窄条上临时展开完整菜单，移开自动收起（`hoverExpanded` + 180ms 离开延迟防抖）。悬停**只影响显示，不改 `app.sidebarCollapsed`**；展开时为 `position: absolute` 浮层，不挤动正文；移动端不参与。
- **移动端**：从左边缘（`EDGE_ZONE`=28px）向右滑拉出抽屉，在抽屉上向左滑收起；拖动过程跟随手指（临时 inner style，结束后清空交给 CSS 过渡）。判定：位移 ≥ 侧栏宽度的 35%，或速度 >0.5px/ms 且位移 >24px 才算完成；纵向意图更强（`|dy| > |dx|*1.2`）时直接放弃，不影响页面滚动。
- **坑**：速度必须用**实际拖动距离**算，不能用 `transform` 的绝对值——关闭态基线是 `-width`，用 transform 会把 280px 基数组当成速度，14px 的轻滑被误判成快速划动而误开抽屉。
- 注意：`sidebarCollapsed` 不持久化，且 `syncViewport` 会在宽度 >1024 时强制展开——刷新后默认展开属既有行为。

### 7.2.7 A2UI 界面（render_ui）

- `render_ui` 工具描述里的 **Button action 示例必须与规范一致**：`{"action":{"event":{"name":"confirm","context":{...}}}}` 或 `{"action":{"functionCall":{"@call":"openUrl","args":{...}}}}`。**不能写 `{"action":{"name":"..."}}`**——模型会照着示例生成，被 A2UI 校验器拒绝（历史 bug：示例写错导致所有按钮界面渲染失败）。
- 前端 `A2uiRenderer.vue` 渲染前会归一化：把旧形状 `action.name` 自动包成 `action.event`，救回已入库的历史消息。
- **时长一律用 `utils/duration.ts` 的 `humanizeSeconds/humanizeMs`**：秒 / 分秒 / 小时分秒 / 天小时分秒，最多露三级。长时间生成会出现几千秒，直接念「已思考 20836 秒」没人读得懂（用户反馈过）。
- 渲染失败**不要把校验器原文展示给用户**（一串英文 Zod 报错），`friendlyError` 收敛成一句人话，细节写 console。
- **卡片按钮的回传链路**：`MessageProcessor` 的第二个参数是 action 回调，**必须传**，否则卡片按钮点了毫无反应。链路：`A2uiRenderer` 接回调 → emit `action` → `MessageItem` 冒泡 `a2ui-action` → `ChatSessionPage.handleA2uiAction` → `chat.send(content, {uiAction})` → 请求体带 `ui_action` → 后端 `describeUIAction` 把「这是点击，不是打字」注入上下文。
- `ui_action` 与 `content` **分开传**：content 是给人看的记录，ui_action 是给模型的结构化动作，混在一起模型会当成用户手打的文字。
- **组件树的 `children` 必须包含按钮组件本身**：`{"id":"col","children":["title","btn"]}` 而不是只写按钮里的文字节点 `btn_text`，否则按钮根本不会被创建（踩过）。
- **A2UI 组件其实渲染在 light DOM**：`<a2ui-surface>` 自己**没有** shadowRoot，`a2ui-card` / `a2ui-basic-button` 等自定义元素直接在 light DOM 里，各自内部才是普通标签（`div.a2ui-card`、`button.a2ui-button`）。所以**样式写在 `A2uiRenderer.vue` 的 `<style scoped>` 里用 `:deep()` 覆盖**，不要去 `shadowRoot` 注入（注入到空树，完全无效，踩过）。
- 组件的**类名在内部元素上，不在自定义元素宿主上**：`a2ui-basic-row` 自身没有 `.a2ui-row` 类。需要「组里第一个按钮」这类选择器时用**元素名**（`a2ui-basic-row > a2ui-basic-button:first-child`），用 `.a2ui-row >` 匹配不到。
- 视觉口径：外层 `.a2ui-host` **不再画边框和留白**，卡片由 A2UI 的 `Card` 自己表达；嵌套卡片去掉第二层边框，否则「卡中卡」看起来脏。主按钮填充 `--dt-brand`，次按钮描边。
- 事件 envelope 必须是 `version: "v0.9.1"`、`catalogId: https://a2ui.org/specification/v0_9/catalogs/basic/catalog.json`、`surfaceId` 唯一；**格式不对会让页面卡死**（截图/定位都超时），排查时先核对这三项。

### 7.2.7.0 模型选择优先级（pinned model）

- `users.pinned_model_id`：管理员为某个用户**指定模型**，`0` 表示不指定。
- 优先级在 `chat.Service.resolveModel`（唯一入口，不要再散落到各处）：**管理员指定 > 用户自选 > 平台默认**。
- 指定后**用户自选无效**（服务端直接忽略 `in.`model_id`），这是「指定」的语义，不是默认值。
- 指定模型被删除/停用 → **回退平台默认**继续对话，不能把用户卡死在「模型不存在」。
- 管理端：`PATCH /b/users/:id/model`（`{model_id}`，0 = 取消），前端在 `UserDetailPanel` 的「使用的模型」下拉，选项来自 `/b/models` 里 `enabled` 的模型。
- C 端：`GET /c/models` 额外返回 `pinned_model_id`，`ModelSelect` 据此**锁住选择器**并给出 title 说明——服务端本来就忽略用户选择，界面还让点就是「选了没反应」。
  锁定态不再渲染灰色禁用的下拉框（手机上看起来像坏了、悬停也看不到原因），而是**带锁图标的按钮 + 点击 toast**
  说明「由管理员指定，去后台『用户管理 → 使用的模型』取消指定」；管理员给用户指定/取消指定都在用户详情面板完成。
- 写 `pinned_model_id` 用**定向 `Update`**，不要整行 `Save`（会覆盖并发累加中的 `used_tokens`）。

### 7.2.7.1 内容边界（boundaryPrompt）

- 系统提示里**始终**拼接 `boundaryPrompt`（`internal/chat/service.go`），位置在 `systemPrompt` 之后、技能之前，声明「优先级最高」。
- 覆盖：色情/赌博/毒品、政治敏感与政治人物、国家民族政党军队与国旗国徽、领导人/历史伟人、分裂国家、谣言、以及**做应用时的同口径约束**（不做得损害个人权益或国家利益的应用）。
- 拒绝方式有明确要求：一两句话礼貌说明、**不复述违规内容、不评判用户本人、不长篇说教**，并给一个可替代方向。拿不准时按稳妥一侧处理，但**不许因此拒绝正常的科普、法律常识、历史事实提问**。
- 边界必须**生成前**约束，不靠后置审核——生成完再拦，用户已经看到内容了。
- 改动这条提示词要同步 `internal/chat/boundary_test.go`（逐条断言关键条款，并走 `buildHistoryFor` 验证真的注入）。

### 7.2.7.4 「记忆」与「长期记忆」是两件事（别混）

产品里有两个都叫「记忆」的东西，数据、来源、用途完全不同：

| | `internal/memo`（小橘记忆 / 手记） | `internal/memory`（小橘对你的了解 / 长期记忆） |
| --- | --- | --- |
| 表 | `memos`：标题 + 正文 + 标签 | `memories`：单条一句话 + 分类 |
| 谁产生 | 用户手写，或**模型用 `memo_save` 工具**保存 | 后台异步从对话里**提炼** |
| 是否进上下文 | **不进**（提示词里没有它） | 进，作为「你记得的他」 |
| 容量 | 无上限，用户删才没 | 80 条，自动淘汰最旧 |
| 形态 | 完整段落（方案、摘录、结论） | 一句事实 / 一条说话习惯 |
| 前端 | 管理后台 `/admin/memos`；外部可通过 MCP 读写 | C 端 `/memory` |

- 命名口径统一叫「记忆」，**但代码标识符保持 `memo` 与 `memory` 两套**：
  `memo` 包、`memo_save` 工具名、`memos` 表名都不改——改名会连带改契约与外部接入配置。
- MCP server 的 `Name` 固定 `xiaoju-inspiration`：外部 Agent 靠它识别，改了会让已接入的客户端失联；只改 `Title` 展示名。

### 7.2.7.3 助手定位与长期记忆（memory）

- **小橘的定位是「个人助理」**，不是问答工具：能直接办的事先办完再说，缺信息只问真正卡住的那一点，
  主动提示下一步（一次只提一个）。用「他」称呼用户，像认识很久的人。
- `internal/memory`：`memories`（一条一行的长期记忆）+ `profiles`（每人一行的开关与整理状态）。
  六类：`profile / project / routine / preference / relation / other`。
- **记忆必须完全可见可改**：它是模型推断出来的，会记错；看不到就纠正不了，久了会一直按错的认知回答。
  前端 `/memory`（「小橘对你的了解」）可改、可删、可关；手改过的条目置 `pinned`，自动淘汰时不删。
- **异步整理**：回复完成时只写一个 `dirty` 标记（`chat.Service.Stream` 末尾），
  `MemoryLoop` 每 2 分钟扫一次、单用户冷却 10 分钟、一次最多 4 人，独立 goroutine，绝不阻塞回复。
- 整理只取最近 5 个会话的 30 条 user/assistant 正文（跳过思考链与工具结果），
  让模型输出**严格 JSON 数组**再落库；解析前先截取 `[` 到 `]`，因为模型常包代码围栏。
- 上限：80 条 / 单条 200 字，超出淘汰最旧的未固定条目。去重按「忽略空白与常见标点」比较。
- **两个开关，语义分开，不要合并**：`enabled` = 自动学习（是否从新对话提炼）、`inject` = 对话中注入（回答是否带记忆）。
  关掉学习仍可注入已有记忆，反之亦然。合并会逼用户二选一。
  - `inject` 的入口在**输入框工具栏**（回形针右侧的灯泡按钮，开启时主色高亮），点一下即切、状态存服务端（换设备一致）。
  - `enabled` 的入口在 `/memory` 页面顶部的「自动学习」开关。
  - 轻量读取用 `GET /c/memory/state`（只返回两个布尔），不要为了一个按钮拉整份记忆。
- **记忆严格按用户隔离**：所有 `dal*` 都带 `user_id`，改/删用 `WHERE id = ? AND user_id = ?`；
  `TestUserIsolation` 覆盖读、写、改、删、注入、开关六条路径。串号等于把别人的生活细节说给他听。
- **第七类 `style`（沟通风格）**：记的是「该怎么跟他说话」——语气、长度、要不要客套、是否直接、
  称呼方式。它影响**表达方式**而不是内容事实，所以注入时**单独成段放在事实之前**，
  写成行为口径（「照着做，但不要说出来」），混进普通事实里模型只会当资料，回答照样啰嗦。
- **揣测风格必须严格**：只写有证据的（他明确说过，或反复出现同一倾向），一次信号不算；
  写成可执行指令而不是形容词（「回答直接给结论」好过「他是个理性的人」）；
  **不判断人格、心理、价值观、政治倾向、健康私生活**。风格条目单独封顶 `MaxStyleItems=12`，
  越堆越容易自相矛盾（「要简短」vs「多解释」）。
- 系统提示里另有一段「你会逐渐适应他」：留意他怎么说话、用他偏好的方式但**不要说出来**、
  不要第一次见面就问「你希望我怎么回答」、他明确纠正时这一轮就改、拿不准用默认风格。
- 提示词顺序：`systemPrompt + boundaryPrompt + memoryPrompt + skillPrompt`。
  记忆用「你记得的他」渲染，并明确要求**不要生硬复述、不要说「根据我的记忆」**。
- **坑**：`Memory` 只加进 `chat.Config` 没加进 `apis.Deps`，接口会一直返回「0 条 / 未启用」，
  看起来像功能没上线；单测直接调 service 绕过了装配层，所以 `TestNilServiceSafe` 专门覆盖 nil 路径。
  同样的坑在 `Store` 和 `Push` 上都出现过——**新服务要同时改 `chat.Config` 与 `apis.Deps` 两处**。

### 7.2.7.2 完成通知（Web Push）

- 目标：**生成结束但用户不在前台**时推一条系统通知；在前台不打扰。
- **必须服务端推**：iOS 会挂起后台页面的 JS，前端算出来的「生成完了」在用户切走后根本不会执行。iOS 16.4+ 的 PWA 只支持标准 Web Push，且**不支持 `new Notification()`**，通知只能由 Service Worker 的 `registration.showNotification()` 显示。
- iOS 硬性前提（缺一条就永远收不到，且**不报错**）：① iOS 16.4+；② **必须「添加到主屏幕」并从主屏图标启动**（Safari 标签页里连 `PushManager` 都不存在）；③ 权限必须由**用户手势**触发；④ HTTPS。manifest 的 `display: standalone` 与 192/512 PNG 图标是前提，已有配置不要改掉。
- Safari 规定**推送到达必须立刻显示通知**，否则撤销推送权限——`push` 事件里任何异常都要兜底成一条最简通知，不能静默结束。
- 模块 `internal/push`：`keys`（VAPID 密钥，单行）+ `subscriptions`（按用户，endpoint 唯一）。私钥用 `provider.EncryptAPIKey` 加密存库；**参数顺序是 `(secret, plain)`**，传反会在推送时才炸（踩过，有回归测试）。
- VAPID 密钥**必须持久化**：换密钥等于所有已订阅设备失效。`subject` 用站点 https 地址，格式不合法 VAPID 签名会被拒。
- 接口：`GET /c/push/config`（公钥 + 是否已订阅，未启用时 `enabled=false` 且**永远 200**）、`POST /c/push/subscribe`、`DELETE /c/push/unsubscribe?endpoint=`（**端点走查询参数**，因为共享 `del()` 不带 body，且 query 也参与签名）、`POST /c/push/presence`。
- `/push/presence` 在**签名中间件里豁免**：它由 `navigator.sendBeacon` 发送（切后台时只有 beacon 发得出去），beacon 算不了 HMAC。该端点只记录可见性、仍要求登录态。
- **判断「不在前台」以客户端上报为准**，不要用「有没有 SSE 订阅者」：手机切后台后连接可能仍挂着，服务端照样有订阅者，但用户看不到。`hasSubscribers()==false` 只作可见性丢失时的兜底。
- presence 标记有 **30 分钟 TTL**，否则用户切走一次没回来会一直收到通知。
- 通知内容：标题用会话标题，正文取最后一条助手消息前 60 字，`tag` 用 `conv-<id>` 避免堆一屏；点击通知聚焦已有窗口并导航到该会话。
- 推送失败只记日志；推送服务返回 **404/410** 说明订阅失效（卸载了 PWA），就地清理，别一直重试。

### 7.2.8 流式事件负载

- SSE 每个事件的负载都是 `internal/chat/events.go` 里的**结构体**（`DeltaPayload`、`MetaPayload`、`UsagePayload` 等），不再用 `map[string]any`：字段名写错能在编译期发现，编码分配也从 6 allocs 降到 1 alloc。
- 改任何事件的字段名都要同步前端解析，并用真机抓一次事件流确认（`json` tag 必须与前端读取的字段完全一致）。

### 7.2.9 定时任务（schedule）

- 目录 `internal/schedule`：`tasks` / `runs` 两张表，全部按 `user_id` 隔离，越权返回 1004。
- **必须有完成条件**：`Create` 拒绝空 `condition`，也拒绝 `interval_seconds < 300`（5 分钟）。**不允许创建无条件永久运行的任务**——那等于无限消耗额度。
- **完成条件由模型判定**：每轮执行后调 `JudgeCondition`，只认「是/否」；解析不出来按**未完成**处理（否则一次判定抖动就会把任务误终止）。判定请求是**单条 user 消息**且以「你是任务完成判定器」开头（假上游靠这个特征区分，见测试脚本）。
- **兜底终止**：`max_runs > 0` 时达到次数即终止（`max_runs`），避免条件永远不满足的任务无限跑。
- **执行写在专用会话**：首次执行时 `EnsureConversation` 建一个「定时任务：<名称>」的会话，后续结果都写进去，**不污染用户创建任务时的原对话**（早期版本直接写原会话，跑几次就把对话刷屏）。
- 调度器：`Start(ctx)` 后延迟 45 秒启动，每 30 秒扫一次到期任务，单批最多 5 条，单任务 5 分钟超时；判定失败不终止任务，下轮继续。
- 对话标识：创建成功后把 `定时任务:<名称> 执行间隔:<xx 分钟>` 写到助手消息的 `task_marker` 字段，前端渲染成徽标；多条用「；」分隔。
- 工具：`schedule_task`（`name/prompt/interval_seconds/condition/max_runs`），仅在 `schedules != nil` 时注册。
- **装配顺序**：先 `chat.NewService`，再 `schedule.NewService(db, chats)` + `NewChatBridge` 回填 `chats.SetScheduleStore`，最后 `scheduleService.Start(ctx)`。chat 只依赖本模块声明的 `ScheduleStore` 接口，**不 import schedule**，否则成环。
- 配额：免费版 3 个运行中的任务，其余套餐 20 个（终止的不占名额）。
- 接口：`GET /c/tasks`、`GET /c/tasks/:id`（含最近 20 条 `runs`）、`POST /c/tasks/:id/stop`、`DELETE /c/tasks/:id`。**没有创建接口**：只能由模型在对话里通过 `schedule_task` 创建。
- 前端入口：`/tasks`（「定时任务管理」），菜单在顶栏头像下拉与侧栏用户卡片各一处。
- **执行结果投递回原会话**：每轮跑完调 `DeliverResult` 往创建任务的那个会话追加一条助手消息（`model_name` 固定为「定时任务」，`task_marker` 点明是否已结束）。**不要只写独立的执行会话**——用户在原对话里看不到，会以为任务没跑。
- **会话页每 20 秒轮询增量消息**（`GET /c/conversations/:id/messages?after_id=N`），页面不可见或正在流式生成时跳过；这样任务跑完不用刷新就能看到。
- **任务概况注入上下文**：`runtimeContext` 里拼 `ConversationSummary`（任务名、状态、执行次数、最近结果、完成条件），模型才能回答「它跑过吗」而不是说看不到记录。

### 7.2.10 用户私有存储（user_store）

- 目录 `internal/store`，表 `entries`：每个用户一块 **1MB** 空间，用于保存 MCP 的 Cookie / Token、API Key、跨对话需要记住的小段数据。
- **值加密存储**：复用 `provider.EncryptAPIKey/DecryptAPIKey`（AES-GCM，密钥来自 `DEEPTALK_SECRET`）。库里是密文，`size` 记明文字节数用于配额统计。**不要改成明文**——这里放的全是凭据。
- 限额：单条 ≤64KB，总量 ≤1MB（`QuotaBytes`）。**覆盖同一个键先扣掉旧值再判配额**，否则反复写同一个键会把自己写爆。
- 键名形态固定：`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`，建议按用途加前缀（`mcp.github.cookie`、`token.jira`）。
- AI 工具只有一个 `user_store`，用 `action` 区分 `list / get / set / delete`；`list` 只返回键名、大小、备注与用量，**不返回明文**，避免一次把全部密钥倒进上下文。
- 用户侧接口：`GET /c/store`（键名+用量）、`GET /c/store/entry?key=`（按需取明文，前端默认遮住）、`DELETE /c/store/entry?key=`；**没有写入接口**——写入一律由 AI 工具完成，避免变成通用网盘。
- **键名不能放路径里**：键名允许 `/`，而 Gin 按**解码后**的 `URL.Path` 匹配路由，`a%2Fb` 会被拆成两段直接 404（实测）。因此详情与删除统一用 `?key=` 查询参数，查询串同样参与签名，安全口径不变。
- 前端入口：`/store`（「存储管理」），显示用量条、键名、大小、备注、更新时间，可查看（默认遮罩，点「显示」展开）与删除。
- 配额超限时 `set` 返回明确提示（已用/上限），让模型知道该先删再写。

### 7.2.11 应用容器（AI_APP / deepapps）

- **deepapps 是独立项目**，跑在宿主机（`network_mode: host`），只监听回环，是唯一持有 `docker.sock` 的进程。deeptalk 不碰 docker，只通过 MCP 调它。
- 目录 `internal/deepapps`：按用户维护 MCP 会话（`X-Deepapps-Owner` 在**握手时**就绑定，所以每人一条会话），工具目录全进程只取一次。协议实现仍在 `internal/mcp`（官方 go-sdk），它现在同时支持 stdio 与 Streamable HTTP。
- **容器里必须用 `host.docker.internal`**：deepapps 只监听回环，`127.0.0.1:9824` 在容器里指向 deeptalk 自己。compose 需要 `extra_hosts: host.docker.internal:host-gateway`。
- 调用超时 300 秒（`app_deploy` 是同步的，要等构建 + 健康检查）；**握手单独 5 秒**，避免 deepapps 挂掉时用户的首条消息白等。
- `app_deploy` 失败是**正常返回**（`success=false` + `log_tail`），不是协议错误。模型要把 `log_tail` 原话转述，不要自己编原因。
- 公网地址 `https://deeptalk.peon.top/apps/<app_id>/` 由 nginx 提供，**不经过 deeptalk 的路由**；不要拼成别的形状。
- 会话失效（deepapps 重启）会自动丢弃重连并重试一次；连接失败后 60 秒内不再重试（`errorCooldown`），避免每个请求都卡在握手。
- 配额、审计、用户隔离仍然在 deeptalk；deepapps 只认密钥与 owner 头，不认 deeptalk 的业务规则。
- 工具：`app_list / app_get / app_request / app_create / app_put_files / app_deploy / app_build_status / app_start / app_stop / app_restart / app_rollback / app_logs / app_delete / app_reconcile`。模型侧不传 owner。
- **应用是数据来源，不只是「能建的东西」**：用户问「我这个月花了多少」「还有哪些待办」这类
  关于自己数据的问题时，先 `app_list` 看他有哪些应用，挑对的那个用 **`app_request`** 调它自己的接口取数，
  再回答。不要凭印象编数字，也不要说「我没有你的数据」就结束。拿不到时要说清原因
  （没部署/没运行/接口不返回/还没记过），应用很多时按名字挑最相关的，不要全量轮询。
- **这两件事在提示词里必须分开、而且顺序有讲究**：
  `appDataPrompt`（应用是他的数据源）拼在 **boundary 之后、技能之前**；
  `appPrompt`（怎么建/改/排障应用）留在**最后**。历史 bug：数据源那段只是 appPrompt 的第 8、9 条，
  标题还叫「应用开发」，又压在 9000 多字的开发技能之后 —— 模型把整块理解成「用户要我做东西时怎么建」，
  只有把话说得非常明确（「去我的日记本里查」）才会触发。有
  `TestAppDataPromptPlacedBeforeSkills` 守着顺序。
- **「先看他应用里记过没有」要写进回答原则清单（第 14 条），不能只做独立小节**：
  独立小节模型可以整段跳过；回答原则是它每个问题都会过一遍的决策清单，
  写进去才会在「我该怎么答」这一步被想起来。它紧跟 `systemPrompt`、排在内容边界之前，
  且只在 `s.apps != nil` 时拼接（否则提 `app_list` 是无中生有）。
  有 `TestAppHabitInsideAnswerChecklist` 与 `TestAppHabitAbsentWithoutApps` 守着。
- **应用清单一律当场 `app_list` 查，不要缓存、不要注入到上下文**：应用会随时新增，
  缓存下来的清单一旦过期，模型会以为「他只有这几个应用」而不去查新的，比不注入更糟。
  代价是多一轮工具调用，这个代价接受。同理不要为了省这一轮往 `runtimeContext` 里塞应用名。
- **技能里不能写「查询结果 → 直接回答，别建应用」**：本意是「别为了查一次就新做一个」，
  但模型会读成「查询类请求直接答、别碰应用」，于是凭印象编数字。正确口径是
  「一次性计算/纯文案 → 直接答；**是他自己已有的数据 → 先 `app_list` 再 `app_request`**」，
  有 `TestAppSkillDistinguishesQueryFromBuild` 守着。

**工具命名空间（应用 MCP 不许和系统重名）**

- 模型看到的工具来自四处：内置（`web_search` / `browser` / `render_ui` / `memo_save` /
  `memo_search` / `schedule_task` / `user_store`）、deepapps 管理工具（`app_create` 等 14 个）、
  外部 MCP（SSH）、用户自己的 MCP + 将来应用对外暴露的 MCP。
- **应用对外暴露的 MCP 工具必须写成三段 `app_<应用>_<动作>`**（如 `app_ledger_add`），
  且**永远不许占用系统名**：两段 `app_*` 是平台管理名，应用占用了等于抢平台能力。
- 运行时在 `internal/chat/toolname.go`：`IsSystemToolName` / `ValidateAppToolName`；
  `TestSystemToolNamesCoverBuiltins` 会在新增内置工具却忘了登记时失败。
- 合并工具时撞名**保留系统工具并 `slog.Warn` 留痕**，不再静默丢弃——
  静默丢弃的表现是「功能写了却调不到」，很难排查。
- 规则同时写进内置技能 `skills/app-development.md`（有 `TestAppSkillNamespacesMCPTools` 守着），
  否则模型设计应用 MCP 时不会知道。

**前端入口（右侧应用面板）**

- 组件 `components/business/AppPanel.vue` + 状态 `stores/appPanel.ts`，挂在 `ChatLayout` 里，**只在 `appPanel.open` 为真时渲染**（常驻会白占一栏宽度）。
- 桌面端是第三栏：默认 480px，左边缘可拖 320–900px，宽度存 `localStorage`；`<1024` 变成全屏浮层（`position: fixed`），手机与刘海屏各自让出 `env(safe-area-inset-*)`。
- 入口有两个：顶栏「应用面板」图标（`aria-label="打开应用面板"`）与头像菜单「应用面板」。**≤640px 时 `.more-btn` 全部隐藏**，所以手机上只有头像菜单这一条路，删图标时别把菜单项一起删了。
- iframe 用 `sandbox="allow-scripts allow-forms"`，**不给 `allow-same-origin`**：应用与 PWA 同源，一旦同时给，应用能移除 sandbox 再刷新，等于能读 `localStorage`、能用 Cookie 调 `/api/v1/c/*`。
- **面板默认展示「我的应用」列表**，点某一项才进入该应用；进入后头部有「返回应用列表」按钮。**不要在打开面板时自动跳进上次的应用**（曾经这样，用户想看别的还得先找切换入口）。
- **回复里不要贴应用地址**：应用只能从右侧面板进入，模型统一回答「已经放好了，在右侧应用面板里点开」。直接发链接容易让用户点到失效或跨设备打不开的地址。
- **生产 nginx 配置进仓库**：`deploy/nginx/deeptalk.peon.top.conf`（部署路径与改动流程见同目录 README）。改配置要「改仓库 → scp → `nginx -t` → reload」，只改服务器不回写会在重装时丢失（OPTIONS 预检那次就是）。
- `/apps/` 必须留在 `public/sw.js` 的 bypass 里，否则应用停掉时会被离线页顶成「网络已断开」。
- 列表接口 `GET /c/apps` 实时调用 `app_list` 并做容错解析（`internal/deepapps/list.go`，容忍 `apps/items/顶层数组` 三种形状）；**管理器不可用时返回 200 + `enabled=false` + `message`**，不是错误码——面板是可选功能，不该让用户看到一屏红色报错。

### 7.2.12 附件与拖拽读取（attachment）

- **图片走视觉，文档走文本**：上传时按 MIME + 扩展名分类（`document.go` 的 `classify`），
  文本类（md/txt/代码/json/csv…）与 PDF 在**服务端抽出正文**存进 `attachments.text`；
  组装请求时 `injectDocuments` 把正文以 `<<<文件：名字>>> … <<<文件结束>>>` 拼到最后一条用户消息。
- **文档不要再塞进 `image_url`**：`injectImages` 必须按 `Info.Kind == "image"` 过滤，否则
  会把 base64 的 Markdown 当图片喂给视觉模型，白烧 token 还可能报错（踩过）。
- 抽取上限：正文 `MaxTextRunes`=12000 字（超出截断并注明），文档 `MaxDocumentBytes`=20MB；
  图片仍是 8MB。
- **判断类型不能只看 MIME**：浏览器给 `.md` 的 type 常是空串或 `application/octet-stream`，
  必须用扩展名兜底（前后端各有一份，改动要同步）。
- PDF 只抽**文本层**，扫描件（纯图片）抽不到内容，前端会显示「未能读取正文」；
  抽取失败**不阻断上传**，文件照样存下来，用户仍可自己粘贴内容。
- **Office 支持 docx / xlsx / pptx**（`internal/attachment/office.go`）：这三种都是
  **ZIP + XML**，用标准库 `archive/zip` + `encoding/xml` 直接抽，**不引 Office 解析库**
  （许可证与体积都不划算，我们只要读文字）。各格式读法：
  docx 读 `word/document.xml` 的 `<w:t>`，按 `<w:p>` 换行；
  xlsx 读 `xl/sharedStrings.xml` 还原共享字符串 + `xl/worksheets/sheetN.xml` 保留行结构；
  pptx 逐页读 `ppt/slides/slideN.xml`，**必须按数字排序**（字符串排序会得到 1、10、2）。
- **老式 `.doc` / `.xls` / `.ppt` 不支持**：它们是 OLE2 复合文档，解析成本高。
  前端明确提示「请另存为 .docx」，后端 `classify` 判为 `docUnsupported`——比读出乱码诚实。
- **Office 解压必须防 zip bomb**：`maxZipEntries=2000`、`maxZipEntry=16MB`、`maxZipTotal=64MB`，
  且读取时用 `io.LimitReader` 兜底（`UncompressedSize64` 只是声明值，可被伪造）。
- 前端拖拽用 `composables/useFileDrop.ts`，**会话页与空态首页都要挂**（首页才是用户最常拖文件的地方，
  曾经只接了会话页，首页拖进去毫无反应）。
- 前端拖拽挂在页面根节点：`dragenter/dragleave` 会因子元素进出反复触发，
  用 `dragDepth` 计数避免遮罩闪烁；`dragover` 必须 `preventDefault`，否则浏览器会用文件打开页面。

### 7.2.13 输入框（Composer）与 iOS 输入法 / 粘贴

- 输入框是**本地 `draft` + 原生 `v-model`**（`Composer.vue`），父组件通过 `v-model:text` 双向同步：
  **输入法组词期间不回写父组件、不重算高度**，`compositionend` 后再同步最终文字（并兜底 emit，
  兼容 Safari 与 Chromium 不同的 `compositionend` / `input` 先后顺序）。不要改回 `:value="text"` +
  每次 input 都 emit：iOS Safari 在组词中收到父组件回灌/重排会打断输入法（候选消失、拼音上不了屏）。
- **Enter 发送守卫**：`composing`、`event.isComposing` 之外还要看 `event.keyCode === 229`——
  Safari 会在 `compositionend` 之后才派发确认候选的 keydown（此时 `isComposing` 已是 false），
  只认 isComposing 会把确认候选的回车拦成发送或换行。
- **失焦要复位组词标志**（包括 Vue 写在元素上的 `composing`）：组词中途失焦时浏览器可能不发
  `compositionend`，标志停在 true 会让后续输入被忽略、Enter 发不出去。
- **iOS 粘贴后焦点修复**：iOS Safari 粘贴后输入框可能悄悄失焦（键盘还在却打不出字，中文输入法尤其明显，
  严重时整页按钮都点不动）。仅当「粘贴前聚焦、粘贴后失焦」时 `focus()` 并把光标放回插入后的位置；
  仍聚焦时不做任何操作，避免无谓打断键盘。图片粘贴仍按附件上传，文本粘贴走浏览器默认行为。
- **iOS 27 键盘上方的「从…粘贴」候选会让输入法坏掉**（2026-12 排查确认，**不是本项目的 bug**）：
  用户点键盘上方那条「从 Safari 粘贴 / 从…粘贴」后，拼音/日文输入法还在但打字只出原始字母、
  没有候选词，**Safari 打开本站在同一台手机上也能复现**，收键盘再点回来也不一定恢复。
  这是 iOS 27 新增的粘贴候选与 WebKit 输入代理失同步导致的系统 bug（Anki、Flutter 等第三方
  输入宿主同样中招，WebKit 的修复尚未随系统发布）。页面代码无法修：**让用户改用「长按输入框 → 粘贴」
  （编辑菜单里的粘贴不触发该 bug）**；已经坏掉时刷新页面 / 用地球仪切一下键盘语言 / 回主屏再进 App。
  不要为了它去改输入框的 `:value`、组词或粘贴逻辑（曾误判为受控组件问题改过一轮，真正原因在系统）。
- **页面层拦截粘贴已试过，无效（`e75eacb` 已回退）**：在 `Composer.vue` 对 iOS 27 的文本粘贴
  `preventDefault()` 后用 `execCommand('insertText')` 自己插入、并用 `beforeinput(insertFromPaste)`
  兜底，真机点键盘上方候选后照样只能打英文——这条粘贴不经过页面能拦的 `paste`/`beforeinput`，
  或系统状态坏在页面之外。**别再尝试拦截粘贴/自绘插入**，只保留「长按 → 粘贴」绕法和等系统更新。
- 移动端输入框 `font-size` 保持 ≥16px（`max-width: 768px` 覆盖），否则 iOS 聚焦会自动放大页面。

### 7.2.14 语音输入（DeepSeek ASR）

- **能力边界**：C 端输入框麦克风录音 → 浏览器内转 **16 kHz 单声道 16 位 PCM WAV** →
  `POST /api/v1/c/speech/transcribe`（multipart `file`，与附件一样跳过签名）→ 服务端调
  DeepSeek `POST /v1/tools/asr` 转写 → 文字插回输入框。**只有 ASR（语音→文字）**；
  TTS / 回答朗读是另一个方向，没接，别把两者混一起。
- **为什么浏览器内转 WAV**：DeepSeek ASR 只收 16 位 PCM WAV 或 Ogg Opus；Safari/iOS 的
  MediaRecorder 给 mp4/aac，Chrome 给 webm/opus，服务端镜像没有 ffmpeg。
  `ui/c/src/composables/useVoiceInput.ts` 用 WebAudio `decodeAudioData` 解码 → 混单声道 →
  区间平均降采样到 16 kHz → 手写 44 字节 WAV 头。降采样不要用丢点抽样（会混叠）。
- **限制对齐上游**：≤120 秒、≤8 MiB；前端录到 120 秒自动停并裁剪到 `120 × 16000` 帧；
  后端 `internal/speech` 仍二次校验 WAV 头（PCM / 16 位 / 1–2 声道 / 采样率白名单 / 时长 /
  截断与伪造长度），Ogg Opus 只查 `OggS` + `OpusHead` 后交上游校验时长；错误用哨兵错误
  （未配置 / 格式 / 过长 / 过大 / 空音频 / 空转写 / 400 拒收 / 超时 / 繁忙 / 上游故障）映射成中文提示。
- **Key 独立配置**：`setting.KeySpeechDeepSeekKey = speech_deepseek_key`，后台「系统设置 →
  语音输入（DeepSeek 语音识别）」填写；**不跟 `search_deepseek_key` 共用或回退**（计费与用途不同）。
  AES-GCM 加密入库，设置接口只回 `has_speech_key` / `speech_deepseek_masked`，明文不进响应。
  bootstrap 的 `APIKey` 闭包每次请求现读设置并解密，后台保存后无需重启。
- **开关给前端**：`GET /c/speech/config`（已登录，始终 200）返回 `{enabled}`；未配置时
  `enabled=false`，C 端不显示麦克风按钮（Composer 仅在 `voiceAvailable` 为真时渲染）；
  别把未配置做成报错，也别放进匿名的 `/c/auth/config`。**语音输入只给触屏设备（手机 / PWA）**：
  `voiceAvailable = speechEnabled && matchMedia('(pointer: coarse)').matches`，PC 端（主指针 fine）
  不显示入口、也不发 `/c/speech/config` 请求；不要用窗口宽度（`app.isMobile`）判断——手机横屏会
  宽于 768、PC 窄窗口会小于 768，两端都会判错。
- **交互（微信式按住说话，2026-12-21 起）**：输入区有**文字 / 语音两种模式**——工具栏最左的
  麦克风按钮切换（语音模式下变成键盘图标），**语音模式用整块「按住 说话」大按钮替换输入框**
  （`Composer.vue` 的 `voiceMode` + `.hold-talk-btn`，宽 100%、高 52px；发送按钮在语音模式隐藏，
  `canSend` 也检查 `!voiceMode`），不要缩回小图标麦克风——用户明确要微信那种大方块按钮。
  **按住大按钮开始录音**（`pointerdown` 里调 `voice.start()`，`getUserMedia` 必须在用户手势调用栈里；
  按钮 `touch-action: none`、禁选中/长按菜单，
  并 `setPointerCapture` + window 级 `pointermove/pointerup/pointercancel/blur` 监听，手指滑出按钮也能
  收到事件）。按住期间显示全屏遮罩 HUD：计时（`0:05`）、「松开 转文字」、「↑ 上滑取消」；
  **上滑 ≥ `VOICE_CANCEL_DISTANCE`(60px) 进入取消区**（HUD 变红、「松开 取消」、「↓ 下滑回到录音区可继续」，
  支持时轻微震动；大按钮也同步变红显示「松开 取消」），滑回阈值内恢复；
  **松手在取消区 → 取消且不上传**；否则结束录音并转写。
  等待麦克风授权时松手就放弃本次；`pointercancel`/窗口失焦也取消（不提交半截录音）。
  录音短于 `MIN_VOICE_MS`(300ms) 当误触：取消并提示「说话时间太短，请按住说话」，不白发识别请求。
  识别中遮罩显示进度与「取消识别」（abort 上传，迟到结果按会话号丢弃）。键盘无障碍：空格/回车按住说话，
  Esc/↑ 进入取消区，↓ 恢复。**不要再改回「点一下开始、再点一下结束」**。
  `canSend` 与 Enter 守卫都要求 `!pressing && voicePhase === 'idle'`，按住 / 录音 / 识别中不能发送。
  **转写成功自动切回文字模式**并把文字插入「进入语音模式前记录的光标」（`voiceCaret`，草稿未变时；
  变了按当前光标或末尾追加），插入后聚焦并把光标放到插入文本末尾；取消 / 太短 / 失败留在语音模式方便重试；
  手动切回文字模式时恢复原光标并聚焦。
- **权限与环境**：`getUserMedia` 需要安全上下文（HTTPS / localhost）；iOS PWA 需允许「小橘」
  使用麦克风；权限被拒 / 无麦克风 / 被占用分别给可操作提示；组件卸载自动取消并释放轨道、
  关闭 AudioContext。**首次授权弹窗会打断按住手势（pointercancel）并取消本次录音**，允许后再按住一次即可；
  不要把权限被拒做成永久禁用按钮（用户改完系统设置刷新即可重试）。
  **点击话筒时预申请权限（2026-12-22）**：进入语音模式前先在话筒按钮的点击手势里调
  `prime()`（第一个 `await` 就是 `getUserMedia`，**之前不能 await 权限查询等异步操作**，否则 iOS
  不认用户手势、不给弹窗），系统确认框在「点击话筒」时就弹出来；允许后立刻停掉轨道、进入语音模式，
  之后按住说话直接取流，不会被授权弹窗打断手势；拒绝 / 无设备 / 被占用时提示并留在文字模式。
  拿到授权后释放轨道：iOS 每次重开 PWA 仍会重新询问（只有 Safari 站点权限设为「允许」或原生 App
  才能跨启动记住），但同一次页面打开内不会重复弹；这段代码**不是**权限持久化。等待授权期间
  `voicePreparing` 置位，话筒按钮禁用并显示转圈，避免连点重复弹窗。
  iOS 粘贴导致输入法卡死的系统 bug 见 §7.2.13，与语音输入无关。
- **实时声波（2026-12-22）**：录音期间 `useVoiceInput` 用 `AudioContext.createMediaStreamSource →
  AnalyserNode`（`fftSize=512`）实时分析麦克风，按 80–5600Hz 指数频段映射成 `WAVE_BAR_COUNT=21`
  条并暴露 `waveBars`（0..1）与 `waveLevel`；rAF 约 30fps、起音快回落慢。音频图必须经过
  `gain=0` 的静音节点接到 `destination`（**不能把麦克风直接接扬声器**，会啸叫；不接输出则部分
  浏览器不驱动分析图）。停止 / 取消时 `stopWaveform()` 断开节点、取消 rAF、归零数组；任何分析
  异常静默降级，不能影响录音与转写。HUD 录音态用 `.voice-wave` 内 21 根 `.voice-wave-bar`
  （静音保留 14% 最小高度）替代原来的静态麦克风圆球；`--voice-level` 驱动光晕与轻微缩放，
  上滑到取消区时整排变红（`.voice-wave.is-cancel`）；`prefers-reduced-motion` 下去掉过渡。
- **用量记录（`speech_usages`）**：每次**成功**转写由 `Transcribe` 成功后控制器调
  `speech.RecordUsage(ctx, userID, result.DurationMS)` 写一条记录——失败 / 取消 / 无效音频
  **不记**（与上游计费口径一致，避免虚增费用）。表固定名 `speech_usages`（实现
  `TableName()`，不写会变成泛化的 `usages`）；字段 `user_id` / `duration_ms` /
  `billable_seconds` / `created_at`，迁移在 `bootstrap/database.go` 的 `speech.Migrate`。
  `billable_seconds = ceil(duration_ms/1000)`（不足 1 秒按 1 秒，DeepSeek 计费口径），
  `duration_ms` 优先用上游返回的 `duration_ms`。记账失败只记日志，不能让用户拿不到文字。
- **统计接口与图表**：`GET /api/v1/b/speech/stats?granularity=hour|day|month|year`（管理后台；
  留空默认 hour）。窗口固定：每时 = 最近 24 小时（24 桶，含当前小时）、每天 = 最近 30 天
  （30 桶，含今天）、每月 = 最近 12 个月（12 桶，含本月）、每年 = 最近 5 年（5 桶，含今年）；
  空桶补零、`key`（完整时间）与 `label`（短标签）都由后端给，`totals` 后端统一算好，
  前端不要自己再按桶求和。管理后台页面 `/admin/speech-stats`「语音统计」（`ui/b/src/pages/speech/
  SpeechStatsPage.vue`，路由在 `ui/b/config/routes.ts`）：4 个 StatCard + 柱状图 + 明细表 +
  CSV 导出；预计费用按 DeepSeek 限时价 0.39 元/小时由计费秒数估算，**只是展示，不是计费**。
- **分桶必须按本地时区在 Go 里做**：`Location` 默认 `time.Local`（容器 `TZ=Asia/Shanghai`），
  记录时间先 `.In(loc)` 再按 `2006-01-02 15:00` / `2006-01-02` / `2006-01` / `2006` 分桶；
  **不能用 UTC 或 SQLite `date(created_at)`**（北京时间 0–8 点会落错天）。SQL 取数用
  `created_at >= start` 时多取 48 小时冗余，避免带时区偏移的文本比较漏掉边界行；窗口外
  由 Go 的桶键映射自然丢弃。
- **测试**：`internal/speech` 覆盖 WAV 校验边界、Ogg 透传、上游状态码 / 超时 / 未配置；
  `service_test.go` 的配套 `stats_test.go` 覆盖计费秒数进位、四粒度窗口 / 边界 / 时区 / 多用户 /
  非法粒度 / 未装配 DB；`apis/c/speech_test.go` 覆盖 multipart、错误文案与成功记账 / 失败不记账；
  `apis/b/speech_test.go` 覆盖统计接口与错误映射；`apis/b/settings_test.go` 覆盖语音 Key 加密
  落库、掩码回显、空白不覆盖、与检索 Key 互不影响；Playwright 用 Chromium fake media
  （`--use-fake-device-for-media-stream --use-fake-ui-for-media-stream`）验证按住说话全流程：
  鼠标/键盘/真实触摸（CDP `Input.dispatchTouchEvent`）按住→松开插入、上滑取消不上传、滑回恢复、
  太短提示、识别中取消、错误复位、WAV 16k 单声道校验与未配置隐藏入口；语音模式还覆盖「输入框被大按钮
  覆盖 / 发送按钮隐藏 / 转写成功自动切回文字并恢复光标 / 切回文字恢复光标」；并验证 PC 上下文
  （非触屏）不显示语音入口、不请求 `/c/speech/config`；以及语音统计页四粒度切换 /
  桶数 / 数值 / CSV 导出。声波用 Chromium fake media（`--use-fake-device-for-media-stream`）验证：
  按住后 21 根 `.voice-wave-bar` 的 `scaleY` 随音频变化（非恒定）、`--voice-level` 有起伏；
  上滑进入取消区后 `.voice-wave` 带 `is-cancel`、文案变「松开 取消」、松手不上传；
  正常按住松手仍完成转写，页面无报错。另验证点击话筒会先调用 `getUserMedia`（fake media 下
  无需按住即完成授权），授权被拒时留在文字模式并提示、不进入语音模式；允许后按住说话正常。

### 7.2.15 手机端 / PWA 布局与输入区（对齐 DeepSeek 手机网页）

- **输入框贴底是默认布局**：`ChatLayout` 是 `100dvh` 的 flex 壳；会话页 `ChatSessionPage` 是
  `.messages-scroll`（`flex:1; overflow-y:auto`）在上 + `.composer-dock`（`flex:0 0 auto`）贴底，
  `.chat-content` 必须 `min-height: 0; overflow: hidden`，否则消息区会把输入框顶出屏幕。
- **空态页（`ChatEmptyPage`）**：`.chat-empty` 是 `height:100%` flex column；`.empty-main`
  （`flex:1; min-height:0; overflow-y:auto`）承载 `.empty-hero` 并**上下居中**（Logo 56px + 标题 +
  副标题），`.empty-dock`（`flex:0 0 auto`）放输入框贴底。不要再把输入框和 hero 一起放进滚动流
  ——那样手机上输入框会悬在屏幕上半部、下方大片空白。底部留白必须带
  `env(safe-area-inset-bottom)`（`index.html` 是 `viewport-fit=cover`）。
- **移动端输入区样式（`Composer.vue` `@media (max-width:768px)`）**：对齐 DeepSeek 手机网页的
  大圆角白卡片——`.composer-box` `border-radius:24px`、柔和阴影（`0 6px 22px rgba(16,24,40,.08)`）、
  `padding:13px 12px 9px`；`.composer-input` 16px 字号（防 iOS 聚焦放大）；`.icon-btn` 34×34、
  `.send-btn` 36×36（手机触控别用 30px 小图标）；模型选择器 `@media (max-width:640px)` 宽 116px、
  高 32px；按住说话大按钮保持 100% 宽、52px 高、圆角 16px。底部 `.disclaimer` 10px 居中。
- **用户消息气泡**：用浅品牌蓝 `--dt-brand-soft`（不是灰底 `--dt-hover`），圆角 16px、手机端
  14px 字号——DeepSeek 手机网页的标志性观感；深色模式由同一品牌令牌自动适配。
- **顶栏（`ChatTopbar.vue`）**：`@media (max-width:640px)` 的 padding 必须保留
  `env(safe-area-inset-top/right/left)`（之前写成 `padding: 0 12px` 会把刘海/灵动岛安全区清零，
  顶栏会顶进状态栏）；同时隐藏 `.more-btn`、标题 15px、底边线用 `--dt-line-soft`，保持紧凑。
- **整页锁死、不可拖动（PWA 像原生 App 一样固定，2026-12-22）**：`styles/global.css` 里
  `html, body, #app` 必须 `height:100%; overflow:hidden; overscroll-behavior:none`，
  **不要再写 `@media (max-width:768px) { body { overflow:auto } }`**——之前就是它在 PWA 里让
  非滚动区域（顶栏、Logo、输入框卡片）一拖动整页就跟着位移/回弹。`utils/viewportLock.ts` 的
  `lockPageDrag()` 在 `main.ts` 捕获阶段拦 `touchmove`：只有落点在**真正可滚动的容器**
  （`overflow-y/x` 为 `auto/scroll/overlay` 且 `scrollHeight > clientHeight` /
  `scrollWidth > clientWidth`）或输入控件时才放行原生滚动，其余 `preventDefault()`。
  判定必须看「内容真的溢出」而不是只看 `overflow:auto`，否则空态页（`.empty-main` 内容不溢出）
  仍会被放行；只拦 `touchmove`，不要拦 `touchstart`/`pointer*`，否则侧栏边缘滑出、按住说话、
  按钮点击都会坏。CSS 管根滚动链，JS 兜 iOS WebView 的橡皮筋回弹。
- **每个页面自己负责滚动**：外层 `.chat-content` 是 `overflow:hidden`，挂在 ChatLayout 下的列表页
  （`tasks-page` / `personal-page` / `store-page` / `memory-page`）必须
  `height:100%; overflow-y:auto; overscroll-behavior:contain`；`MemoryPage` 之前漏了这三条，
  长列表被直接裁掉滚不到底。`ChatEmptyPage .empty-main`、`ChatSidebar .history/.collapsed-body`、
  `AppPanel` 列表、`ThinkingPanel .thinking-content` 都要 `overscroll-behavior: contain`。
  `AuthLayout` 的 `.auth-shell` 自己成为滚动容器（`height:100%; overflow-y:auto;
  overscroll-behavior:contain`），否则根容器锁死后小屏/键盘弹起时登录表单会被裁掉；
  `SharePage` 原本就是独立滚动容器。
- **测试**：Playwright 手机触屏上下文断言空态 `.empty-dock` 底边 == 视口高、`.empty-hero` 中心与
  `.empty-main` 中心 ±2px、输入卡片 `border-radius:24px` + 有阴影；会话页 `.composer-dock` 贴底、
  `.messages-scroll` 底边接 dock 顶边、用户气泡 `rgb(238, 242, 255)` / 16px；同时验证语音模式大按钮
  在新卡片里仍可按住转写；桌面空态与深色模式各截一张检查。固定视口另用 CDP 触摸断言：
  根元素 `overflow:hidden` / `overscroll-behavior:none`、文档 `scrollHeight == clientHeight`；
  拖顶栏/Logo/输入框卡片时 `touchmove.defaultPrevented === true` 且页面位置不变；拖消息列表与
  记忆页时 `defaultPrevented === false` 且内部 `scrollTop` 真的变化；侧栏边缘滑出与按住说话
  在 `lockPageDrag()` 启用后仍正常；`/memory` 长列表可滚到底、`/login` 矮窗口可滚到提交按钮。

### 7.2.16 思考强度路由（reasoning_effort，2026-12-30）

- **OpenAI 兼容模式下，DeepSeek V4.1 的 `reasoning_effort` 只认 `none / low / high / max`**：
  `none` 关闭思考，其余档位开启思考；**省略该字段时默认开启思考且按 high 执行**
  （`medium` 会被上游映射成 `high`、`minimal`→`low`、`xhigh`→`high`、`ultra`→`max`）。
  所以「关闭思考」必须**显式发送 `none`**，不能靠省略字段——这是切换 OpenAI 协议后最关键的坑。
- `provider.ResolveReasoningEffort(deepThinking, effort)` 统一归一档位：`deepThinking=false` 一律
  `none`；Chat Completions 写 `reasoning_effort`，Responses 写 `reasoning.effort`。
  **标题生成、长期记忆提取、检索路由、上下文压缩、思考强度路由器**等辅助调用都传 `deepThinking=false`，
  过去省略字段在 OpenAI 模式下会隐性按 high 思考（拖慢首字、浪费 token），现在都被显式关闭。
  （Anthropic 适配器仍走 `thinking` 开关 + `budget_tokens`，不读取 low/high/max；要按档位生效必须用
  OpenAI 兼容的 `chat` / `responses` 协议。）
- **主回答的档位由 `chat.Service.routeReasoning` 决定**：路由器自己也是 `deepThinking=false` +
  `reasoning_effort=none`（不要给它开思考，也不要改成省略字段）；只带最近
  `routerHistoryMessages=4` 条 user/assistant 文本（每条截断到 `routerHistoryRunes=800`），
  不再把系统提示、技能、摘要和整段历史发给路由器；首字节超时 2s、总超时 3s，失败或输出不可解析时
  回退 `upstream.reasoning_effort`（默认 `high`）。
- **路由器输入必须折叠成一条 user 消息**（`buildRouterInput`：「最近对话（仅作背景）+ 当前问题 +
  只输出等级」），不要把历史按多轮 `messages` 原样下发：模型看到「用户问 + 助手答」的上下文会顺着
  继续回答当前问题（实测多轮后路由器直接输出 SSE 讲解，只能被 `max_tokens=16` 截断并回退）。
  角色上不要给路由器留 assistant 轮。
- 路由结果 `none/low/high/max` 原样传给主请求；`none` 时 `effectiveThinking=false`、不产生
  reasoning 事件。**不要再把 `none` 强制改成 `low`，也不要用 `medium`**（等于 high）。
  `meta.deep_thinking` 在路由前发出、固定为 true，前端不使用；本轮是否思考以是否收到 `reasoning`
  事件为准。
- `upstream.reasoning_effort` 只是路由失败 / 本轮没有文字可路由（如纯图片）时的兜底档位，
  不是用户开关；不要把它重新做成「始终发送的固定强度」。
- **不要改成「本地规则判断思考强度」**：用户明确要求保留模型判定（2026-12-30），
  优化只做在「路由器显式关思考 + 缩短路由输入 + 超时收敛」上。
- **测试**：`internal/provider/reasoning_test.go` 覆盖档位归一以及 chat / responses 请求体是否
  显式带 `none`/档位；`internal/chat/reasoning_route_test.go` 覆盖路由输出解析、历史裁剪、
  路由器请求 `reasoning_effort=none`、失败回退与超时上界。

### 7.3 小程序 WebSocket

`/api/v1/c/ws`，帧格式 `{type, ...}`：`send / stop / interject`。**`ws.send(frame)` 内部已经 `JSON.stringify`，调用方必须传对象，不能传字符串**（否则服务端解析失败直接断连）。

### 7.4 上游协议适配

每家厂商在 `provider.api_style` 三选一：

| api_style | 请求路径 | 鉴权 |
| --- | --- | --- |
| `chat` | `{base}/chat/completions` | `Authorization: Bearer` |
| `responses` | `{base}/responses` | `Authorization: Bearer` |
| `anthropic` | `{base}/v1/messages` | `x-api-key` + `anthropic-version: 2023-06-01` |

适配器在 `internal/provider/{upstream,responses,anthropic}.go`，统一产出 `StreamEvent{content|reasoning}`、`[]ToolCall`、`CompletionUsage{PromptTokens, CompletionTokens, CachedTokens}`。新增协议请复用这套中间表示，不要在业务层分支。

### 7.5 联网检索

后台「联网检索来源」三选一（`setting.search_provider`）：

- `self`：自建引擎，当前只启用 **bing（主）+ 360（次）** 两个，配置在 `configs/app.yaml` 的 `web_search.engines`。
  **搜索引擎结果页先走普通 HTTP，拿不到可解析结果才回退浏览器**（Obscura CLI → MCP 浏览器）；
  文章正文（`urls` 抓取）仍走 **Obscura CLI → 普通 HTTP → MCP 浏览器**，MCP 很慢（导航要等 5s），连续失败 3 次熔断 10 分钟。
- 为什么结果页 HTTP 优先：实测 Bing 结果页用普通 HTTP **0.34s** 拿到、9–20 条 `li.b_algo` 可直接解析；
  而 Obscura 每次抓取都要起一个浏览器内核，bing 3.1s / sogou 4.1s / baidu 10.7s，4 条 query × 4 引擎
  并发时 16 个内核抢 2 核，单进程拖到 6–8s，整轮 `web_search` 中位数 **4.7s**。HTTP 优先后单次约 0.4–0.8s。
- 已从引擎表移除（实测都不适合本机）：`zhihu`（HTTP 0B / obscura 只回 678B 反爬页）、
  `baidu`（obscura 10.7s 必超引擎预算，HTTP 被拦）、`sogou`（HTTP 是 4.8KB 验证页，只能 obscura 4.1s）。
  国内不可达的 DuckDuckGo / Brave / Startpage / Yandex 等不要加回来。
- **360 有反爬限流**：连续请求几次后返回「访问异常页面」（2.7KB，无 `li.res-list`），解析为空就放弃、
  由 bing 兜底；**不要重试**，越重试被限越久。`parse360` 取 `h3.res-title a` 的 `data-mdurl` 当真实地址
  （`href` 是 so.com 跳转链），没有时退回 `href`。
- `deepseek`：官方 `/v1/tools/search` 与 `/v1/tools/fetch`，按次计费。
- `builtin`：模型内置 `deepseek_web_search`（按 token 计费），此时不注册本地 `web_search` 工具，二者不能混用。

预算：引擎单次 6s（`EngineBudget`）、文章页 15s（上限 30s）、**拿到第一个成功结果后最多再等 0.8s**
（`EarlyReturnAfter`，从第一个成功结果起算，慢引擎不再拖住整轮）、单次抓页 8s、每轮最多 4 次 `web_search`。
抓页失败**不提示用户**，直接用已收集的标题/摘要作答。

### 7.6 超时语义

后台「生成超时」（10–300s，生产 180）是**空闲超时**：只要流里有数据（含 `: keep-alive` 注释行）就重置计时，连续 N 秒没有任何字节才中止。不要把它改回「首字节超时」。

### 7.7.1 套餐（plans）与「无限版」

- **套餐以 `plans` 表为唯一真相**：`free / pro / ultimate / unlimited`。`users.plan` 存的就是 `plans.code`。
- **`limit = 0` 表示不限**：`billing.Check` 里只有 `limit > 0` 才拦截，`SpendLimitCents > 0` 同理。
  所以「无限版」是四条上限全 0，而不是一个特殊分支。
- **坑（真实故障）**：`users.plan` 曾有 `unlimited`，但 `plans` 表只种了 `free/pro/ultimate`，
  `PlanByCode` 找不到就**静默回退免费版**，于是「无限版」被套上 200 次/月，用户聊到第 237 次直接被拒。
  现在：① `unlimited` 落库；② 回退时 `slog.Warn` 留痕；③ 切套餐用 `PlanExists` 校验编码真实存在。
- **不要用 `oneof` 硬编码套餐编码**（历史 bug：`oneof=free pro team unlimited` 与表里的
  `free pro ultimate` 漂移，导致「旗舰版」选不了、`team/unlimited` 存进去却查不到）。

### 7.7 计费

`billing.CostMilliCentsCached(input, cached, output, priceInput, priceCached, priceOutput)`，单价为**元 / 百万 token**，内部单位 1 元 = 100000 milli-cents。缓存命中的 token 单独计价，三家上游字段不同：`prompt_cache_hit_tokens`、`prompt_tokens_details.cached_tokens`、`input_tokens_details.cached_tokens`、`cache_read_input_tokens`。

### 7.8 安全与签名

写请求（POST/PUT/PATCH/DELETE）需签名：`X-DT-Ts / Nonce / Key / Sign`，规范串 `METHOD\nPATH\nSORTED_QUERY\nSHA256(BODY)\nTS\nNONCE`。生产 `DEEPTALK_SIGN_MODE=enforce`。客户端密钥来自 `GET /c/auth/sign-key`，**签名失败会自动刷新密钥并重试一次**。GET/HEAD/OPTIONS 与 multipart 上传跳过签名。

### 7.9 SSH MCP（远端运维能力）

`internal/sshmcp` 是一个**独立 MCP server**，由主程序以 `deeptalk ssh-mcp` 子命令启动（stdio 传输），与主服务解耦。

- **只做 SSH**：不执行本机命令、不读写本机文件；命令全部在远端执行。
- **每用户一把密钥**：`<data>/ssh/<owner>/id_rsa`（RSA 4096，0600），首次使用自动生成，`ssh_public_key` 返回 authorized_keys 行与 SHA256 指纹。
- **主机指纹 TOFU**：首次连接写入 `<owner>/known_hosts`，之后不一致直接拒绝（可能中间人）。
- **会话归属校验**：会话绑定 owner，A 用户的 session_id 在 B 用户下直接报错。
- 工具：`ssh_public_key` / `ssh_connect`（host、port、username、可选 workdir）/ `ssh_exec`（默认 60s、上限 300s，输出 200KB 截断）/ `ssh_disconnect` / `ssh_sessions` / `ssh_key_removal`。
- **任务收尾必须提醒删公钥**：`ssh_disconnect` 返回 `cleanup`（message、public_key、fingerprint、可直接执行的 `sed` 命令、ask），模型要原样转达给用户；`ssh_key_removal` 可随时单独取这份说明。
- `workdir` 只是「每条命令前先 cd」的便利，**不是安全边界**；要硬隔离请给目标机上的专用低权限用户。
- `owner` 由宿主注入，模型不要自己设置；接入聊天时必须在服务端覆盖该字段（`runExternalTool` 会覆盖式写入）。
- **接入方式**：`bootstrap/mcp.go` 用 `os.Executable() + ssh-mcp` 起子进程，数据目录与主服务一致；`chat.Config.ToolClient` 把工具交给模型。SSH 与浏览器两个 MCP **互相独立**，obscura 缺失不影响 SSH。
- 开关：`configs/app.yaml` 的 `mcp.ssh.enabled`（默认 true），`mcp.ssh.timeout_sec` 默认 120。
- **密钥目录属主**：容器以 `uid=10001` 运行，`<data>/ssh` 必须是 10001 所有（宿主机 `chown -R 10001:10001 /srv/deeptalk/data/ssh`），否则启动日志会报 `ssh key dir is not writable`，模型侧表现为 `ssh_public_key` 权限错误。

---

## 8. 代码约定

- **注释用中文**，导出的类型、函数、关键分支都要有说明；前端同理。不要写「永真」注释。
- **大结构体在列表/循环里传指针**：`Message`(248B)、`Provider`(272B)、`Model`(200B)、`User`(248B)、`Conversation`(176B)、`Plan`(152B)、`Memo`/`Attachment`(120B) 这类映射到响应时传 `*T`，循环用 `for i := range items { f(&items[i]) }`。**不要为指针而指针**：单次请求内传值、小结构体（<100B）、只读的 DTO 保持值传递；实测 200 条消息的拷贝差异只有 ~6ns，收益来自约定统一而不是极致性能。
- **传指针的函数不得改写入参**（响应层只读）。
- **不要用 `map[string]any` 当形参**：部分更新一律传结构体（`chat.MessageUpdate` / `chat.ConversationUpdate` / `user.LoginSuccess` / `chat.ShareUpdate`），字段用指针表示「不改」。只有三类可以用 map：HTTP header、环境变量、第三方/MCP 的动态 JSON 载荷。
- **`internal/<模块>/model.go` 只放三样东西**：GORM 结构体、`Migrate`、`dal*` 数据访问函数。业务判断、默认值、限流、额度换算等一律放 `service.go`；Service 类型与 `NewService` 也在 `service.go`。
- 后端分层：控制器只做参数校验与编排，业务放 `internal/<模块>`；`apis/requests` 与 `apis/responses` **按业务域分文件**（auth/conversation/provider/model/user/plan/settings/overview/usage），不要堆回单文件。
- 所有管理操作写审计：`recordAudit(c, h.audits, "user.delete", "user", id, "…")`。
- 前端请求一律走 `@deeptalk/shared/request.ts`（含签名与自愈），不要自己 `fetch`。
- 颜色一律用主题令牌 `--dt-*`，不允许在组件里写死十六进制；深色靠 `prefers-color-scheme` + 令牌，写死会导致深色下白底白字。
- 列表数据更新要用 `splice` 就地替换，**不要给 `run.messages` 赋新数组**（`messages.value` 持有原数组引用，赋值会让界面渲染旧数据）。
- ant-design-vue 的 `Modal.confirm` 返回控制器**不是 Promise**，必须用 `onOk/onCancel` 包一层 Promise 再 `await`，否则确认框形同虚设（曾导致「点删除直接删库」）。

### 8.1 请求 / 响应契约（硬性规则）

- **响应必须是命名 struct，禁止 `gin.H` / `map[string]any` / 匿名 struct**。
  每个响应一个文件：`apis/responses/<名词>_response.go`，结构体叫 `XxxResponse`，
  映射函数 `NewXxxResponse` 同文件。通用形状复用 `responses.OKResponse`（`{"ok":true}`）。
- **每个请求一个文件、自带 Bind**：`apis/requests/<动词>_<名词>_request.go`，
  结构体 `XxxRequest` + `func (r *XxxRequest) Bind(c *gin.Context) error`。
  禁止把多个请求塞进 `requests.go` 这类聚合文件。
- **字段注释要写清含义、单位、取值范围**，导出标识符的注释以标识符名开头。
- **业务层不接 HTTP Request**：控制器把 `XxxRequest` 转成 `internal/<模块>` 的
  `XxxInput` / `XxxQuery` 再调 Service；Service 不 import `apis/*`。
- **改结构体时 JSON 键名一律不许变**：前端按现有键名读取，改键等于改契约。
  新增字段用 `omitempty`，删除字段必须同步前端。
- **响应里不要塞零值陷阱**：时间用 `*time.Time` + `omitempty`，
  否则 `time.Time` 零值会序列化成 `0001-01-01T00:00:00Z`，前端会当真实时间显示。
- 错误映射放控制器：业务 `ErrXxx` 用 `errors.Is` 映射成对应 `CodeXxx` 与可读文案，
  不要一律回「操作失败」。

---

## 9. 已知坑（都踩过，别再踩）

| 坑 | 后果 | 正确做法 |
| --- | --- | --- |
| `await Modal.confirm(...)` | 不等用户确认就执行 | 包 Promise + `onOk/onCancel` |
| 给列表 ref 赋新数组 | 界面不刷新 | `splice(0, len, ...next)` |
| `chatSocket.send(JSON.stringify(x))` | 双重编码，服务端断连 | 传对象 |
| `.nvue` 默认 `flex-direction: column` | 横向工具条竖排 | 显式 `row` |
| `.nvue` 用 `open-type="chooseAvatar"` / `type="nickname"` / `@click.stop` / `env()` | 整页白屏，无报错 | 用 `uni.chooseImage`、普通 input、固定 padding |
| 深色下写死浅色背景 | 白底白字（表头、行内代码） | 深色覆盖放样式表**末尾**并用令牌；`code:not(.hljs)` 保持 specificity |
| 首字节超时 | 慢模型边想边搜被误杀 | 用空闲超时 |
| 搜索引擎结果页也走 Obscura（4 引擎全开） | 每条 query 起 4 个浏览器内核，4 条 query 16 个抢 2 核，单次搜索 4.7s | 结果页优先普通 HTTP（Bing 0.35s 可解析），拿不到再回退浏览器；只留 HTTP 可解析的引擎 |
| 保留 zhihu / baidu / sogou 当引擎 | zhihu 只回 678B 反爬页、baidu 单次 10.7s 必超预算、sogou HTTP 被验证页拦 | 实测后删除，只留 bing + 360 |
| 给 360 反爬页重试 | 越重试「访问异常页面」限得越久 | 解析为空直接放弃，由其它引擎兜底；`parse360` 用 `data-mdurl` 取真实地址 |
| MCP 浏览器优先 | 每次检索白等 5s | CLI → HTTP → MCP |
| 抓页失败弹提示 | 噪音，且当时已有可用结果 | 只写日志，用摘要作答 |
| 模型被删后压缩上下文 | `model not found`，压缩长期失败 | 回退默认模型 |
| 路由重复注册 | 测试 panic | 新增路由前先 grep |
| 在同一个 `bash -c` 里 `pkill -f <模式>` | 杀掉自己 | 用脚本文件或按 PID 杀 |
| 公钥长期留在目标机 | 等于一把长期钥匙 | 断开时把 cleanup 提醒转达给用户 |
| 把 SSH MCP 的启动写在浏览器 MCP 失败路径之后 | obscura 缺失时 SSH 一起被跳过 | 两个 MCP 独立启动（`defer a.startSSHMCP`） |
| 宿主机 root 手工建 `<data>/ssh` | 容器 uid 10001 无法写入，工具全报权限错误 | `chown -R 10001:10001 <data>/ssh` |
| 同一会话并发发起两次 `/stream` | 两条流交错写库，出现重复用户消息与助手消息 | 控制器先查 `run.active()` 再 `hub.start`，第二个请求回 409 |
| 先 `hub.start` 再判断是否已在生成 | 旧 run 被 finish，第二个请求又立刻结束，客户端拿到空响应 | 判断必须在 `hub.start` 之前 |
| 登录失败次数用「读-改-写」累加 | 并发爆破每次读到同一个旧值，永远到不了锁定阈值 | 单条 `UPDATE ... failed_attempts + 1` 原子自增并判定锁定 |
| 登录成功用 `Save(user)` 整行写回 | 覆盖并发累加中的 `used_tokens` | 只 `Updates` 登录相关列 |
| 「第一个注册/首登的人当管理员」 | 删掉管理员后下一个人自动提权 | 管理员只由迁移创建或后台授予 |
| A2UI 卡片按钮点了没反应 | `MessageProcessor` 没传 action 回调，动作被丢弃 | 回调 → emit → 冒泡 → `chat.send(..., {uiAction})`，请求体带 `ui_action` |
| 往 A2UI 组件的 shadowRoot 注入样式 | 组件没有 shadowRoot，注入到空树，样式完全不生效 | 在 `<style scoped>` 里用 `:deep()` 覆盖（组件在 light DOM） |
| A2UI 组件树 `children` 漏了按钮自身 | 按钮不渲染，只有文字 | `children` 要写组件 id（`btn`），不是它的文字节点（`btn_text`） |
| 把允许含 `/` 的键名拼进 URL 路径 | `%2F` 被 Gin 按解码后的 Path 拆段，接口直接 404 | 改用 `?key=` 查询参数（query 也参与签名） |
| 在容器里用 `127.0.0.1:9824` 连 deepapps | 连到 deeptalk 自己，工具全部失败且报错莫名 | 用 `host.docker.internal`，compose 加 `extra_hosts: host-gateway` |
| `app_deploy` 的调用超时按普通工具设成 30 秒 | 部署没完就判超时，用户看到失败但容器其实起来了 | 调用超时 ≥300 秒；握手超时单独设 5 秒 |
| 把 deepapps 的 `success=false` 当成工具异常 | 模型自己编失败原因，用户被误导 | 它是正常返回，原样转述 `log_tail` |
| 把风格记忆混进普通事实里 | 模型当成一条资料，回答照样长篇大论 | `style` 单独成段、放在事实**之前**，写成「照着做但不要说」的行为口径 |
| 让模型自由揣测人格 | 写出一堆「理性、内向」的形容词，还会越推越离谱 | 只记有证据的可执行风格指令，禁止人格/心理/价值观判断，条目单独封顶 12 条 |
| 记忆开关合并成一个 | 用户想「继续学但这条别带记忆」时无解，只能二选一 | `enabled`（自动学习）与 `inject`（对话注入）分开，两个入口各自独立 |
| 文档附件同时塞进 `image_url` | 把 base64 的 MD/PDF 当图片喂给视觉模型，白烧 token 还可能报错 | `injectImages` 按 `Info.Kind == "image"` 过滤，文档只走 `injectDocuments` |
| 拖拽遮罩用 `dragleave` 直接关闭 | 鼠标划过子元素就闪一下，体验很脏 | 用 `dragDepth` 计数，归零才关 |
| 输入框用 `:value` + 每次 input 回写父组件 | iOS Safari 组词中回灌/重排，候选消失、拼音上不了屏 | 本地 `draft` + 原生 `v-model`，组词中不回写、不改高度，`compositionend` 后再同步 |
| Enter 守卫只认 `isComposing` | Safari 确认候选的 keydown 在 compositionend 之后且 isComposing=false，回车被当成发送/换行 | 同时看 `composing` 标志与 `keyCode === 229`；失焦复位组词标志 |
| iOS 粘贴后不管焦点 | 粘贴后输入框悄悄失焦，键盘还在却打不出字（中文尤甚），严重时整页按钮点不动 | 仅当粘贴前聚焦、粘贴后失焦时恢复焦点与光标（放到插入后位置） |
| 用户点 iOS 27 键盘上方「从…粘贴」候选后中文输入法失效 | 键盘还是拼音但只能打出英文/原始拼音字母（Safari 与 PWA 都复现，系统 bug） | 让用户长按输入框走编辑菜单的「粘贴」；已坏时刷新/切换键盘语言/回主屏；页面层拦截粘贴也已试过无效（`e75eacb` 回退），别再试 |
| 浏览器录音直接上传 MediaRecorder 产物 | Safari 是 mp4/aac、Chrome 是 webm/opus，DeepSeek ASR 只收 WAV/Ogg Opus，服务端无 ffmpeg 会直接 400 | 浏览器内 WebAudio 解码 → 16 kHz 单声道 16 位 WAV 再 multipart 上传；服务端二次校验 WAV 头 |
| 语音 Key 与联网检索 Key 共用/回退 | 两项用途与计费不同，改一个连带影响另一个 | 独立 `speech_deepseek_key`，后台单独配置、掩码回显、加密入库 |
| 录音/识别中允许发送或 Enter 触发发送 | 半截内容发出去，或与转写结果抢输入框 | `canSend` 与 Enter 守卫都要求 `voicePhase === 'idle'` |
| 语音按钮用 `@click` 切换「开始/结束」 | 移动端不是按住说话，无法上滑取消（用户明确要微信式） | `pointerdown` 开始、window 级 `pointermove/up/cancel` 判定上滑 60px 取消、松开转文字；键盘空格/回车按住 |
| 只在按钮上监听 `pointerup` / 不捕获指针 | 手指滑出按钮或遮罩盖住按钮后收不到松开，麦克风一直开着 | `setPointerCapture` + window 监听；`pointercancel` 与窗口 `blur` 也取消；`touch-action:none` 防滚动打断 |
| 语音遮罩让整个屏幕拦截点击 | 识别中无法取消、或按住时滑动触发页面滚动 | 遮罩容器 `pointer-events: none`、HUD 面板 `auto`；录音期 `touch-action:none`；识别中「取消识别」按钮可点 |
| 把 C 端「模型选不了」当 bug | 其实是后台给该用户指定了模型（`pinned_model_id>0`），旧界面是灰色禁用下拉框，手机看不到原因 | 后台「用户管理 → 使用的模型」选「跟随平台默认」取消指定；C 端锁定态改成带锁按钮 + 点击 toast 说明 |
| 语音只做一个小麦克风图标 | 图标太小、找不到「按住说话」；微信用户预期是覆盖输入框的整块按钮 | 工具栏麦克风按钮切换语音模式，输入框被 100% 宽、52px 高的「按住 说话」大按钮替换；成功转写自动切回文字框 |
| 语音模式仍显示发送按钮 / 输入框 | 两种模式叠在一起、布局奇怪，用户不知道按哪里说话 | 语音模式隐藏 textarea 与发送按钮（停止生成仍保留）；`canSend` 检查 `!voiceMode`；切回时恢复输入框与光标 |
| 用窗口宽度判断是否显示语音输入 | 手机横屏（>768）语音入口消失、PC 窄窗口又冒出麦克风 | 按主指针判断 `matchMedia('(pointer: coarse)')`：触屏才显示，PC 端不显示也不拉 `/c/speech/config` |
| 空态页把输入框跟 Logo 一起放进滚动流 | 手机上输入框悬在屏幕上半部、下方大片空白，不像 DeepSeek 手机网页 | `.chat-empty` flex column：`.empty-main` flex:1 居中 Logo/问候，`.empty-dock` 贴底并留 `safe-area-inset-bottom` |
| `@media (max-width:640px)` 把顶栏 padding 覆盖成 `0 12px` | 丢掉 `env(safe-area-inset-top)`，PWA 里顶栏顶进刘海/状态栏 | 移动端 padding 保留 `env(safe-area-inset-top/right/left)` |
| 手机端继续用 30px 小图标与 14px 圆角输入框 | 和 DeepSeek 手机网页相比显得局促、按钮难按 | 移动端输入卡片 24px 圆角 + 柔和阴影，工具按钮 34px、发送 36px，模型选择器 32px 高 |
| 用户消息气泡用灰底 | 与 DeepSeek 的浅蓝气泡观感不一致 | 用 `--dt-brand-soft` 背景 + 16px 圆角，随主题令牌适配深色 |
| `speech.Usage` 不写 `TableName()` | GORM 默认表名是泛化的 `usages`，将来容易与其它模块撞名 | 固定 `speech_usages`；迁移挂在 `bootstrap/database.go` |
| 语音统计用 UTC 或 SQLite `date(created_at)` 分天 | 北京时间 0–8 点的记录落到前一天/前一月 | 用 `Location`（默认 `time.Local`，容器 TZ=Asia/Shanghai）在 Go 里按本地时间分桶；SQL 多取 48 小时冗余防文本比较漏边界 |
| 失败 / 取消的语音请求也记入用量 | 与 DeepSeek 计费口径不一致（失败不计费），预计费用虚高 | 只在 `Transcribe` 成功后 `RecordUsage`；失败只报错不记账 |
| 语音统计页面自己用桶加总或空桶不补零 | 图表与合计口径不一致、没数据的时段看起来缺失 | 后端补零并返回 `totals`，前端只展示与换算费用 |
| nginx 给应用响应 `add_header Access-Control-Allow-Origin` | 网关自己也发一份，两个 ACAO 浏览器直接判 CORS 失败（`200` 但 `CORS error`） | 先 `proxy_hide_header Access-Control-Allow-Origin;` 屏蔽上游的，再 add_header，保证只有一份 |
| 沙箱 iframe 里应用发 POST/PUT/DELETE 全部失败 | opaque origin 会先发 OPTIONS 预检，deepapps 网关对 OPTIONS 回 **501**，请求卡在预检 | nginx 的 `/apps/` 里直接应答 OPTIONS（204 + CORS 头），并给真实响应加 `add_header Access-Control-Allow-Origin '*' always`（`always` 不能省，否则 4xx 响应没有该头） |
| 应用面板常驻挂载（不写 `v-if`） | 关闭时也白占 480px，顶栏按钮被挤到中间 | `v-if="appPanel.open"` 才渲染 |
| 640px 以下只做顶栏图标入口 | 手机上图标被 `display:none`，用户没有入口 | 头像菜单也放一项「应用面板」 |
| 把 `Store` 同时塞进 `chat.Config` 和 `Deps` 时只改了一处 | chat 拿到 nil 工具报「未启用」，或 router 拿到 nil 直接 panic（`Service.List(0x0)`） | 两个字面量都要有；nil 指针 panic 的栈会直接指到 `internal/store.(*Service)` |
| 定时任务只在专用会话里跑，结果不回原对话 | 用户在原对话看不到执行痕迹，以为任务没生效 | 每轮结束 `DeliverResult` 往原会话追加一条带标识的助手消息 |
| 套餐编码用 `oneof` 硬编码，与 `plans` 表漂移 | 「旗舰版」选不了；`team/unlimited` 能存进库但查不到，计费静默回退免费版 | 套餐以表为准，切套餐用 `PlanExists` 校验；`limit=0` 表示不限 |
| 生成前失败（额度/模型/合规/附件）只 `return` 不推事件 | 前端收不到 `done`/`error`，显示「网络中断」并无限重连，用户永远等不到答案 | Stream 失败必须 `publish("error", …)` + `publish("done", {status:"error"})`，文案由 `chat.StreamErrorText` 收敛 |
| 「先看应用」只写成独立小节 | 模型可以整段跳过，问「花了多少」照样凭印象编 | 做成回答原则清单的第 14 条，紧跟 systemPrompt |
| 「应用是数据源」写在「应用开发」块里、还排在开发技能之后 | 模型理解成「用户要我做东西时怎么建」，只有把话说得很明白才去查应用 | 拆成 `appDataPrompt` 放在技能之前，开发说明 `appPrompt` 留在最后 |
| 技能里写「查询结果 → 直接回答，别建应用」 | 模型把「查自己的数据」当成「直接回答」，凭印象编数字 | 明确区分「别为查一次新建」与「查已有应用要先 app_list」 |
| 应用 MCP 工具与系统工具重名 | 应用的实现顶掉平台能力（如 `app_create`），或工具被静默忽略导致「功能写了调不到」 | 应用工具一律三段 `app_<应用>_<动作>`，`ValidateAppToolName` 校验，撞名留痕 |
| 响应直接写 `gin.H` / 匿名 struct | 契约不可审查、无法生成文档，字段写错编译期发现不了 | 命名 struct 一个文件一个，复用 `responses.OKResponse` |
| 响应里的 `time.Time` 零值 | 序列化成 `0001-01-01T00:00:00Z`，前端当真实时间显示 | 用 `*time.Time` + `omitempty`，零值不上报 |
| 完成条件判定失败当成「已完成」 | 一次上游抖动就把任务永久终止 | 判定失败按未完成处理，下轮继续判 |

---

## 10. 维护规则（必须遵守）

**触发条件**（满足任意一条，就更新本文件）：

1. 新增/删除模块、路由分组、服务或前端页面；
2. 改变数据流（SSE、WS、工具调用、检索链路、计费口径）；
3. 改变构建、测试、发布命令或端口；
4. 新踩到并修好的坑（写进第 9 节，一行说清「现象 → 正确做法」）；
5. 新增环境变量、配置项、后台设置项。

写法要求：**事实、可执行、简短**。能一行说清就别写一段；过时内容立即删除，不做考古。

提交信息用 Conventional Commits：`feat(chat): …` / `fix(admin): …` / `docs(agents): …`，正文说明「为什么」，不要只写「改了什么」。

---

## 11. 文档索引

- `INSTALL.md` — **给 AI 读的部署手册**（两条路线：二进制 + systemd / docker compose，README 直接引用）
- `docs/GETTING-STARTED.md` — **配置与运行教程**（新手从这里开始；含 Docker / docker compose 两种部署方式与自动发布流水线）
- `docs/DEPLOY.md` — 部署脚本、回滚、环境变量
- `docs/requirements/` — 需求地图
- `docs/design/` — 设计稿与小程序包
- `docs/qa/ux/` — 交互测试截图（pwa / admin / uni）
- `docs/qa/regress/` — 回归证据（b / c / c2 / c3）
- `SPEC.md` — 接口与数据模型规范
- `SPEC_v1.1.0.md` — 个人 MCP 与 Skill 的接口契约（v1.0.0 的增补）
- `ChatDemo.md` — 流式交错（思考 ↔ 工具）协议说明
