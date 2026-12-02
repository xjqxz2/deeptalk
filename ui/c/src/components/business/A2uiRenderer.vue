<script setup lang="ts">
/**
 * A2UI 渲染器：把 agent 产出的 v0.9 A2UI 消息交给官方 Lit Renderer。
 * 只在消息确实包含 A2UI 时才动态加载渲染器，避免普通对话承担额外包体。
 */
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { MessageProcessor, SurfaceModel } from '@a2ui/web_core/v0_9'
import type { A2UIMessage } from '@deeptalk/shared'

const props = defineProps<{ messages: A2UIMessage[] }>()

/**
 * 卡片里的按钮被点击时抛给上层，由上层转成一条用户动作发给模型。
 * 传的是动作名与上下文，不是代码——A2UI 本身不执行任何脚本。
 */
const emit = defineEmits<{ action: [{ name: string; context: Record<string, unknown> }] }>()

const host = ref<HTMLElement | null>(null)
const error = ref('')
let processor: MessageProcessor | null = null
let processed = 0
let disposed = false

interface SurfaceElement extends HTMLElement {
  surface: SurfaceModel
}

/**
 * 归一化 Button 的 action。
 * 早期工具描述里给的示例是 {"action":{"name":"confirm"}}，而 A2UI 规范要求
 * {"action":{"event":{"name":...}}}；模型照着旧示例生成会被校验器拒绝。
 * 这里把历史消息里的旧形状补成规范形状，避免老对话永远渲染失败。
 */
function normalizeActions(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(normalizeActions)
  if (!value || typeof value !== 'object') return value
  const node = value as Record<string, unknown>
  // 顶层数组里每个 envelope 都可能带 createSurface / updateComponents
  for (const key of Object.keys(node)) {
    const child = node[key]
    if (key === 'action' && child && typeof child === 'object') {
      const action = child as Record<string, unknown>
      const hasEvent = action.event && typeof action.event === 'object'
      const hasCall = action.functionCall && typeof action.functionCall === 'object'
      // 旧形状：{name, context?} 直接挂在 action 上 → 包成 event
      if (!hasEvent && !hasCall && typeof action.name === 'string') {
        node[key] = { event: action }
        continue
      }
    }
    node[key] = normalizeActions(child)
  }
  return node
}

/** 把校验器抛出的英文技术细节收敛成一句可展示的话，细节留给控制台。 */
function friendlyError(reason: unknown): string {
  const detail = reason instanceof Error ? reason.message : String(reason ?? '')
  console.warn('[a2ui] 渲染失败：', detail)
  if (/Validation failed/i.test(detail)) {
    return '组件格式不符合 A2UI 规范，已跳过这一块界面。可以让小橘重新生成一次。'
  }
  return '界面渲染失败，已跳过这一块。可以让小橘重新生成一次。'
}

/** 将新增的 A2UI envelope 交给 MessageProcessor。 */
function processPending(): void {
  if (!processor || processed >= props.messages.length) return
  const pending = normalizeActions(props.messages.slice(processed)) as typeof props.messages
  try {
    processor.processMessages(pending)
    processed = props.messages.length
    error.value = ''
  } catch (reason) {
    error.value = friendlyError(reason)
  }
}

/**
 * A2UI 组件库自带样式是一套「通用后台」观感：内层卡片是浅灰底、按钮是直角灰块、
 * 标题与正文同号。放进小橘的对话流里像贴了张外来截图。
 *
 * 这里注入一套主题，把它拉齐到应用的设计语言：
 * - 内层卡片透明（外层 Card 已经是卡片，再套一层灰底就成了「卡中卡」）；
 * - 圆角、边框、阴影、字号全部用 --dt-* 令牌，深浅色自动跟随；
 * - 按钮做成应用里的两种形态：主操作填充品牌色，次操作描边。
 * 组件都渲染在 shadow DOM 里，样式必须注入到各自的 shadowRoot 才生效。
 */
