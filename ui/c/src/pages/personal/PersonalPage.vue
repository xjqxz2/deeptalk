<script setup lang="ts">
/**
 * 个人 MCP 与 Skill 管理页（路由 /personal/mcp 与 /personal/skills，同一个组件两个 Tab）。
 *
 * 说明：
 * - 两个 Tab：「MCP 服务器」与「Skill」，各自顶部展示配额；
 * - MCP 支持新建、编辑、开关、删除与「测试连接」；
 * - Skill 支持 .zip 上传（≤2MB）、开关、改名与删除；
 * - 列表更新一律用 splice 就地替换，不给 ref 赋新数组（本项目约定，避免视图不刷新）；
 * - 删除确认用 Modal.confirm 包 Promise：它返回的是控制器而不是 Promise，
 *   直接 await 会跳过用户确认（本项目踩过的坑）。
 */
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Modal, message } from 'ant-design-vue'
import {
  ApiOutlined,
  DeleteOutlined,
  EditOutlined,
  ExperimentOutlined,
  LinkOutlined,
  PlusOutlined,
  ReloadOutlined,
  UploadOutlined,
  WarningOutlined,
} from '@ant-design/icons-vue'
import { ApiError, formatDate, formatDateTime, formatFileSize } from '@deeptalk/shared'
import type { MCPServerPayload, MCPTransport, PersonalMCPServer, PersonalQuota, PersonalSkill } from '@deeptalk/shared'
import {
  createMCPServer,
  deleteMCPServer,
  deleteSkill,
  fetchPersonalQuota,
  listMCPServers,
  listSkills,
  testMCPServer,
  updateMCPServer,
  updateSkill,
  uploadSkill,
} from '@/services/personal'
import QuotaBar from './QuotaBar.vue'

/** 单个 Skill 包上限 2MB，与服务端一致，先在本地拦一次。 */
const MAX_SKILL_BYTES = 2 * 1024 * 1024

/** 页面滚动容器，用于编辑时把表单滚回顶部。 */
const pageRef = ref<HTMLElement | null>(null)

/** 当前 Tab：mcp = MCP 服务器，skill = Skill。 */
const route = useRoute()
const router = useRouter()

/**
 * 当前 Tab：由路由决定（/personal/mcp 或 /personal/skills），
 * 这样两个菜单入口可以各自直达，刷新和分享链接也能保持。
 */
function tabFromRoute(): string {
  return route.name === 'personal-skills' ? 'skill' : 'mcp'
}
const activeTab = ref(tabFromRoute())

/** 配额快照；加载完成前为 null。 */
const quota = ref<PersonalQuota | null>(null)

/** MCP 服务器列表。 */
const mcpItems = ref<PersonalMCPServer[]>([])
/** Skill 列表。 */
const skillItems = ref<PersonalSkill[]>([])

/** 列表加载中（首次加载时显示骨架文案）。 */
const loading = ref(true)
/** 加载失败提示；非空时页面顶部显示重试卡片。 */
const loadError = ref('')

/** MCP 表单是否展开。 */
const formOpen = ref(false)
/** 正在编辑的 MCP id；0 表示新建。 */
const editingId = ref(0)
/** 正在编辑的记录，用于展示「已配置请求头」等只读信息。 */
const editingServer = ref<PersonalMCPServer | null>(null)
/** 表单提交中。 */
const submitting = ref(false)
/** 表单内的校验 / 接口错误。 */
const formError = ref('')

/** MCP 表单字段。 */
const form = reactive({
  /** 展示名 */
  name: '',
  /** 端点地址 */
  url: '',
  /** 传输方式，默认 Streamable HTTP */
  transport: 'http' as MCPTransport,
  /** 是否启用 */
  enabled: true,
})

/** 一行自定义请求头。 */
interface HeaderRow {
  /** Header 名 */
  key: string
  /** Header 值 */
  value: string
}

/** 请求头草稿行；编辑时为空表示保持原有请求头不变。 */
const headerRows = ref<HeaderRow[]>([])

/** 编辑时是否要清空原有请求头（服务端不回传具体值，只能整体清除）。 */
const clearHeaders = ref(false)

/** 正在测试连接的 MCP id；0 表示空闲。 */
const testingId = ref(0)
/** 正在切换开关的 MCP id。 */
const togglingMCPId = ref(0)
/** 正在切换开关的 Skill id。 */
const togglingSkillId = ref(0)

