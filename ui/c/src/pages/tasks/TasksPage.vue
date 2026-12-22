<script setup lang="ts">
/**
 * 定时任务管理页（路由 /tasks）。
 *
 * 说明：
 * - 任务只能由小橘在对话里创建，本页只做查看、停止与删除；
 * - 列表展示名称、状态、间隔、完成条件、已执行次数、下次执行时间与最近结果；
 * - 「查看记录」按需拉详情（GET /c/tasks/:id），一次只展开一个任务的执行记录；
 * - 列表更新一律用 splice 就地替换，不给 ref 赋新数组（本项目约定，避免视图不刷新）；
 * - 二次确认用 Modal.confirm 包 Promise：它返回的是控制器而不是 Promise，
 *   直接 await 会跳过用户确认（本项目踩过的坑）。
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Modal, message } from 'ant-design-vue'
import {
  ClockCircleOutlined,
  DeleteOutlined,
  DownOutlined,
  ReloadOutlined,
  StopOutlined,
  UpOutlined,
  WarningOutlined,
} from '@ant-design/icons-vue'
import { ApiError, formatDateTime } from '@deeptalk/shared'
import type { ScheduledTask, ScheduledTaskRun } from '@deeptalk/shared'
import { deleteTask, getTask, listTasks, stopTask } from '@/services/task'

/** 终止原因的展示文案；键与服务端约定一致，缺省为空（不展示）。 */
const TERMINATED_REASON_LABELS: Record<string, string> = {
  condition_met: '条件已满足，自动终止',
  max_runs: '已达最大次数',
  manual: '手动停止',
}

/** 任务列表容器；用于测量「最近结果」是否真的被三行截断。 */
const listRef = ref<HTMLElement | null>(null)
/** 结果确实被截断的任务 id；只有它们才显示「展开全文」。 */
const overflowIds = ref<number[]>([])
/** 测量防抖定时器：窗口缩放、侧栏收放都会改变换行，没必要每帧测量。 */
let measureTimer: ReturnType<typeof setTimeout> | null = null
/** 列表尺寸观察器，用于在容器宽度变化后重新判断截断。 */
let listObserver: ResizeObserver | null = null

/** 任务列表。 */
const items = ref<ScheduledTask[]>([])
/** 列表加载中（首次进入显示「加载中…」）。 */
const loading = ref(true)
/** 列表加载失败提示；非空时顶部显示可重试的错误卡片。 */
const loadError = ref('')

/** 当前展开执行记录的任务 id；0 表示都没有展开。 */
const expandedTaskId = ref(0)
/** 当前展开任务最近的执行记录（一次只展示一个任务的，所以单独存数组）。 */
const runs = ref<ScheduledTaskRun[]>([])
/** 执行记录加载中。 */
const runsLoading = ref(false)
/** 执行记录加载失败提示。 */
const runsError = ref('')

/** 最近结果已展开全文的任务 id 集合（原地增删，不给 ref 赋新数组）。 */
const resultOpenIds = ref<number[]>([])

/** 正在停止的任务 id；0 表示空闲，用于按钮 loading。 */
const stoppingId = ref(0)
/** 正在删除的任务 id；0 表示空闲。 */
const deletingId = ref(0)

/** 列表里是否一个任务都没有（含已终止）。 */
const isEmpty = computed(() => !loading.value && !loadError.value && items.value.length === 0)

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
 * 把秒数格式化成「30 分钟」「2 小时」「1 小时 30 分钟」这样的中文间隔。
 * 服务端保证最小 300 秒；脏数据（0、负数、非数字）返回「—」。
 */
function formatInterval(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return '—'
  const minute = 60
  const hour = 60 * minute
  const day = 24 * hour
  // 整天按天显示，避免出现「48 小时」
  if (seconds % day === 0) return `${seconds / day} 天`
  // 整小时按小时显示
  if (seconds % hour === 0) return `${seconds / hour} 小时`
  // 不足 1 小时按分钟显示
  if (seconds < hour) return `${Math.round(seconds / minute)} 分钟`
  // 小时 + 分钟，如 5400 秒 → 「1 小时 30 分钟」
  const hours = Math.floor(seconds / hour)
  const minutes = Math.round((seconds % hour) / minute)
  return minutes ? `${hours} 小时 ${minutes} 分钟` : `${hours} 小时`
}

