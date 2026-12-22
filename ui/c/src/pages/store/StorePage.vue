<script setup lang="ts">
/**
 * 存储管理页（路由 /store）。
 *
 * 说明：
 * - 这里展示的是小橘通过 user_store 工具写进当前账号私有存储的键值
 *   （MCP 的 Cookie / Token、API Key 等跨对话要记住的小段数据）；
 * - 前端只有「查看」与「删除」两个动作，写入一律由小橘在对话里完成，
 *   避免这个页面被当成通用网盘；
 * - 「查看」按需调 GET /c/store/:key 拿明文，值默认遮住（••••••••），
 *   点「显示」才展开原文，因为屏幕上很可能是别人的 Token；
 * - 列表更新一律用 splice 就地替换，不给 ref 赋新数组（本项目约定，避免视图不刷新）；
 * - 二次确认用 Modal.confirm 包 Promise：它返回的是控制器而不是 Promise，
 *   直接 await 会跳过用户确认（本项目踩过的坑）。
 */
import { computed, onMounted, ref } from 'vue'
import { Modal, message } from 'ant-design-vue'
import {
  DatabaseOutlined,
  DeleteOutlined,
  DownOutlined,
  EyeInvisibleOutlined,
  EyeOutlined,
  ReloadOutlined,
  UpOutlined,
  WarningOutlined,
} from '@ant-design/icons-vue'
import { ApiError, formatDateTime, formatFileSize } from '@deeptalk/shared'
import type { StoreEntry, StoreUsage } from '@deeptalk/shared'
import { deleteStoreEntry, getStoreValue, listStore } from '@/services/store'
import type { StoreValue } from '@/services/store'

/** 值被遮住时展示的占位符（不换行，避免长串把行撑开）。 */
const MASKED_TEXT = '••••••••'

/** 列表数据；服务端已按更新时间倒序，前端不再排序。 */
const items = ref<StoreEntry[]>([])
/** 用量快照；初始为 0，加载失败时保持上一次的值，进度条不展示。 */
const usage = ref<StoreUsage>({ used: 0, quota: 0 })
/** 列表加载中（首次进入显示「加载中…」）。 */
const loading = ref(true)
/** 列表加载失败提示；非空时顶部显示可重试的错误卡片。 */
const loadError = ref('')

/** 当前展开明文值的键名；空串表示没有展开任何一行。 */
const expandedKey = ref('')
/** 当前展开行的值快照；未加载完成时为 null。 */
const value = ref<StoreValue | null>(null)
/** 值加载中。 */
const valueLoading = ref(false)
/** 值加载失败提示。 */
const valueError = ref('')
/** 当前展开的值是否已显示原文；默认 false（遮住）。 */
const revealed = ref(false)

/** 正在删除的键名；空串表示空闲，用于按钮 loading。 */
const deletingKey = ref('')

/** 列表里是否一条记录都没有。 */
const isEmpty = computed(() => !loading.value && !loadError.value && items.value.length === 0)

/** 已用比例（0–100，保留小数给进度条用）；配额未知时返回 0，此时不画进度。 */
const percent = computed(() => {
  const quota = usage.value.quota
  if (!(quota > 0)) return 0
  const ratio = (usage.value.used / quota) * 100
  if (ratio <= 0) return 0
  return Math.min(100, ratio)
})

/** 百分比文案：配额未知显示「—」，不足 1% 显示「<1%」，其余取整。 */
const percentText = computed(() => {
  if (!(usage.value.quota > 0)) return '—'
  if (percent.value > 0 && percent.value < 1) return '<1%'
  return `${Math.round(percent.value)}%`
})

/** 配额文案：配额未知时显示「—」，避免把 0 当成「没有额度」。 */
const quotaText = computed(() => (usage.value.quota > 0 ? formatFileSize(usage.value.quota) : '—'))

/** 是否已经快满，用于换成警示色。 */
const nearlyFull = computed(() => percent.value >= 80)

/** 展开行的明文值；未取到为空串。 */
const valueText = computed(() => value.value?.value ?? '')

/** 就地替换数组内容：保持原数组引用，避免界面不刷新。 */
function replaceList<T>(target: T[], next: T[]): void {
  target.splice(0, target.length, ...next)
}

/** 把接口错误转成可展示文案。 */
function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  return err instanceof Error && err.message ? err.message : fallback
}

/**
 * 二次确认：Modal.confirm 返回控制器而不是 Promise，
 * 必须用 onOk / onCancel 包一层 Promise 再 await，否则会跳过用户确认。
 */
function confirmModal(options: {
  title: string
  content: string
  okText: string
  danger?: boolean
}): Promise<boolean> {
  return new Promise<boolean>((resolve) => {
    Modal.confirm({
      title: options.title,
      content: options.content,
      okText: options.okText,
      cancelText: '取消',
      okType: options.danger ? 'danger' : 'primary',
      onOk: () => resolve(true),
      onCancel: () => resolve(false),
    })
  })
}