/** Skill 上传中。 */
const uploading = ref(false)
/** 正在改名的 Skill id；0 表示没有在改名。 */
const renamingId = ref(0)
/** 改名输入框的临时值。 */
const renameValue = ref('')
/** 改名保存中。 */
const renaming = ref(false)

/** MCP 是否已达上限（-1 表示不限）。 */
const mcpFull = computed(() => {
  const snapshot = quota.value
  return Boolean(snapshot && snapshot.mcp_limit >= 0 && snapshot.mcp_used >= snapshot.mcp_limit)
})

/** Skill 是否已达上限（-1 表示不限）。 */
const skillFull = computed(() => {
  const snapshot = quota.value
  return Boolean(snapshot && snapshot.skill_limit >= 0 && snapshot.skill_used >= snapshot.skill_limit)
})

/** 就地替换数组内容：不给 ref 赋新数组，保持原数组引用。 */
function replaceList<T>(target: T[], next: T[]): void {
  target.splice(0, target.length, ...next)
}

/** 把接口错误转成可展示文案。 */
function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  return err instanceof Error && err.message ? err.message : fallback
}

/** 传输方式的展示文案。 */
function transportLabel(transport: MCPTransport): string {
  return transport === 'sse' ? 'SSE' : 'Streamable HTTP'
}

/** 把页面滚回顶部：编辑时表单在列表上方，手机上不滚回去会看不到。 */
function scrollToTop(): void {
  pageRef.value?.scrollTo({ top: 0, behavior: 'smooth' })
}

/** 用返回的最新记录就地更新 MCP 列表。 */
function patchMCPItem(server: PersonalMCPServer): void {
  const index = mcpItems.value.findIndex((item) => item.id === server.id)
  if (index >= 0) mcpItems.value.splice(index, 1, server)
}

/** 用返回的最新记录就地更新 Skill 列表。 */
function patchSkillItem(skill: PersonalSkill): void {
  const index = skillItems.value.findIndex((item) => item.id === skill.id)
  if (index >= 0) skillItems.value.splice(index, 1, skill)
}

/** 只刷新配额；失败不打断主流程，下次操作会再取。 */
async function refreshQuota(): Promise<void> {
  try {
    quota.value = await fetchPersonalQuota()
  } catch {
    // 配额是辅助信息，失败时保留旧值即可，不弹错误打断用户
  }
}

/** 加载配额与两个列表；失败时展示可重试的错误卡片。 */
async function loadAll(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [snapshot, mcp, skills] = await Promise.all([
      fetchPersonalQuota(),
      listMCPServers(),
      listSkills(),
    ])
    quota.value = snapshot
    replaceList(mcpItems.value, mcp.items ?? [])
    replaceList(skillItems.value, skills.items ?? [])
  } catch (err) {
    loadError.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    loading.value = false
  }
}

/** 切换 Tab：只接受两个合法值，避免脏 key；同时同步地址栏。 */
function onTabChange(key: string | number): void {
  const next = key === 'skill' ? 'skill' : 'mcp'
  activeTab.value = next
  const target = next === 'skill' ? 'personal-skills' : 'personal-mcp'
  if (route.name !== target) void router.replace({ name: target })
}

/** 路由变化时（如从菜单再次进入）同步 Tab。 */
watch(
  () => route.name,
  () => {
    activeTab.value = tabFromRoute()
  },
)

/** 打开新建表单。 */
function openCreateForm(): void {
  editingId.value = 0
  editingServer.value = null
  form.name = ''
  form.url = ''
  form.transport = 'http'
  form.enabled = true
  headerRows.value.splice(0, headerRows.value.length, { key: '', value: '' })
  clearHeaders.value = false
  formError.value = ''
  formOpen.value = true
  scrollToTop()
}

/** 打开编辑表单；请求头不回填（服务端只回 has_headers），留空表示保持原值。 */
function openEditForm(server: PersonalMCPServer): void {
  editingId.value = server.id
  editingServer.value = server
  form.name = server.name
  form.url = server.url
  form.transport = server.transport === 'sse' ? 'sse' : 'http'
  form.enabled = server.enabled
  headerRows.value.splice(0, headerRows.value.length, { key: '', value: '' })
  clearHeaders.value = false
  formError.value = ''
  formOpen.value = true
  scrollToTop()
}

/** 关闭并清空表单。 */
function closeForm(): void {
  formOpen.value = false
  editingId.value = 0
  editingServer.value = null
  formError.value = ''
}