/** 状态文案：运行中 / 已终止。 */
function statusLabel(task: ScheduledTask): string {
  return task.status === 'active' ? '运行中' : '已终止'
}

/** 终止原因文案；运行中返回空串，模板据此决定是否渲染。 */
function terminatedText(reason: string): string {
  return TERMINATED_REASON_LABELS[reason] ?? ''
}

/** 执行次数文案：有最大次数时显示「已执行 3/10 次」。 */
function runCountText(task: ScheduledTask): string {
  return task.max_runs > 0 ? `已执行 ${task.run_count}/${task.max_runs} 次` : `已执行 ${task.run_count} 次`
}

/** 最近结果是否需要折叠：按实际渲染高度判断，避免宽屏下文本明明没被截断却出现「展开全文」。 */
function canFoldResult(task: ScheduledTask): boolean {
  return overflowIds.value.includes(task.id)
}

/** 最近结果是否处于展开状态。 */
function isResultOpen(task: ScheduledTask): boolean {
  return resultOpenIds.value.includes(task.id)
}

/** 展开 / 收起最近结果全文；收起后重新测量一次，保证「展开全文」按钮还会出现。 */
function toggleResult(task: ScheduledTask): void {
  const index = resultOpenIds.value.indexOf(task.id)
  if (index >= 0) resultOpenIds.value.splice(index, 1)
  else resultOpenIds.value.push(task.id)
  void nextTick(scheduleMeasure)
}

/**
 * 测量哪些任务的结果被三行截断（scrollHeight 大于可见高度）。
 * 已展开的条目跳过测量但保留在结果里，否则点开之后「收起」按钮会直接消失。
 */
function measureOverflow(): void {
  const root = listRef.value
  if (!root) return
  const measured: number[] = []
  root.querySelectorAll<HTMLElement>('[data-result-id]').forEach((node) => {
    const id = Number(node.dataset.resultId)
    if (!id) return
    if (node.dataset.resultOpen === '1') return
    if (node.scrollHeight > node.clientHeight + 1) measured.push(id)
  })
  // 展开中的条目保留原状态，同时清掉已被删除任务的残留 id
  const kept = overflowIds.value.filter(
    (id) => resultOpenIds.value.includes(id) && items.value.some((item) => item.id === id),
  )
  const merged: number[] = []
  for (const id of [...measured, ...kept]) {
    if (!merged.includes(id)) merged.push(id)
  }
  replaceList(overflowIds.value, merged)
}

/** 防抖后重新测量，避免拖动窗口时反复触发强制布局。 */
function scheduleMeasure(): void {
  if (measureTimer) clearTimeout(measureTimer)
  measureTimer = setTimeout(() => {
    measureTimer = null
    measureOverflow()
  }, 120)
}

/** 窗口尺寸变化：换行数会变，重新判断截断。 */
function onResize(): void {
  scheduleMeasure()
}

/** 用返回的最新快照就地更新某一行。 */
function patchTask(task: ScheduledTask): void {
  const index = items.value.findIndex((item) => item.id === task.id)
  if (index >= 0) items.value.splice(index, 1, task)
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

/** 加载任务列表；失败时展示可重试的错误卡片。 */
async function loadTasks(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const data = await listTasks()
    replaceList(items.value, data.items ?? [])
    // 列表整体刷新后，已不存在（被删/被终止）的展开状态要清掉，避免残留空面板
    if (expandedTaskId.value && !items.value.some((item) => item.id === expandedTaskId.value)) {
      collapseRuns()
    }
  } catch (err) {
    loadError.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    loading.value = false
    // 列表渲染完成后测一次「最近结果」是否被截断
    void nextTick(scheduleMeasure)
  }
}