/** 加载列表与用量；失败时展示可重试的错误卡片。 */
async function loadStore(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const data = await listStore()
    replaceList(items.value, data.items ?? [])
    // 用量逐字段更新，保持同一个对象引用，进度条不会闪
    usage.value.used = data.usage?.used ?? 0
    usage.value.quota = data.usage?.quota ?? 0
    // 列表整体刷新后，已不存在的展开行要收起，避免残留空面板
    if (expandedKey.value && !items.value.some((item) => item.key === expandedKey.value)) {
      collapseValue()
    }
  } catch (err) {
    loadError.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    loading.value = false
  }
}

/** 收起值面板并清空缓存，保证下次展开一定是新拉的数据且重新遮住。 */
function collapseValue(): void {
  expandedKey.value = ''
  value.value = null
  valueError.value = ''
  valueLoading.value = false
  revealed.value = false
}

/**
 * 拉取某一行明文值。
 * 请求期间用户可能已经切到别的行，返回后要校验键名仍然匹配，
 * 否则会把上一行的值渲染到新行下面。
 */
async function loadValue(key: string): Promise<void> {
  value.value = null
  valueError.value = ''
  valueLoading.value = true
  revealed.value = false
  try {
    const data = await getStoreValue(key)
    if (expandedKey.value !== key) return
    value.value = data
  } catch (err) {
    if (expandedKey.value !== key) return
    valueError.value = errorText(err, '读取失败，请稍后重试')
  } finally {
    // 只有仍是当前行才收尾，避免把新一行的 loading 状态改掉
    if (expandedKey.value === key) valueLoading.value = false
  }
}

/** 展开 / 收起某一行的值；展开时按需请求接口（列表接口不含明文）。 */
function toggleValue(entry: StoreEntry): void {
  if (expandedKey.value === entry.key) {
    collapseValue()
    return
  }
  expandedKey.value = entry.key
  void loadValue(entry.key)
}

/** 显示 / 隐藏当前行的原文；只是切换可见性，不重新请求。 */
function toggleReveal(): void {
  revealed.value = !revealed.value
}

/** 删除一条记录（二次确认）：删完就地移除该行并扣减用量。 */
async function confirmDelete(entry: StoreEntry): Promise<void> {
  const ok = await confirmModal({
    title: `删除「${entry.key}」？`,
    content: '删除后小橘在对话里也读不到这份内容了，需要时得重新让它保存一次。',
    okText: '删除',
    danger: true,
  })
  if (!ok) return
  deletingKey.value = entry.key
  try {
    await deleteStoreEntry(entry.key)
    const index = items.value.findIndex((item) => item.key === entry.key)
    if (index >= 0) items.value.splice(index, 1)
    // 用量就是各项明文字节之和，删掉一行直接减去它，不必再拉一次列表
    usage.value.used = Math.max(0, usage.value.used - entry.size)
    if (expandedKey.value === entry.key) collapseValue()
    message.success('已删除')
  } catch (err) {
    message.error(errorText(err, '删除失败，请稍后重试'))
  } finally {
    deletingKey.value = ''
  }
}

onMounted(() => {
  void loadStore()
})
</script>