/** 追加一行请求头。 */
function addHeaderRow(): void {
  headerRows.value.push({ key: '', value: '' })
}

/** 删除第 index 行请求头。 */
function removeHeaderRow(index: number): void {
  headerRows.value.splice(index, 1)
}

/** 切换「清除原有请求头」；开启时禁用行内输入，避免误解为覆盖部分。 */
function toggleClearHeaders(): void {
  clearHeaders.value = !clearHeaders.value
}

/** 把请求头行整理成对象；Header 名为空的行直接忽略。 */
function collectHeaders(): Record<string, string> {
  const headers: Record<string, string> = {}
  headerRows.value.forEach((row) => {
    const key = row.key.trim()
    if (!key) return
    headers[key] = row.value
  })
  return headers
}

/** 提交新建 / 编辑 MCP 服务器。 */
async function submitMCP(): Promise<void> {
  formError.value = ''
  const name = form.name.trim()
  const url = form.url.trim()
  if (!name) {
    formError.value = '请填写名称'
    return
  }
  if (name.length > 64) {
    formError.value = '名称最多 64 个字符'
    return
  }
  if (!/^https?:\/\/\S+$/i.test(url)) {
    formError.value = '地址需以 http:// 或 https:// 开头，例如 https://mcp.example.com/mcp'
    return
  }
  const headers = collectHeaders()
  submitting.value = true
  try {
    if (editingId.value === 0) {
      const data = await createMCPServer({
        name,
        url,
        transport: form.transport,
        headers,
        enabled: form.enabled,
      })
      mcpItems.value.splice(0, 0, data.server)
      message.success('MCP 服务器已添加')
    } else {
      // 只传要改的字段：headers 不填且不清除时不能带，否则服务端会把请求头覆盖成空
      const payload: MCPServerPayload = { name, url, transport: form.transport, enabled: form.enabled }
      if (clearHeaders.value) payload.headers = {}
      else if (Object.keys(headers).length) payload.headers = headers
      const data = await updateMCPServer(editingId.value, payload)
      patchMCPItem(data.server)
      message.success('MCP 服务器已更新')
    }
    closeForm()
    await refreshQuota()
  } catch (err) {
    formError.value = errorText(err, '保存失败，请稍后重试')
  } finally {
    submitting.value = false
  }
}

/** 开关回调：antd 的 change 事件类型是 boolean | string | number，这里统一转布尔。 */
function onMCPSwitch(server: PersonalMCPServer, checked: unknown): void {
  void toggleMCP(server, Boolean(checked))
}

/** 切换 MCP 开关；只传 enabled，避免误改其它字段。 */
async function toggleMCP(server: PersonalMCPServer, enabled: boolean): Promise<void> {
  togglingMCPId.value = server.id
  try {
    const data = await updateMCPServer(server.id, { enabled })
    patchMCPItem(data.server)
    message.success(enabled ? `已启用「${server.name}」` : `已停用「${server.name}」`)
  } catch (err) {
    message.error(errorText(err, '操作失败'))
  } finally {
    togglingMCPId.value = 0
  }
}

/** 工具名 toast 文案：最多列 8 个，避免长列表把提示撑爆。 */
function toolsText(name: string, tools: string[]): string {
  if (!tools.length) return `${name}：连接成功，但没有发现工具`
  const head = tools.slice(0, 8).join('、')
  const tail = tools.length > 8 ? '…' : ''
  return `${name}：发现 ${tools.length} 个工具 · ${head}${tail}`
}

/** 测试连接：成功时把工具名列表 toast 出来，并刷新列表以更新工具数与最近检测时间。 */
async function testMCP(server: PersonalMCPServer): Promise<void> {
  testingId.value = server.id
  try {
    const data = await testMCPServer(server.id)
    message.success(toolsText(server.name, data.tools ?? []))
  } catch (err) {
    // 连接失败属于预期情况，服务端已把原因写在 last_error 里
    message.error(errorText(err, '连接失败'))
  } finally {
    testingId.value = 0
  }
  // 无论成功失败，探测结果都会落库，重新拉一次列表让工具数 / 最近错误保持一致
  try {
    const list = await listMCPServers()
    replaceList(mcpItems.value, list.items ?? [])
  } catch {
    // 刷新失败时保留原列表，用户刚已看到 toast 结果
  }
}

