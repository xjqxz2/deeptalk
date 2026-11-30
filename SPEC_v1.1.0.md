# DeepTalk 接口契约 · SPEC v1.1.0（个人 MCP 与 Skill）

> 在 v1.0.0 基础上新增「个人 MCP 服务器」与「个人 Skill」两组能力。
> 全局约定（信封、错误码、鉴权、签名）沿用 `SPEC.md` 第 0 章，本文不重复。

## 1. 需求与设计要点

| 需求 | 实现要点 |
| --- | --- |
| 用户菜单新增入口 | C 端账号菜单加「MCP 与 Skill」，进入独立页面 `/personal` |
| 自己连自己的 MCP | 每条记录绑定 `user_id`，所有读写强制带 `user_id` 过滤，越权返回 1004 |
| 按 MCP 标准连接 | 客户端用官方 Go SDK 的 **Streamable HTTP**（`http`）与 **SSE**（`sse`）两种传输 |
| 仅限个人使用 | 会话级隔离：调用工具时只连当前用户自己启用的服务器 |
| 支持 Skill（.zip） | multipart 上传，解压后取 `SKILL.md`（或任一 `.md`）作为指令正文 |
| 开关 | `enabled` 字段；关闭后不注册工具、不注入提示词 |
| 删除即物理删除 | `DELETE` 直接删行，不做软删除 |
| 免费版配额 | MCP 5 个 / Skill 10 个；专业版及以上不限 |

### 1.1 安全决策（重要）

**不提供 stdio 传输。** stdio 意味着在服务进程内执行用户提交的命令（容器 uid=10001，可读数据库、访问内网），多用户场景等同开放远程代码执行。因此只支持 HTTP 系传输，并对目标地址做 SSRF 校验：

- 只允许 `http` / `https`，生产环境（`env=prod`）只允许 `https`；
- 解析域名后拒绝回环、私有网段、链路本地地址；
- 单次连接与工具发现超时 10 秒。

## 2. 数据模型

### 2.1 personal_mcp_servers（个人 MCP 服务器）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | uint | 主键 |
| user_id | uint | 归属用户，索引，所有查询必带 |
| name | string(64) | 展示名，同一用户内唯一 |
| transport | string(16) | `http`（Streamable HTTP）/ `sse`（旧版 SSE） |
| url | string(512) | 服务端点 |
| headers_json | text | 自定义请求头（JSON 对象字符串，可为空） |
| enabled | bool | 开关，默认 true |
| tool_count | int | 最近一次探测到的工具数 |
| last_error | string(255) | 最近一次连接错误，空表示正常 |
| last_checked_at | time | 最近一次探测时间 |
| created_at / updated_at | time | 时间戳 |

### 2.2 personal_skills（个人 Skill）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | uint | 主键 |
| user_id | uint | 归属用户，索引 |
| name | string(64) | 名称，取 zip 内目录名或 SKILL.md 标题 |
| description | string(255) | 描述（取 front matter 的 description 或首段） |
| content | text | 注入提示词的正文（截断到 20000 字符） |
| file_count | int | zip 内文件数 |
| size_bytes | int64 | 原始 zip 字节数 |
| enabled | bool | 开关，默认 true |
| created_at / updated_at | time | 时间戳 |

## 3. 接口

### 3.1 配额

`GET /api/v1/c/personal/quota`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| mcp_used / mcp_limit | int | 已用 / 上限；`mcp_limit = -1` 表示不限 |
| skill_used / skill_limit | int | 同上 |
| plan | string | 当前套餐 |

### 3.2 MCP 服务器

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/c/personal/mcp` | 列表（按创建时间倒序） |
| POST | `/c/personal/mcp` | 新建 |
| PATCH | `/c/personal/mcp/:id` | 修改（名称 / URL / 传输 / 请求头 / 开关） |
| DELETE | `/c/personal/mcp/:id` | 物理删除 |
| POST | `/c/personal/mcp/:id/test` | 立即探测并返回工具名列表 |

**POST 请求体**

```json
{ "name": "我的天气服务", "url": "https://mcp.example.com/mcp", "transport": "http", "headers": { "Authorization": "Bearer xxx" }, "enabled": true }
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| name | 是 | 1–64 字符，同用户内不可重名 |
| url | 是 | 端点；生产必须 https；拒绝私网地址 |
| transport | 否 | `http`（默认）/ `sse` |
| headers | 否 | 自定义请求头，值最长 512 |
| enabled | 否 | 默认 true |

**响应（单体对象）**

```json
{ "server": { "id": 3, "name": "…", "url": "…", "transport": "http", "enabled": true, "tool_count": 4, "last_error": "", "last_checked_at": "2026-11-30T09:00:00Z", "created_at": "…" } }
```

**错误**：超配额 → 1007「免费版最多添加 5 个 MCP 服务器，升级后可无限添加」；重名 → 1005；非法 URL → 1001。

### 3.3 Skill

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/c/personal/skills` | 列表（正文不下发，只给摘要与长度） |
| POST | `/c/personal/skills` | multipart 上传 `.zip`，字段名 `file` |
| PATCH | `/c/personal/skills/:id` | 开关（`enabled`）与改名（`name`） |
| DELETE | `/c/personal/skills/:id` | 物理删除 |

上传限制：单文件 ≤ 2 MB；zip 内文件数 ≤ 200；必须包含 `SKILL.md` 或任一 `.md`，否则 1001。

### 3.4 对话集成

- **工具**：每轮生成前汇总当前用户 `enabled=true` 的 MCP 服务器工具，与内置工具合并后下发给模型；工具名冲突时跳过后者。
- **提示词**：`enabled=true` 的 Skill 正文以「以下是用户启用的技能说明」注入系统提示，总长上限 20000 字符。
- **失败隔离**：某个 MCP 服务器连接失败只记录 `last_error`，不影响本轮回答与其他工具。

## 4. 验收要点

1. 免费版第 6 个 MCP / 第 11 个 Skill 被拒绝，专业版不限；
2. 用户 A 无法读取、修改、删除用户 B 的任何记录（返回 1004）；
3. 关闭开关后：工具不再出现在模型工具列表、Skill 不再注入；
4. 删除后数据库无残留行；
5. 上传非法 zip（无 .md、超大、路径穿越）全部被拒绝；
6. PWA 与 iPhone 11 宽度下页面可用。
