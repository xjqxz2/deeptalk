<script setup lang="ts">
/**
 * 「小橘对你的了解」页（路由 /memory）。
 *
 * 为什么要给用户看：记忆是模型从对话里**推断**出来的，可能记错、也可能记了不该记的。
 * 看不到就纠正不了，时间一长它会一直按错的认知回答；所以这个页面必须完全透明，
 * 每条都能改、能删。
 *
 * 交互约定（本项目统一口径）：
 * - 列表更新用 splice 就地替换，不给 ref 赋新数组；
 * - Modal.confirm 返回控制器不是 Promise，必须包一层再 await。
 */
import { computed, onMounted, ref } from 'vue'
import { Modal, message } from 'ant-design-vue'
import { BulbOutlined, DeleteOutlined, EditOutlined, ReloadOutlined } from '@ant-design/icons-vue'
import { ApiError, formatDateTime } from '@deeptalk/shared'
import { deleteMemory, listMemories, setMemoryEnabled, updateMemory } from '@/services/memory'
import type { MemoryItem, MemoryKind } from '@/services/memory'

/** 类别中文名，顺序即展示顺序。 */
const KIND_META: { key: MemoryKind; label: string }[] = [
  // 风格排在最前：它决定小橘怎么跟你说话，比知道你是谁都更直接
  { key: 'style', label: '小橘学到的沟通方式' },
  { key: 'profile', label: '关于你' },
  { key: 'project', label: '你在做的事' },
  { key: 'routine', label: '你的日常' },
  { key: 'preference', label: '你的偏好' },
  { key: 'relation', label: '你身边的人' },
  { key: 'other', label: '其它' },
]

const items = ref<MemoryItem[]>([])
const enabled = ref(true)
const lastRun = ref('')
const lastError = ref('')
const loading = ref(true)
const busy = ref(false)
/** 正在编辑的条目 ID 与草稿。 */
const editingId = ref(0)
const draft = ref('')

/** 按类别分组，空类别不展示。 */
const groups = computed(() =>
  KIND_META.map((meta) => ({
    ...meta,
    items: items.value.filter((item) => item.kind === meta.key),
  })).filter((group) => group.items.length > 0),
)

/** 加载列表。 */
async function load(): Promise<void> {
  loading.value = true
  try {
    const data = await listMemories()
    items.value.splice(0, items.value.length, ...(data.items ?? []))
    enabled.value = data.enabled
    lastRun.value = data.last_run ?? ''
    lastError.value = data.last_error ?? ''
  } catch (error) {
    message.error(error instanceof ApiError ? error.message : '加载失败')
  } finally {
    loading.value = false
  }
}

/** 开关自动学习。 */
async function toggleEnabled(next: boolean): Promise<void> {
  busy.value = true
  try {
    await setMemoryEnabled(next)
    enabled.value = next
    message.success(next ? '已开启：小橘会继续记住你的事' : '已关闭：不再自动记录，已有记忆保留')
  } catch {
    message.error('保存失败，请重试')
  } finally {
    busy.value = false
  }
}

/** 开始编辑。 */
function startEdit(item: MemoryItem): void {
  editingId.value = item.id
  draft.value = item.text
}

/** 保存修改；改过的条目会被固定，之后不会被自动淘汰。 */
async function saveEdit(item: MemoryItem): Promise<void> {
  const text = draft.value.trim()
  if (!text) {
    message.warning('内容不能为空')
    return
  }
  busy.value = true
  try {
    await updateMemory(item.id, text, item.kind)
    const target = items.value.find((row) => row.id === item.id)
    if (target) {
      target.text = text
      target.pinned = true
    }
    editingId.value = 0
    message.success('已修正')
  } catch {
    message.error('修改失败')
  } finally {
    busy.value = false
  }
}

/** 删除一条（二次确认）。 */
async function remove(item: MemoryItem): Promise<void> {
  const confirmed = await new Promise<boolean>((resolve) => {
    Modal.confirm({
      title: '删掉这条记忆？',
      content: item.text,
      okText: '删除',
      okType: 'danger',
      cancelText: '取消',
      onOk: () => resolve(true),
      onCancel: () => resolve(false),
    })
  })
  if (!confirmed) return
  try {
    await deleteMemory(item.id)
    const index = items.value.findIndex((row) => row.id === item.id)
    if (index >= 0) items.value.splice(index, 1)
    message.success('已删除')
  } catch {
    message.error('删除失败')
  }
}

onMounted(load)
</script>