/** 删除 MCP 服务器：Modal.confirm 返回控制器，必须包一层 Promise 再 await。 */
async function confirmDeleteMCP(server: PersonalMCPServer): Promise<void> {
  const ok = await new Promise<boolean>((resolve) => {
    Modal.confirm({
      title: `删除「${server.name}」？`,
      content: '删除后它的工具会立即从对话中移除，且无法恢复。',
      okText: '删除',
      okType: 'danger',
      cancelText: '取消',
      onOk: () => resolve(true),
      onCancel: () => resolve(false),
    })
  })
  if (!ok) return
  try {
    await deleteMCPServer(server.id)
    const index = mcpItems.value.findIndex((item) => item.id === server.id)
    if (index >= 0) mcpItems.value.splice(index, 1)
    if (editingId.value === server.id) closeForm()
    message.success('已删除')
    await refreshQuota()
  } catch (err) {
    message.error(errorText(err, '删除失败'))
  }
}

/**
 * 选择文件后的本地校验。
 * 返回 false 阻止 antd Upload 自己发请求，真正的上传交给 doUploadSkill。
 */
function beforeSkillUpload(file: File): boolean {
  if (!/\.zip$/i.test(file.name)) {
    message.error('请选择 .zip 文件')
    return false
  }
  if (file.size > MAX_SKILL_BYTES) {
    message.error('zip 文件不能超过 2MB')
    return false
  }
  void doUploadSkill(file)
  return false
}

/** 上传 zip 并就地插入列表。 */
async function doUploadSkill(file: File): Promise<void> {
  uploading.value = true
  try {
    const data = await uploadSkill(file)
    skillItems.value.splice(0, 0, data.skill)
    message.success(`已上传「${data.skill.name}」`)
    await refreshQuota()
  } catch (err) {
    message.error(errorText(err, '上传失败，请确认 zip 内包含 SKILL.md'))
  } finally {
    uploading.value = false
  }
}

/** 开关回调：同样把 antd 的联合类型转成布尔。 */
function onSkillSwitch(skill: PersonalSkill, checked: unknown): void {
  void toggleSkill(skill, Boolean(checked))
}

/** 切换 Skill 开关。 */
async function toggleSkill(skill: PersonalSkill, enabled: boolean): Promise<void> {
  togglingSkillId.value = skill.id
  try {
    const data = await updateSkill(skill.id, { enabled })
    patchSkillItem(data.skill)
    message.success(enabled ? `已启用「${skill.name}」` : `已停用「${skill.name}」`)
  } catch (err) {
    message.error(errorText(err, '操作失败'))
  } finally {
    togglingSkillId.value = 0
  }
}

/** 进入改名状态。 */
function startRename(skill: PersonalSkill): void {
  renamingId.value = skill.id
  renameValue.value = skill.name
}

/** 取消改名。 */
function cancelRename(): void {
  renamingId.value = 0
  renameValue.value = ''
}

/** 保存改名。 */
async function submitRename(skill: PersonalSkill): Promise<void> {
  const name = renameValue.value.trim()
  if (!name) {
    message.warning('名称不能为空')
    return
  }
  if (name.length > 64) {
    message.warning('名称最多 64 个字符')
    return
  }
  if (name === skill.name) {
    cancelRename()
    return
  }
  renaming.value = true
  try {
    const data = await updateSkill(skill.id, { name })
    patchSkillItem(data.skill)
    cancelRename()
    message.success('名称已更新')
  } catch (err) {
    message.error(errorText(err, '改名失败'))
  } finally {
    renaming.value = false
  }
}

/** 删除 Skill：同样用 Promise 包住 Modal.confirm。 */
async function confirmDeleteSkill(skill: PersonalSkill): Promise<void> {
  const ok = await new Promise<boolean>((resolve) => {
    Modal.confirm({
      title: `删除「${skill.name}」？`,
      content: '删除后该技能说明不再注入对话，且无法恢复。',
      okText: '删除',
      okType: 'danger',
      cancelText: '取消',
      onOk: () => resolve(true),
      onCancel: () => resolve(false),
    })
  })
  if (!ok) return
  try {
    await deleteSkill(skill.id)
    const index = skillItems.value.findIndex((item) => item.id === skill.id)
    if (index >= 0) skillItems.value.splice(index, 1)
    if (renamingId.value === skill.id) cancelRename()
    message.success('已删除')
    await refreshQuota()
  } catch (err) {
    message.error(errorText(err, '删除失败'))
  }
}

onMounted(() => {
  void loadAll()
})
</script>

