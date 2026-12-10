# nginx 配置（生产）

这些文件是**生产服务器上真正在用的 nginx 配置**，放仓库里是为了重装时不用凭记忆重建。

| 文件 | 对应服务器路径 |
| --- | --- |
| `deeptalk.peon.top.conf` | `/etc/nginx/conf.d/deeptalk.peon.top.conf` |

## 改动流程

1. 改仓库里的这份；
2. `scp` 到服务器同名路径；
3. `nginx -t` 必须通过；
4. `systemctl reload nginx`。

**不要直接在服务器上改而不回写仓库**——之前 `/apps/` 的 OPTIONS 预检就吃过一次亏：
修复只存在于服务器上，重装就丢。

## `/apps/` 为什么有 OPTIONS 分支

AI 应用跑在右侧面板的 sandbox iframe 里（`allow-scripts allow-forms`，**没有** `allow-same-origin`），
对浏览器来说它的 origin 是 `null`（opaque origin）。这种页面发写请求时，
浏览器会先发 `OPTIONS` 预检。

deepapps 网关对 `OPTIONS` 直接返回 **501 Not Implemented**（直连 9823 复现），
于是应用里所有 POST/PUT/DELETE 都卡在预检，前端表现为「保存失败 / 网络错误」。

所以由 nginx 直接应答预检（204 + CORS 头），并给真实响应补
`Access-Control-Allow-Origin: *`（必须带 `always`，否则 4xx/5xx 响应没有这个头，
应用报错时前端只能看到笼统的网络错误）。

不能改成带 credentials 的方案：应用侧本来就没有 Cookie（opaque origin 读不到）。