<template>
  <div class="memory-page">
    <header class="page-head">
      <div>
        <h1>小橘对你的了解</h1>
        <p class="subtitle">
          这些是小橘从你们的对话里自己攒下的，用来越来越懂你。记错了可以直接改或删。
        </p>
      </div>
      <div class="head-actions">
        <a-switch
          :checked="enabled"
          :loading="busy"
          checked-children="自动学习"
          un-checked-children="已暂停"
          @change="(v: unknown) => toggleEnabled(Boolean(v))"
        />
        <a-button :loading="loading" @click="load">
          <ReloadOutlined />
          刷新
        </a-button>
      </div>
    </header>

    <a-alert
      v-if="!enabled"
      type="info"
      show-icon
      message="已暂停自动学习"
      description="小橘不会再从新对话里记录内容，已有记忆也不会进入对话上下文。重新打开即恢复。"
      class="hint"
    />
    <a-alert
      v-else-if="lastError"
      type="warning"
      show-icon
      message="上次整理没有成功"
      :description="`${lastError}。会自动重试，也可以稍后回来看。`"
      class="hint"
    />

    <div v-if="loading && items.length === 0" class="skeleton">
      <a-skeleton active :paragraph="{ rows: 6 }" />
    </div>

    <div v-else-if="items.length === 0" class="empty">
      <BulbOutlined />
      <p>还没有记住什么</p>
      <small>多聊几次，小橘会自己总结你的偏好、在做的事和习惯。</small>
    </div>

    <section v-for="group in groups" :key="group.key" class="group">
      <h2>{{ group.label }}</h2>
      <ul class="list">
        <li v-for="item in group.items" :key="item.id" class="row">
          <template v-if="editingId === item.id">
            <a-textarea v-model:value="draft" :rows="2" :maxlength="200" show-count />
            <div class="row-actions">
              <a-button size="small" type="primary" :loading="busy" @click="saveEdit(item)">保存</a-button>
              <a-button size="small" @click="editingId = 0">取消</a-button>
            </div>
          </template>
          <template v-else>
            <div class="row-body">
              <span class="text">{{ item.text }}</span>
              <small class="meta">
                <span v-if="item.pinned" class="pin">已确认</span>
                {{ formatDateTime(item.updated_at) }}
              </small>
            </div>
            <div class="row-actions">
              <a-button size="small" type="text" @click="startEdit(item)">
                <EditOutlined />
              </a-button>
              <a-button size="small" type="text" danger @click="remove(item)">
                <DeleteOutlined />
              </a-button>
            </div>
          </template>
        </li>
      </ul>
    </section>

    <p v-if="lastRun && items.length > 0" class="footnote">
      上次整理：{{ formatDateTime(lastRun) }}
    </p>
  </div>
</template>

<style scoped>
.memory-page {
  max-width: 760px;
  height: 100%;
  margin: 0 auto;
  padding: 24px 16px 64px;
  overflow-y: auto;
  overscroll-behavior: contain;
  -webkit-overflow-scrolling: touch;
}

.page-head {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  justify-content: space-between;
  flex-wrap: wrap;
  margin-bottom: 16px;
}

.page-head h1 {
  margin: 0 0 4px;
  font-size: 20px;
  color: var(--dt-text);
}

.subtitle {
  margin: 0;
  color: var(--dt-text-muted);
  font-size: 13px;
  line-height: 1.6;
}

.head-actions {
  display: flex;
  gap: 8px;
  align-items: center;
}

.hint {
  margin-bottom: 16px;
}

.group {
  margin-bottom: 20px;
}

.group h2 {
  margin: 0 0 8px;
  color: var(--dt-text-muted);
  font-size: 12.5px;
  font-weight: 500;
}

.list {
  margin: 0;
  padding: 0;
  list-style: none;
}

.row {
  display: flex;
  gap: 10px;
  align-items: flex-start;
  padding: 12px 14px;
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-card);
  background: var(--dt-surface);
}

.row + .row {
  margin-top: 8px;
}

.row-body {
  flex: 1;
  min-width: 0;
}

.text {
  display: block;
  color: var(--dt-text);
  font-size: 14px;
  line-height: 1.6;
  word-break: break-word;
}

.meta {
  display: inline-flex;
  gap: 8px;
  align-items: center;
  margin-top: 4px;
  color: var(--dt-text-muted);
  font-size: 12px;
}

.pin {
  padding: 1px 6px;
  border-radius: 99px;
  background: color-mix(in srgb, var(--dt-brand) 12%, transparent);
  color: var(--dt-brand);
}

.row-actions {
  display: flex;
  flex: 0 0 auto;
  gap: 4px;
  align-items: center;
}

.empty {
  padding: 56px 16px;
  text-align: center;
  color: var(--dt-text-muted);
}

.empty p {
  margin: 10px 0 4px;
  color: var(--dt-text);
  font-size: 15px;
}

.footnote {
  margin-top: 24px;
  color: var(--dt-text-muted);
  font-size: 12px;
  text-align: center;
}
</style>