<template>
  <div ref="pageRef" class="personal-page">
    <div class="page-inner">
      <header class="page-head">
        <div class="head-copy">
          <span class="head-icon"><ApiOutlined /></span>
          <div class="head-text">
            <h1>MCP 与 Skill</h1>
            <p>接入你自己的 MCP 服务器与技能包，小橘会在对话中按需调用。</p>
          </div>
        </div>
        <a-button size="small" :loading="loading" aria-label="刷新列表" @click="loadAll">
          <template #icon><ReloadOutlined /></template>
          刷新
        </a-button>
      </header>

      <div v-if="loadError" class="state-card error" role="alert">
        <WarningOutlined class="state-icon" />
        <strong>加载失败</strong>
        <p>{{ loadError }}</p>
        <a-button size="small" @click="loadAll">重试</a-button>
      </div>

      <a-tabs class="tabs" :active-key="activeTab" @change="onTabChange">
        <!-- ---------- MCP 服务器 ---------- -->
        <a-tab-pane key="mcp" tab="MCP 服务器">
          <QuotaBar
            label="MCP 服务器"
            :used="quota?.mcp_used ?? 0"
            :limit="quota?.mcp_limit ?? -1"
            :plan="quota?.plan ?? 'free'"
            :full="mcpFull"
            :ready="Boolean(quota)"
          />

          <div class="toolbar">
            <span class="toolbar-count">共 {{ mcpItems.length }} 个</span>
            <span v-if="mcpFull" class="toolbar-hint">已达上限，升级套餐后可继续添加</span>
            <a-button type="primary" size="small" :disabled="mcpFull" @click="openCreateForm">
              <template #icon><PlusOutlined /></template>
              新建服务器
            </a-button>
          </div>

          <!-- 新建 / 编辑表单：窄屏单列，宽屏两列 -->
          <section v-if="formOpen" class="form-card">
            <div class="form-head">
              <strong>{{ editingId ? '编辑 MCP 服务器' : '新建 MCP 服务器' }}</strong>
              <button type="button" class="link-btn" @click="closeForm">取消</button>
            </div>

            <form class="form-body" @submit.prevent="submitMCP">
              <div class="form-grid">
                <div class="field">
                  <span class="field-label">名称</span>
                  <a-input v-model:value="form.name" :maxlength="64" placeholder="如：我的天气服务" />
                </div>
                <div class="field">
                  <span class="field-label">传输方式</span>
                  <a-radio-group v-model:value="form.transport" size="small">
                    <a-radio-button value="http">Streamable HTTP</a-radio-button>
                    <a-radio-button value="sse">SSE</a-radio-button>
                  </a-radio-group>
                </div>
                <div class="field field-wide">
                  <span class="field-label">地址（URL）</span>
                  <a-input v-model:value="form.url" placeholder="https://mcp.example.com/mcp" />
                </div>
                <div class="field">
                  <span class="field-label">启用</span>
                  <a-switch v-model:checked="form.enabled" class="form-switch" size="small" />
                </div>
              </div>

              <div class="headers-block">
                <div class="headers-head">
                  <span class="field-label">请求头（可选）</span>
                  <button type="button" class="link-btn" @click="addHeaderRow">+ 添加一行</button>
                </div>
                <p v-if="editingServer?.has_headers" class="field-hint">
                  已配置请求头（服务端不回传具体值）。留空表示保持不变，填了会整体覆盖。
                  <button type="button" class="link-btn danger" @click="toggleClearHeaders">
                    {{ clearHeaders ? '取消清除' : '清除已配置的请求头' }}
                  </button>
                </p>
                <p v-else class="field-hint">例如鉴权用的 Authorization: Bearer …</p>

                <div
                  v-for="(row, index) in headerRows"
                  :key="index"
                  class="header-row"
                >
                  <a-input
                    v-model:value="row.key"
                    class="header-key"
                    size="small"
                    :disabled="clearHeaders"
                    placeholder="Header 名，如 Authorization"
                  />
                  <a-input
                    v-model:value="row.value"
                    class="header-value"
                    size="small"
                    :disabled="clearHeaders"
                    placeholder="值，如 Bearer xxx"
                  />
                  <a-button
                    class="header-remove"
                    size="small"
                    type="text"
                    danger
                    aria-label="删除这一行请求头"
                    @click="removeHeaderRow(index)"
                  >
                    <template #icon><DeleteOutlined /></template>
                  </a-button>
                </div>
              </div>

              <div v-if="formError" class="form-error" role="alert">{{ formError }}</div>

              <div class="form-actions">
                <a-button type="primary" size="small" html-type="submit" :loading="submitting">
                  {{ editingId ? '保存修改' : '添加' }}
                </a-button>
                <a-button size="small" @click="closeForm">取消</a-button>
              </div>
            </form>
          </section>

          <div v-if="loading && !mcpItems.length" class="state-card">
            <span class="state-text">加载中…</span>
          </div>
          <div v-else-if="!mcpItems.length" class="state-card">
            <ApiOutlined class="state-icon" />
            <strong>还没有 MCP 服务器</strong>
            <p>添加后，小橘就能在对话里调用它提供的工具。</p>
          </div>
          <ul v-else class="card-list">
            <li v-for="item in mcpItems" :key="item.id" class="card">
              <div class="card-head">
                <div class="card-title-wrap">
                  <strong class="card-title" :title="item.name">{{ item.name }}</strong>
                  <span class="tag">{{ transportLabel(item.transport) }}</span>
                  <span v-if="item.has_headers" class="tag muted">含请求头</span>
                  <span v-if="!item.enabled" class="tag muted">已停用</span>
                </div>
                <a-switch
                  class="card-switch"
                  size="small"
                  :checked="item.enabled"
                  :loading="togglingMCPId === item.id"
                  :aria-label="`${item.name} 启用开关`"
                  @change="onMCPSwitch(item, $event)"
                />
              </div>

              <p class="card-url" :title="item.url">
                <LinkOutlined class="url-icon" />{{ item.url }}
              </p>

              <div class="card-meta">
                <span>{{ item.tool_count }} 个工具</span>
                <span v-if="item.last_checked_at">最近检测 {{ formatDateTime(item.last_checked_at) }}</span>
                <span v-else>尚未检测</span>
              </div>

              <p v-if="item.last_error" class="card-error">
                <WarningOutlined />
                <span>{{ item.last_error }}</span>
              </p>

              <div class="card-actions">
                <a-button size="small" :loading="testingId === item.id" @click="testMCP(item)">
                  <template #icon><ExperimentOutlined /></template>
                  测试连接
                </a-button>
                <a-button size="small" @click="openEditForm(item)">
                  <template #icon><EditOutlined /></template>
                  编辑
                </a-button>
                <a-button size="small" danger @click="confirmDeleteMCP(item)">
                  <template #icon><DeleteOutlined /></template>
                  删除
                </a-button>
              </div>
            </li>
          </ul>
        </a-tab-pane>

        <!-- ---------- Skill ---------- -->
        <a-tab-pane key="skill" tab="Skill">
          <QuotaBar
            label="Skill"
            :used="quota?.skill_used ?? 0"
            :limit="quota?.skill_limit ?? -1"
            :plan="quota?.plan ?? 'free'"
            :full="skillFull"
            :ready="Boolean(quota)"
          />

          <div class="toolbar">
            <span class="toolbar-count">共 {{ skillItems.length }} 个</span>
            <span v-if="skillFull" class="toolbar-hint">已达上限，升级套餐后可继续上传</span>
            <a-upload
              :show-upload-list="false"
              :before-upload="beforeSkillUpload"
              accept=".zip"
              :disabled="skillFull || uploading"
            >
              <a-button type="primary" size="small" :loading="uploading" :disabled="skillFull">
                <template #icon><UploadOutlined /></template>
                上传 .zip
              </a-button>
            </a-upload>
          </div>
          <p class="upload-hint">仅支持 .zip，单包 ≤2MB，压缩包内需包含 SKILL.md 或任一 .md 文件。</p>

          <div v-if="loading && !skillItems.length" class="state-card">
            <span class="state-text">加载中…</span>
          </div>
          <div v-else-if="!skillItems.length" class="state-card">
            <ApiOutlined class="state-icon" />
            <strong>还没有 Skill</strong>
            <p>上传一个 zip 技能包，启用后它的说明会注入对话提示词。</p>
          </div>
          <ul v-else class="card-list">
            <li v-for="item in skillItems" :key="item.id" class="card">
              <div class="card-head">
                <div class="card-title-wrap">
                  <strong class="card-title" :title="item.name">{{ item.name }}</strong>
                  <span v-if="!item.enabled" class="tag muted">已停用</span>
                </div>
                <a-switch
                  class="card-switch"
                  size="small"
                  :checked="item.enabled"
                  :loading="togglingSkillId === item.id"
                  :aria-label="`${item.name} 启用开关`"
                  @change="onSkillSwitch(item, $event)"
                />
              </div>

              <p class="card-desc">{{ item.description || '（没有描述）' }}</p>

              <div class="card-meta">
                <span>{{ item.file_count }} 个文件</span>
                <span>{{ formatFileSize(item.size_bytes) }}</span>
                <span>上传于 {{ formatDate(item.created_at) }}</span>
              </div>

              <div class="card-actions">
                <template v-if="renamingId === item.id">
                  <a-input
                    v-model:value="renameValue"
                    class="rename-input"
                    size="small"
                    :maxlength="64"
                    placeholder="新的名称"
                    @press-enter="submitRename(item)"
                  />
                  <a-button size="small" type="primary" :loading="renaming" @click="submitRename(item)">
                    保存
                  </a-button>
                  <a-button size="small" @click="cancelRename">取消</a-button>
                </template>
                <template v-else>
                  <a-button size="small" @click="startRename(item)">
                    <template #icon><EditOutlined /></template>
                    改名
                  </a-button>
                  <a-button size="small" danger @click="confirmDeleteSkill(item)">
                    <template #icon><DeleteOutlined /></template>
                    删除
                  </a-button>
                </template>
              </div>
            </li>
          </ul>
        </a-tab-pane>
      </a-tabs>
    </div>
  </div>