function surfaceThemeCSS(): string {
  return `
    :host, a2ui-surface { display: block; }
    * { box-sizing: border-box; }

    /* ---------- 卡片：只保留外层一张，内层去掉灰底与边框 ---------- */
    .a2ui-card {
      background: transparent;
      border: 0;
      border-radius: 0;
      padding: 0;
      margin: 0;
      box-shadow: none;
    }
    /* 对话里最外层的那张卡片承载边框与内边距 */
    :host(a2ui-card) > .a2ui-card {
      background: var(--dt-surface, #fff);
      border: 1px solid var(--dt-line, #eaecf0);
      border-radius: var(--dt-radius-card, 14px);
      padding: 16px 18px;
      box-shadow: var(--dt-shadow-card, 0 1px 2px rgba(16,24,40,.04));
    }

    /* ---------- 文本层级 ---------- */
    .a2ui-text { color: var(--dt-text, #101828); font-size: 14.5px; line-height: 1.68; }
    .a2ui-text-h1 { font-size: 22px; font-weight: 650; line-height: 1.35; margin: 0 0 10px; }
    .a2ui-text-h2 { font-size: 19px; font-weight: 650; line-height: 1.4; margin: 0 0 9px; }
    .a2ui-text-h3 { font-size: 16.5px; font-weight: 650; line-height: 1.45; margin: 0 0 8px; }
    .a2ui-text-h4 { font-size: 15px; font-weight: 600; line-height: 1.5; margin: 0 0 6px; }
    .a2ui-text-h5 { font-size: 14px; font-weight: 600; line-height: 1.5; margin: 0 0 4px; }
    .a2ui-text-body { color: var(--dt-text-secondary, #475467); }
    .a2ui-text-caption {
      font-style: normal;
      font-size: 12.5px;
      color: var(--dt-text-muted, #667085);
      line-height: 1.6;
    }
    .a2ui-text-caption em { font-style: normal; }

    /* 段落之间留出呼吸感：相邻文本块给一点上间距，标题后的正文不重复加 */
    a2ui-basic-text + a2ui-basic-text { margin-top: 6px; }
    a2ui-basic-text + a2ui-basic-row,
    a2ui-basic-text + a2ui-divider,
    a2ui-basic-text + a2ui-basic-column,
    a2ui-basic-row + a2ui-basic-column { margin-top: 14px; }

    /* ---------- 布局：行列间距 ---------- */
    .a2ui-column, .a2ui-row, .a2ui-list { gap: 10px; }
    .a2ui-row { align-items: center; flex-wrap: wrap; }
    .a2ui-row > a2ui-basic-button { flex: 0 0 auto; }

    /* ---------- 按钮 ---------- */
    .a2ui-button {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 6px;
      min-height: 34px;
      padding: 0 14px;
      border-radius: var(--dt-radius-button, 10px);
      border: 1px solid var(--dt-line, #eaecf0);
      background: var(--dt-surface, #fff);
      color: var(--dt-text, #101828);
      font-size: 13.5px;
      font-weight: 550;
      line-height: 1;
      cursor: pointer;
      transition: background .16s ease, border-color .16s ease, color .16s ease;
    }
    .a2ui-button .a2ui-text { font-size: 13.5px; font-weight: 550; color: inherit; }
    .a2ui-button:hover {
      background: var(--dt-hover, #f4f6fa);
      border-color: var(--dt-line-soft, #eff1f5);
    }
    /* 一组按钮里的第一个作为主操作，填充品牌色 */
    .a2ui-row > a2ui-basic-button:first-child .a2ui-button,
    .a2ui-column > a2ui-basic-button:first-child .a2ui-button {
      background: var(--dt-brand, #4d6bfe);
      border-color: var(--dt-brand, #4d6bfe);
      color: #fff;
    }
    .a2ui-row > a2ui-basic-button:first-child .a2ui-button:hover,
    .a2ui-column > a2ui-basic-button:first-child .a2ui-button:hover {
      background: var(--dt-brand-hover, #3b5bdb);
      border-color: var(--dt-brand-hover, #3b5bdb);
    }
    .a2ui-button:active { transform: translateY(.5px); }
    .a2ui-button:focus-visible {
      outline: 2px solid var(--dt-focus-ring, rgba(77,107,254,.35));
      outline-offset: 2px;
    }

    /* ---------- 分割线 ---------- */
    .a2ui-divider {
      border: 0;
      border-top: 1px solid var(--dt-line-soft, #eff1f5);
      margin: 14px 0;
    }

    /* ---------- 列表 ---------- */
    .a2ui-list { display: flex; flex-direction: column; gap: 8px; }
    .a2ui-list-item { color: var(--dt-text-secondary, #475467); }

    /* ---------- 表格（组件库默认只考虑浅色，深色下表头会白底白字） ---------- */
    table { border-collapse: separate; border-spacing: 0; width: 100%; margin: 10px 0; font-size: 13px; }
    th, td {
      border: 0;
      border-bottom: 1px solid var(--dt-line-soft, #eff1f5);
      padding: 8px 10px;
      text-align: left;
      color: var(--dt-text-secondary, #475467);
    }
    th {
      background: var(--dt-hover, #f4f6fa);
      color: var(--dt-text-muted, #667085);
      font-weight: 600;
      font-size: 12.5px;
      border-bottom: 1px solid var(--dt-line, #eaecf0);
    }
    thead th:first-child { border-top-left-radius: var(--dt-radius-input, 10px); }
    thead th:last-child { border-top-right-radius: var(--dt-radius-input, 10px); }
    tbody tr:last-child td { border-bottom: 0; }
    tbody tr:hover td { background: color-mix(in srgb, var(--dt-hover, #f4f6fa) 60%, transparent); }

    /* ---------- 图片与图标 ---------- */
    img { max-width: 100%; border-radius: var(--dt-radius-input, 10px); display: block; }

    /* ---------- 表单控件（模型偶尔会用） ---------- */
    input, select, textarea {
      font: inherit;
      color: var(--dt-text, #101828);
      background: var(--dt-surface, #fff);
      border: 1px solid var(--dt-line, #eaecf0);
      border-radius: var(--dt-radius-input, 10px);
      padding: 7px 10px;
      min-height: 34px;
    }
    input:focus, select:focus, textarea:focus {
      outline: none;
      border-color: var(--dt-brand, #4d6bfe);
      box-shadow: 0 0 0 3px var(--dt-focus-ring, rgba(77,107,254,.18));
    }
    input[type="checkbox"], input[type="radio"] { min-height: 0; accent-color: var(--dt-brand, #4d6bfe); }
  `
}