/** 加载某个任务的执行记录，同时用详情里的任务快照刷新该行。 */
async function loadRuns(task: ScheduledTask): Promise<void> {
  runsLoading.value = true
  runsError.value = ''
  try {
    const data = await getTask(task.id)
    patchTask(data.task)
    replaceList(runs.value, data.runs ?? [])
    // 详情里的 last_result 可能比列表更新，重新测一次截断
    void nextTick(scheduleMeasure)
  } catch (err) {
    runsError.value = errorText(err, '加载执行记录失败')
  } finally {
    runsLoading.value = false
  }
}

/** 收起执行记录面板并清空记录，避免下次展开时闪出上一个任务的数据。 */
function collapseRuns(): void {
  expandedTaskId.value = 0
  runsError.value = ''
  replaceList(runs.value, [])
}

/** 展开 / 收起某个任务的执行记录；展开时按需请求接口。 */
function toggleRuns(task: ScheduledTask): void {
  if (expandedTaskId.value === task.id) {
    collapseRuns()
    return
  }
  expandedTaskId.value = task.id
  runsError.value = ''
  replaceList(runs.value, [])
  void loadRuns(task)
}

/** 停止任务（二次确认）；只有运行中的任务能停，停止后任务仍保留在列表里。 */
async function confirmStop(task: ScheduledTask): Promise<void> {
  const ok = await confirmModal({
    title: `停止「${task.name}」？`,
    content: '停止后不再按间隔执行，任务会保留在列表里，可以随时删除。',
    okText: '停止',
  })
  if (!ok) return
  stoppingId.value = task.id
  try {
    const data = await stopTask(task.id)
    patchTask(data.task)
    message.success('已停止')
  } catch (err) {
    message.error(errorText(err, '停止失败，请稍后重试'))
  } finally {
    stoppingId.value = 0
  }
}

/** 删除任务（二次确认 + 物理删除），执行记录会一并删除。 */
async function confirmDelete(task: ScheduledTask): Promise<void> {
  const ok = await confirmModal({
    title: `删除「${task.name}」？`,
    content: '任务与它已有的执行记录会被永久删除，无法恢复。',
    okText: '删除',
    danger: true,
  })
  if (!ok) return
  deletingId.value = task.id
  try {
    await deleteTask(task.id)
    const index = items.value.findIndex((item) => item.id === task.id)
    if (index >= 0) items.value.splice(index, 1)
    if (expandedTaskId.value === task.id) collapseRuns()
    message.success('已删除')
  } catch (err) {
    message.error(errorText(err, '删除失败，请稍后重试'))
  } finally {
    deletingId.value = 0
  }
}

onMounted(() => {
  window.addEventListener('resize', onResize)
  void loadTasks()
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', onResize)
  if (measureTimer) clearTimeout(measureTimer)
  listObserver?.disconnect()
  listObserver = null
})

/** 列表出现或尺寸变化时重新测量截断；ref 在首次渲染后才拿得到。 */
watch(listRef, (element) => {
  listObserver?.disconnect()
  listObserver = null
  if (!element) return
  listObserver = new ResizeObserver(() => scheduleMeasure())
  listObserver.observe(element)
  scheduleMeasure()
})
</script>