<template>
  <div class="store-page">
    <div class="page-inner">
      <header class="page-head">
        <div class="head-copy">
          <span class="head-icon"><DatabaseOutlined /></span>
          <div class="head-text">
            <h1>存储管理</h1>
            <p>查看小橘在对话里帮你记下的内容，随时核对或清理。</p>
          </div>
        </div>
        <a-button size="small" :loading="loading" aria-label="刷新列表" @click="loadStore">
          <template #icon><ReloadOutlined /></template>
          刷新
        </a-button>
      </header>

      <p class="intro">
        小橘会把需要跨对话记住的 Cookie、Token 等存在这里，每账号上限 1 MB；内容由它按你的要求保存，这里只能查看和删除。
      </p>

      <div v-if="loadError" class="state-card error" role="alert">
        <WarningOutlined class="state-icon" />
        <strong>加载失败</strong>
        <p>{{ loadError }}</p>
        <a-button size="small" @click="loadStore">重试</a-button>
      </div>

      <template v-else>
        <!-- 用量：已用 / 配额 + 百分比，快满时换警示色 -->
        <section class="store-usage-card">
          <div class="store-usage-head">
            <span class="store-usage-label">已用空间</span>
            <span class="store-usage-value">
              <strong>{{ formatFileSize(usage.used) }}</strong>
              <span class="store-usage-sep">/</span>
              <span>{{ quotaText }}</span>
            </span>
            <span class="store-usage-side">
              <span class="store-usage-percent" :class="{ warn: nearlyFull }">{{ percentText }}</span>
              <span v-if="nearlyFull" class="store-usage-tag">快满了</span>
            </span>
          </div>
          <div class="store-usage-track" aria-hidden="true">
            <i class="store-usage-fill" :class="{ warn: nearlyFull }" :style="{ width: `${percent}%` }" />
          </div>
        </section>

        <div v-if="loading && !items.length" class="state-card">
          <span class="state-text">加载中…</span>
        </div>

        <div v-else-if="isEmpty" class="state-card">
          <DatabaseOutlined class="state-icon" />
          <strong>还没有存储内容</strong>
          <p>在对话里让小橘记住什么（比如某个站点的 Cookie），就会出现在这里。</p>
        </div>

        <ul v-else class="entry-list">
          <li v-for="entry in items" :key="entry.key" class="entry">
            <div class="entry-main">
              <div class="entry-head">
                <code class="entry-key" :title="entry.key">{{ entry.key }}</code>
                <span class="entry-size">{{ formatFileSize(entry.size) }}</span>
              </div>
              <p class="entry-note" :class="{ empty: !entry.note }">{{ entry.note || '无备注' }}</p>
              <span class="entry-time">更新于 {{ formatDateTime(entry.updated_at) }}</span>
            </div>

            <div class="entry-actions">
              <a-button
                size="small"
                :aria-expanded="expandedKey === entry.key"
                @click="toggleValue(entry)"
              >
                <template #icon>
                  <UpOutlined v-if="expandedKey === entry.key" />
                  <DownOutlined v-else />
                </template>
                {{ expandedKey === entry.key ? '收起' : '查看' }}
              </a-button>
              <a-button
                size="small"
                danger
                :loading="deletingKey === entry.key"
                @click="confirmDelete(entry)"
              >
                <template #icon><DeleteOutlined /></template>
                删除
              </a-button>
            </div>

            <!-- 值：默认遮住，点「显示」才展开原文（明文只在这里出现） -->
            <div v-if="expandedKey === entry.key" class="value-panel">
              <div class="value-head">
                <span class="value-label">存储的值</span>
                <button
                  v-if="!valueLoading && !valueError"
                  type="button"
                  class="link-btn"
                  @click="toggleReveal"
                >
                  <EyeInvisibleOutlined v-if="revealed" />
                  <EyeOutlined v-else />
                  {{ revealed ? '隐藏' : '显示' }}
                </button>
              </div>

              <span v-if="valueLoading" class="value-hint">加载中…</span>

              <div v-else-if="valueError" class="value-error" role="alert">
                <WarningOutlined class="value-error-icon" />
                <span class="value-error-text">{{ valueError }}</span>
                <button type="button" class="link-btn" @click="loadValue(entry.key)">重试</button>
              </div>

              <template v-else>
                <div class="value-body" :class="{ masked: !revealed }">
                  {{ revealed ? valueText || '（空值）' : MASKED_TEXT }}
                </div>
                <span v-if="!revealed" class="value-hint">默认遮住，确认周围没人时再点「显示」。</span>
              </template>
            </div>
          </li>
        </ul>
      </template>
    </div>
  </div>
</template>

<style scoped>
/* 页面自身滚动：外层 .chat-content 是 overflow:hidden，这里接管滚动 */
.store-page {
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
  margin-bottom: 10px;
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

/* ---------- 顶部说明 ---------- */
.intro {
  margin: 0 0 12px;
  padding: 9px 12px;
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-card);
  background: var(--dt-bg);
  color: var(--dt-text-muted);
  font-size: 11.4px;
  line-height: 18px;
  overflow-wrap: anywhere;
}

/* ---------- 用量条 ---------- */
.store-usage-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-bottom: 12px;
  padding: 10px 12px;
  border: 1px solid var(--dt-line);
  border-radius: 11px;
  background: var(--dt-bg);
}

.store-usage-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 6px 8px;
  min-width: 0;
}

.store-usage-label {
  color: var(--dt-text-secondary);
  font-size: 12px;
  font-weight: 650;
  white-space: nowrap;
}

.store-usage-value {
  color: var(--dt-text-muted);
  font-size: 11.6px;
}

.store-usage-value strong {
  color: var(--dt-text);
  font-size: 13.4px;
  font-weight: 700;
}

.store-usage-sep {
  margin: 0 3px;
  color: var(--dt-text-disabled);
}

/* 百分比贴右，窄屏折行后也不会挤掉大小 */
.store-usage-side {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-left: auto;
}

.store-usage-percent {
  color: var(--dt-text-secondary);
  font-size: 11.6px;
  font-variant-numeric: tabular-nums;
}

.store-usage-percent.warn {
  color: var(--dt-warning-text);
  font-weight: 650;
}