onMounted(async () => {
  if (!props.messages.length || !host.value) return
  try {
    const [{ MessageProcessor }, { basicCatalog }] = await Promise.all([
      import('@a2ui/web_core/v0_9'),
      import('@a2ui/lit/v0_9'),
    ])
    if (disposed || !host.value) return
    // 第二个参数是动作回调：A2UI 的 action.event 会走到这里。
    // 没有它的话，卡片上的按钮点下去毫无反应（曾经就是这样）。
    processor = new MessageProcessor([basicCatalog], (action) => {
      const name = String(action?.name ?? '').trim()
      if (!name) return
      const context = (action?.context ?? {}) as Record<string, unknown>
      emit('action', { name, context })
    })
    processor.onSurfaceCreated((surface) => {
      const element = document.createElement('a2ui-surface') as SurfaceElement
      element.className = 'a2ui-surface'
      element.dataset.surfaceId = surface.id
      element.surface = surface
      host.value?.appendChild(element)
    })
    processor.onSurfaceDeleted((surfaceId) => {
      const element = host.value?.querySelector<SurfaceElement>(`[data-surface-id="${surfaceId}"]`)
      element?.remove()
    })
    processPending()
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : 'A2UI 渲染器加载失败'
  }
})

watch(
  () => props.messages,
  () => processPending(),
  { deep: true },
)