<template>
  <div class="tasks-page">
    <div class="page-inner">
      <header class="page-head">
        <div class="head-copy">
          <span class="head-icon"><ClockCircleOutlined /></span>
          <div class="head-text">
            <h1>定时任务管理</h1>
            <p>小橘按间隔重复执行你交代的事，满足完成条件后自动停止。</p>
          </div>
        </div>
        <a-button size="small" :loading="loading" aria-label="刷新列表" @click="loadTasks">
          <template #icon><ReloadOutlined /></template>
          刷新
        </a-button>
      </header>

      <p class="intro">
        任务由小橘在对话里按你的要求创建，最少 5 分钟一次，必须带完成条件，满足后自动终止。
      </p>

      <div v-if="loadError" class="state-card error" role="alert">
        <WarningOutlined class="state-icon" />
        <strong>加载失败</strong>
        <p>{{ loadError }}</p>
        <a-button size="small" @click="loadTasks">重试</a-button>
      </div>

      <div v-else-if="loading && !items.length" class="state-card">
        <span class="state-text">加载中…</span>
      </div>

      <div v-else-if="isEmpty" class="state-card">
        <ClockCircleOutlined class="state-icon" />
        <strong>还没有定时任务</strong>
        <p>去对话里告诉小橘你想定时做什么，它会帮你创建。</p>
      </div>

      <ul v-else ref="listRef" class="card-list">
        <li v-for="task in items" :key="task.id" class="card">
          <div class="card-head">
            <div class="card-title-wrap">
              <strong class="card-title" :title="task.name">{{ task.name }}</strong>
              <span class="tag" :class="task.status === 'active' ? 'running' : 'stopped'">
                {{ statusLabel(task) }}
              </span>
              <span v-if="task.terminated_reason" class="tag muted">
                {{ terminatedText(task.terminated_reason) }}
              </span>
            </div>
          </div>

          <div class="card-meta">
            <span>执行间隔 {{ formatInterval(task.interval_seconds) }}</span>
            <span>{{ runCountText(task) }}</span>
            <span v-if="task.status === 'active'">下次执行 {{ formatDateTime(task.next_run_at) }}</span>
            <span v-else>已终止，不再执行</span>
            <span v-if="task.last_run_at">最近执行 {{ formatDateTime(task.last_run_at) }}</span>
          </div>

          <div class="field-block">
            <span class="field-label">完成条件</span>
            <p class="field-text">{{ task.condition }}</p>
          </div>

          <div v-if="task.last_result" class="field-block">
            <span class="field-label">最近结果</span>
            <p
              class="field-text result-text"
              :class="{ clamped: !isResultOpen(task) }"
              :data-result-id="task.id"
              :data-result-open="isResultOpen(task) ? '1' : '0'"
            >
              {{ task.last_result }}
            </p>
            <button
              v-if="canFoldResult(task)"
              type="button"
              class="link-btn"
              @click="toggleResult(task)"
            >
              {{ isResultOpen(task) ? '收起' : '展开全文' }}
            </button>
          </div>

          <div class="card-actions">
            <a-button
              size="small"
              :loading="runsLoading && expandedTaskId === task.id"
              @click="toggleRuns(task)"
            >
              <template #icon>
                <UpOutlined v-if="expandedTaskId === task.id" />
                <DownOutlined v-else />
              </template>
              {{ expandedTaskId === task.id ? '收起记录' : '查看记录' }}
            </a-button>
            <a-button
              v-if="task.status === 'active'"
              size="small"
              :loading="stoppingId === task.id"
              @click="confirmStop(task)"
            >
              <template #icon><StopOutlined /></template>
              停止
            </a-button>
            <a-button
              size="small"
              danger
              :loading="deletingId === task.id"
              @click="confirmDelete(task)"
            >
              <template #icon><DeleteOutlined /></template>
              删除
            </a-button>
          </div>

          <!-- 执行记录：一次只展开一个任务，数据来自 GET /c/tasks/:id -->
          <div v-if="expandedTaskId === task.id" class="runs">
            <span v-if="runsLoading" class="runs-hint">加载中…</span>
            <div v-else-if="runsError" class="runs-error" role="alert">
              <WarningOutlined class="runs-error-icon" />
              <span class="runs-error-text">{{ runsError }}</span>
              <button type="button" class="link-btn" @click="loadRuns(task)">重试</button>
            </div>
            <p v-else-if="!runs.length" class="runs-hint">还没有执行记录，到点后才会出现第一条。</p>
            <ul v-else class="run-list">
              <li v-for="run in runs" :key="run.id" class="run">
                <div class="run-head">
                  <span class="run-time">{{ formatDateTime(run.ran_at) }}</span>
                  <span v-if="run.error" class="run-tag error">执行失败</span>
                  <span v-else-if="run.condition_met" class="run-tag met">条件已满足</span>
                </div>
                <p v-if="run.error" class="run-error">{{ run.error }}</p>
                <p v-if="run.result" class="run-result">{{ run.result }}</p>
                <p v-if="!run.error && !run.result" class="run-result muted">（本轮没有输出）</p>
              </li>
            </ul>
          </div>
        </li>
      </ul>
    </div>
  </div>