.store-usage-tag {
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--dt-warning-soft);
  color: var(--dt-warning-text);
  font-size: 10px;
  white-space: nowrap;
}

.store-usage-track {
  height: 4px;
  overflow: hidden;
  border-radius: 999px;
  background: var(--dt-line-soft);
}

.store-usage-fill {
  display: block;
  height: 100%;
  border-radius: 999px;
  background: var(--dt-brand);
  transition: width 0.2s ease;
}

/* 快满时用警示色，避免用户到写不进去才发现 */
.store-usage-fill.warn {
  background: var(--dt-warning);
}

/* ---------- 列表 ---------- */
.entry-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.entry {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: 7px 10px;
  min-width: 0;
  padding: 11px 13px 12px;
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-card);
  background: var(--dt-surface);
  box-shadow: var(--dt-shadow-card);
}

.entry-main {
  display: flex;
  flex-direction: column;
  gap: 3px;
  flex: 1 1 240px;
  min-width: 0;
}

.entry-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 8px;
  min-width: 0;
}

/* 键名是等宽标识符：长键名允许在任意位置折行，避免撑出横向滚动 */
.entry-key {
  min-width: 0;
  color: var(--dt-text);
  font-family: var(--dt-mono);
  font-size: 12.4px;
  font-weight: 650;
  overflow-wrap: anywhere;
  word-break: break-all;
}

.entry-size {
  flex: 0 0 auto;
  padding: 0 6px;
  border: 1px solid var(--dt-line);
  border-radius: 999px;
  background: var(--dt-bg);
  color: var(--dt-text-muted);
  font-size: 10px;
  line-height: 16px;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.entry-note {
  margin: 0;
  color: var(--dt-text-secondary);
  font-size: 11.4px;
  line-height: 17px;
  overflow-wrap: anywhere;
}

.entry-note.empty {
  color: var(--dt-text-faint);
}

.entry-time {
  color: var(--dt-text-faint);
  font-size: 10.4px;
  font-variant-numeric: tabular-nums;
}

.entry-actions {
  display: flex;
  flex: 0 0 auto;
  flex-wrap: wrap;
  align-items: center;
  gap: 7px;
  margin-left: auto;
}

/* ---------- 值面板 ---------- */
.value-panel {
  display: flex;
  flex-direction: column;
  gap: 5px;
  flex: 1 1 100%;
  min-width: 0;
  padding-top: 9px;
  border-top: 1px solid var(--dt-line-soft);
}

.value-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  min-width: 0;
}

.value-label {
  color: var(--dt-text-faint);
  font-size: 10.4px;
}

/* 值用等宽 + 任意断行：Token / Cookie 都是长串，不能撑破卡片 */
.value-body {
  padding: 8px 10px;
  border: 1px solid var(--dt-line-soft);
  border-radius: 9px;
  background: var(--dt-bg);
  color: var(--dt-text-secondary);
  font-family: var(--dt-mono);
  font-size: 11.2px;
  line-height: 17px;
  white-space: pre-wrap;
  word-break: break-all;
  overflow-wrap: anywhere;
}

/* 遮住时点阵不折行，保持一行整齐 */
.value-body.masked {
  color: var(--dt-text-faint);
  letter-spacing: 1px;
  white-space: normal;
  word-break: normal;
  overflow-wrap: normal;
}

.value-hint {
  color: var(--dt-text-faint);
  font-size: 10.6px;
  line-height: 16px;
}

.value-error {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 7px 9px;
  border-radius: 8px;
  background: var(--dt-danger-soft);
  color: var(--dt-danger-text);
  font-size: 10.8px;
  line-height: 16px;
}

.value-error-icon {
  flex: 0 0 auto;
}

.value-error-text {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}

/* 文字按钮：与「显示 / 隐藏」保持一致，不用 antd 默认蓝色链接 */
.link-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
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
  overflow-wrap: anywhere;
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
@media (max-width: 640px) {
  .page-inner {
    padding: 14px 12px calc(22px + env(safe-area-inset-bottom));
  }

  .head-text p {
    font-size: 11px;
  }

  /* 手机上操作按钮平铺整行，避免右侧留白与挤压 */
  .entry-actions {
    flex: 1 1 100%;
    margin-left: 0;
  }

  .entry-actions > .ant-btn {
    flex: 1 1 auto;
  }
}

/* iPhone 11 等窄屏：再收一点间距，保证不出现横向滚动 */
@media (max-width: 380px) {
  .page-inner {
    padding: 12px 10px calc(20px + env(safe-area-inset-bottom));
  }

  .entry {
    padding: 10px 11px 11px;
  }

  .store-usage-card {
    padding: 9px 10px;
  }

  .value-body {
    padding: 7px 9px;
  }
}
</style>