onBeforeUnmount(() => {
  disposed = true
  processor?.dispose()
  processor = null
  host.value?.replaceChildren()
})
</script>

<template>
  <div class="a2ui-wrap">
    <div ref="host" class="a2ui-host" />
    <p v-if="error" class="a2ui-error">界面暂时无法渲染：{{ error }}</p>
  </div>
</template>

<style scoped>
.a2ui-wrap {
  width: 100%;
  margin: 10px 0 14px;
}

/* A2UI 的组件渲染在 light DOM（实测没有 shadowRoot），
   因此直接用类选择器覆盖即可；配色全部走 --dt-* 令牌，深浅色自动跟随。 */
.a2ui-host {
  display: block;
  width: 100%;
  overflow-x: auto;
}

/* ---------- 卡片 ---------- */
.a2ui-host :deep(.a2ui-card) {
  background: var(--dt-surface);
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-card);
  padding: 16px 18px;
  box-shadow: var(--dt-shadow-card);
  color: var(--dt-text);
}
/* 嵌套在卡片里的卡片不再画第二层边框，避免卡中卡 */
.a2ui-host :deep(.a2ui-card .a2ui-card) {
  border: 0;
  padding: 0;
  box-shadow: none;
  background: transparent;
}

/* ---------- 文本层级 ---------- */
.a2ui-host :deep(.a2ui-text) {
  color: var(--dt-text);
  font-size: 14.5px;
  line-height: 1.68;
}
.a2ui-host :deep(.a2ui-text-h1) { font-size: 22px; font-weight: 650; line-height: 1.35; margin: 0 0 10px; }
.a2ui-host :deep(.a2ui-text-h2) { font-size: 19px; font-weight: 650; line-height: 1.4; margin: 0 0 9px; }
.a2ui-host :deep(.a2ui-text-h3) { font-size: 16.5px; font-weight: 650; line-height: 1.45; margin: 0 0 8px; }
.a2ui-host :deep(.a2ui-text-h4) { font-size: 15px; font-weight: 600; line-height: 1.5; margin: 0 0 6px; }
.a2ui-host :deep(.a2ui-text-h5) { font-size: 14px; font-weight: 600; line-height: 1.5; margin: 0 0 4px; }
.a2ui-host :deep(.a2ui-text-body) { color: var(--dt-text-secondary); }
.a2ui-host :deep(.a2ui-text-caption) {
  font-style: normal;
  font-size: 12.5px;
  color: var(--dt-text-muted);
  line-height: 1.6;
}
.a2ui-host :deep(.a2ui-text-caption em) { font-style: normal; }

/* 相邻文本块留出间距，标题后的正文不再叠一层 */
.a2ui-host :deep(a2ui-basic-text + a2ui-basic-text) { display: block; margin-top: 6px; }
.a2ui-host :deep(a2ui-basic-text + a2ui-basic-row),
.a2ui-host :deep(a2ui-basic-text + a2ui-divider),
.a2ui-host :deep(a2ui-basic-text + a2ui-basic-column) { display: block; margin-top: 14px; }

/* ---------- 布局 ---------- */
.a2ui-host :deep(.a2ui-column),
.a2ui-host :deep(.a2ui-row),
.a2ui-host :deep(.a2ui-list) { gap: 10px; }
.a2ui-host :deep(.a2ui-row) { align-items: center; flex-wrap: wrap; }