</template>

<style scoped>
/* 页面自身滚动：外层 .chat-content 是 overflow:hidden，这里接管滚动 */
.tasks-page {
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
  margin: 0 0 14px;
  padding: 9px 12px;
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-card);
  background: var(--dt-bg);
  color: var(--dt-text-muted);
  font-size: 11.4px;
  line-height: 18px;
  overflow-wrap: anywhere;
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

.tag {
  padding: 1px 7px;
  border: 1px solid var(--dt-line);
  border-radius: 999px;
  background: var(--dt-bg);
  color: var(--dt-text-muted);
  font-size: 10px;
  white-space: nowrap;
}

/* 状态色只用令牌，深色模式自动跟随 */
.tag.running {
  border-color: transparent;
  background: var(--dt-success-soft);
  color: var(--dt-success-text);
}

.tag.stopped {
  color: var(--dt-text-faint);
}

.tag.muted {
  color: var(--dt-text-faint);
}

.card-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 10px;
  color: var(--dt-text-faint);
  font-size: 10.6px;
}

/* ---------- 条件 / 结果 ---------- */
.field-block {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.field-label {
  color: var(--dt-text-faint);
  font-size: 10.4px;
}

.field-text {
  margin: 0;
  color: var(--dt-text-secondary);
  font-size: 11.6px;
  line-height: 17px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

/* 最近结果默认折叠三行，展开后完整显示。
   折叠态改用 normal 换行：pre-wrap 会让 -webkit-line-clamp 不画省略号，看不出被截断。 */
.result-text.clamped {
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
  white-space: normal;
}

/* 文字按钮：保持极简，不用 antd 默认的蓝色链接 */
.link-btn {
  align-self: flex-start;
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

/* ---------- 操作 ---------- */
.card-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 7px;
  margin-top: 1px;
}

/* ---------- 执行记录 ---------- */
.runs {
  margin-top: 4px;
  padding-top: 9px;
  border-top: 1px solid var(--dt-line-soft);
  min-width: 0;
}

.runs-hint {
  color: var(--dt-text-faint);
  font-size: 11px;
}

.runs-error {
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

.runs-error-icon {
  flex: 0 0 auto;
}

.runs-error-text {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}

.run-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.run {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
  padding: 8px 10px;
  border: 1px solid var(--dt-line-soft);
  border-radius: 9px;
  background: var(--dt-bg);
}

.run-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.run-time {
  color: var(--dt-text-faint);
  font-family: var(--dt-mono);
  font-size: 10.2px;
}

.run-tag {
  padding: 0 6px;
  border-radius: 999px;
  font-size: 10px;
  line-height: 16px;
}

.run-tag.met {
  background: var(--dt-success-soft);
  color: var(--dt-success-text);
}

.run-tag.error {
  background: var(--dt-danger-soft);
  color: var(--dt-danger-text);
}

.run-result {
  margin: 0;
  color: var(--dt-text-secondary);
  font-size: 11.2px;
  line-height: 17px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.run-result.muted {
  color: var(--dt-text-faint);
}

.run-error {
  margin: 0;
  color: var(--dt-danger-text);
  font-size: 11px;
  line-height: 17px;
  overflow-wrap: anywhere;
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
@media (max-width: 640px) {
  .page-inner {
    padding: 14px 12px calc(22px + env(safe-area-inset-bottom));
  }

  .head-text p {
    font-size: 11px;
  }

  /* 手机上按钮平铺，避免右侧留白与挤压 */
  .card-actions > .ant-btn {
    flex: 1 1 auto;
  }
}

/* iPhone 11 等窄屏：再收一点间距，保证不出现横向滚动 */
@media (max-width: 380px) {
  .page-inner {
    padding: 12px 10px calc(20px + env(safe-area-inset-bottom));
  }

  .card {
    padding: 10px 11px 11px;
  }
}
</style>