</template>

<style scoped>
/* 页面自身滚动：外层 .chat-content 是 overflow:hidden，这里接管滚动 */
.personal-page {
  height: 100%;
  overflow-x: hidden;
  overflow-y: auto;
  overscroll-behavior: contain;
  background: var(--dt-surface);
  -webkit-overflow-scrolling: touch;
}

.page-inner {
  width: 100%;
  max-width: 860px;
  margin: 0 auto;
  padding: 18px 20px calc(28px + env(safe-area-inset-bottom));
}

/* ---------- 页头 ---------- */
.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 8px;
}

.head-copy {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  min-width: 0;
}

.head-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 auto;
  width: 32px;
  height: 32px;
  border-radius: 10px;
  background: var(--dt-brand-soft);
  color: var(--dt-brand-hover);
  font-size: 16px;
}

.head-text {
  min-width: 0;
}

.head-text h1 {
  margin: 0;
  color: var(--dt-text);
  font-size: 15.4px;
  font-weight: 700;
  letter-spacing: -0.2px;
}

.head-text p {
  margin: 3px 0 0;
  color: var(--dt-text-muted);
  font-size: 11.6px;
  line-height: 17px;
}

/* ---------- Tab ---------- */
.tabs {
  margin-top: 6px;
}

:deep(.ant-tabs-nav) {
  margin-bottom: 12px;
}