/* ---------- 按钮 ---------- */
.a2ui-host :deep(.a2ui-button) {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 34px;
  padding: 0 14px;
  border-radius: var(--dt-radius-button);
  border: 1px solid var(--dt-line);
  background: var(--dt-surface);
  color: var(--dt-text);
  font-family: inherit;
  font-size: 13.5px;
  font-weight: 550;
  line-height: 1;
  cursor: pointer;
  transition: background 0.16s ease, border-color 0.16s ease, color 0.16s ease;
}
.a2ui-host :deep(.a2ui-button .a2ui-text) {
  font-size: 13.5px;
  font-weight: 550;
  color: inherit;
}
.a2ui-host :deep(.a2ui-button:hover) {
  background: var(--dt-hover);
  border-color: var(--dt-line-soft);
}
/* 一组按钮的第一个作为主操作，填充品牌色 */
.a2ui-host :deep(a2ui-basic-row > a2ui-basic-button:first-child .a2ui-button),
.a2ui-host :deep(a2ui-basic-column > a2ui-basic-button:first-child .a2ui-button) {
  background: var(--dt-brand);
  border-color: var(--dt-brand);
  color: #fff;
}
.a2ui-host :deep(a2ui-basic-row > a2ui-basic-button:first-child .a2ui-button:hover),
.a2ui-host :deep(a2ui-basic-column > a2ui-basic-button:first-child .a2ui-button:hover) {
  background: var(--dt-brand-hover);
  border-color: var(--dt-brand-hover);
}
.a2ui-host :deep(.a2ui-button:active) { transform: translateY(0.5px); }
.a2ui-host :deep(.a2ui-button:focus-visible) {
  outline: 2px solid var(--dt-focus-ring);
  outline-offset: 2px;
}

/* ---------- 分割线 ---------- */
.a2ui-host :deep(.a2ui-divider) {
  border: 0;
  border-top: 1px solid var(--dt-line-soft);
  margin: 14px 0;
  height: 0;
}

/* ---------- 表格 ---------- */
.a2ui-host :deep(table) {
  border-collapse: separate;
  border-spacing: 0;
  width: 100%;
  margin: 10px 0;
  font-size: 13px;
}
.a2ui-host :deep(th),
.a2ui-host :deep(td) {
  border: 0;
  border-bottom: 1px solid var(--dt-line-soft);
  padding: 8px 10px;
  text-align: left;
  color: var(--dt-text-secondary);
}
.a2ui-host :deep(th) {
  background: var(--dt-hover);
  color: var(--dt-text-muted);
  font-weight: 600;
  font-size: 12.5px;
  border-bottom: 1px solid var(--dt-line);
}
.a2ui-host :deep(thead th:first-child) { border-top-left-radius: var(--dt-radius-input); }
.a2ui-host :deep(thead th:last-child) { border-top-right-radius: var(--dt-radius-input); }
.a2ui-host :deep(tbody tr:last-child td) { border-bottom: 0; }

/* ---------- 图片 ---------- */
.a2ui-host :deep(img) {
  max-width: 100%;
  border-radius: var(--dt-radius-input);
  display: block;
}

/* ---------- 表单控件（模型偶尔会用） ---------- */
.a2ui-host :deep(input),
.a2ui-host :deep(select),
.a2ui-host :deep(textarea) {
  font: inherit;
  color: var(--dt-text);
  background: var(--dt-surface);
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-input);
  padding: 7px 10px;
  min-height: 34px;
}
.a2ui-host :deep(input:focus),
.a2ui-host :deep(select:focus),
.a2ui-host :deep(textarea:focus) {
  outline: none;
  border-color: var(--dt-brand);
  box-shadow: 0 0 0 3px var(--dt-focus-ring);
}
.a2ui-host :deep(input[type='checkbox']),
.a2ui-host :deep(input[type='radio']) {
  min-height: 0;
  accent-color: var(--dt-brand);
}

.a2ui-error {
  margin: 8px 0 0;
  color: var(--dt-danger-text);
  font-size: 12.5px;
  line-height: 1.6;
}
</style>