:deep(.ant-tabs-tab) {
  padding: 8px 0;
  font-size: 12.8px;
}

/* ---------- 工具条 ---------- */
.toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin: 12px 0 10px;
}

.toolbar-count {
  color: var(--dt-text-faint);
  font-size: 11.2px;
}

.toolbar-hint {
  color: var(--dt-warning-text);
  font-size: 11px;
}

/* 上传按钮与提示 */
.upload-hint {
  margin: -4px 0 12px;
  color: var(--dt-text-faint);
  font-size: 10.8px;
  line-height: 16px;
}

/* ---------- 表单 ---------- */
.form-card {
  margin-bottom: 14px;
  padding: 12px 14px 14px;
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-card);
  background: var(--dt-bg);
}

.form-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
}

.form-head strong {
  color: var(--dt-text);
  font-size: 12.8px;
  font-weight: 650;
}

.form-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

/* 窄屏单列，宽屏两列 */
.form-grid {
  display: grid;
  grid-template-columns: 1fr;
  gap: 10px 12px;
}

.field {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}

/* 开关不能被 flex 列拉满宽度，否则会变成一条长条 */
.form-switch {
  align-self: flex-start;
}

.field-label {
  color: var(--dt-text-muted);
  font-size: 11.2px;
}

.field-hint {
  margin: 0 0 6px;
  color: var(--dt-text-faint);
  font-size: 10.6px;
  line-height: 16px;
}

.headers-block {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.headers-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.header-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

/* 窄屏时两列自动换行，避免撑破卡片 */
.header-key {
  flex: 1 1 100px;
  min-width: 0;
}

.header-value {
  flex: 1.4 1 130px;
  min-width: 0;
}

.header-remove {
  flex: 0 0 auto;
}

.form-error {
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--dt-danger-soft);
  color: var(--dt-danger-text);
  font-size: 11.4px;
}

.form-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

/* 文字按钮：保持极简，不用 antd 默认的蓝色链接 */
.link-btn {
  padding: 0;
  border: none;
  background: transparent;
  color: var(--dt-brand);
  font-size: 11px;
  cursor: pointer;
}

.link-btn:hover {
  color: var(--dt-brand-hover);
}

.link-btn.danger {
  color: var(--dt-danger-text);
}

/* ---------- 列表 ---------- */
.card-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.card {
  display: flex;
  flex-direction: column;
  gap: 7px;
  min-width: 0;
  padding: 11px 13px 12px;
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-card);
  background: var(--dt-surface);
  box-shadow: var(--dt-shadow-card);
}

.card-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.card-title-wrap {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.card-title {
  color: var(--dt-text);
  font-size: 12.8px;
  font-weight: 650;
  overflow-wrap: anywhere;
}

.card-switch {
  flex: 0 0 auto;
}

.tag {
  padding: 1px 7px;
  border: 1px solid var(--dt-line);
  border-radius: 999px;
  background: var(--dt-bg);
  color: var(--dt-text-muted);
  font-size: 10px;
  white-space: nowrap;
}

.tag.muted {
  color: var(--dt-text-faint);
}

/* 地址最多两行，超长截断，保证卡片不横向溢出 */
.card-url {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  margin: 0;
  overflow: hidden;
  word-break: break-all;
  color: var(--dt-text-muted);
  font-family: var(--dt-mono);
  font-size: 11px;
  line-height: 16px;
}

.url-icon {
  margin-right: 5px;
  color: var(--dt-text-faint);
}

.card-desc {
  margin: 0;
  color: var(--dt-text-secondary);
  font-size: 11.6px;
  line-height: 17px;
  overflow-wrap: anywhere;
}

.card-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 10px;
  color: var(--dt-text-faint);
  font-size: 10.6px;
}

.card-error {
  display: flex;
  align-items: flex-start;
  gap: 5px;
  margin: 0;
  padding: 6px 9px;
  border-radius: 8px;
  background: var(--dt-danger-soft);
  color: var(--dt-danger-text);
  font-size: 10.8px;
  line-height: 16px;
  overflow-wrap: anywhere;
}

.card-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 7px;
  margin-top: 1px;
}

.rename-input {
  flex: 1 1 160px;
  min-width: 0;
}

/* ---------- 空态 / 加载 / 错误 ---------- */
.state-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 5px;
  padding: 26px 16px;
  border: 1px dashed var(--dt-line);
  border-radius: var(--dt-radius-card);
  background: var(--dt-bg);
  color: var(--dt-text-muted);
  text-align: center;
}

.state-card strong {
  color: var(--dt-text-secondary);
  font-size: 12.4px;
}

.state-card p {
  margin: 0;
  color: var(--dt-text-faint);
  font-size: 11px;
  line-height: 16px;
}

.state-icon {
  color: var(--dt-text-disabled);
  font-size: 20px;
}

.state-text {
  color: var(--dt-text-faint);
  font-size: 11.4px;
}

.state-card.error {
  border-style: solid;
  border-color: var(--dt-danger-soft);
  background: var(--dt-danger-soft);
}

.state-card.error strong,
.state-card.error p {
  color: var(--dt-danger-text);
}

.state-card.error .state-icon {
  color: var(--dt-danger);
}

/* ---------- 断点 ---------- */
@media (min-width: 720px) {
  .form-grid {
    grid-template-columns: 1fr 1fr;
  }

  .field-wide {
    grid-column: 1 / -1;
  }
}

@media (max-width: 640px) {
  .page-inner {
    padding: 14px 12px calc(22px + env(safe-area-inset-bottom));
  }

  .head-text p {
    font-size: 11px;
  }

  /* 手机上按钮等宽平铺，避免右侧留白与挤压 */
  .card-actions > .ant-btn {
    flex: 1 1 auto;
  }
}

/* iPhone 11 等窄屏：再收一点间距，保证不出现横向滚动 */
@media (max-width: 380px) {
  .page-inner {
    padding: 12px 10px calc(20px + env(safe-area-inset-bottom));
  }

  .form-card {
    padding: 11px 11px 12px;
  }

  .card {
    padding: 10px 11px 11px;
  }
}
</style>
