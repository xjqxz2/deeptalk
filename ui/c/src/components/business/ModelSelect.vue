<script setup lang="ts">
/** 模型选择器：只列管理员启用的模型，切换只影响下一条消息。 */
import { computed } from 'vue'
import { message } from 'ant-design-vue'
import { LockOutlined } from '@ant-design/icons-vue'
import { useChatStore } from '@/stores/chat'

const chat = useChatStore()

/** 管理员指定了模型：选择器锁住，并把原因说清楚（手机没有 hover，点击也要能看懂）。 */
const pinned = computed(() => chat.pinnedModelId > 0)

/** 被管理员指定的模型名；未加载到时给通用文案。 */
const pinnedLabel = computed(
  () => chat.models.find((model) => model.id === chat.pinnedModelId)?.display_name || '管理员指定',
)

/** 锁定态点击：说明为什么不能选、去哪里取消指定。 */
function explainPinned(): void {
  message.info('该账号的模型由管理员指定，不能自行切换；如需更改请在后台「用户管理 → 使用的模型」中取消指定')
}

const options = computed(() =>
  chat.models.map((model) => ({
    value: model.id,
    label: model.display_name,
    title: `${model.provider_name} · ${model.description}`,
  })),
)
</script>

<template>
  <!-- 管理员指定模型：显示锁定态并说明原因（不再是一个点不动的灰色下拉框） -->
  <button
    v-if="pinned"
    type="button"
    class="model-select model-pinned"
    title="该账号的模型由管理员指定，不能自行切换"
    aria-label="模型由管理员指定，点击查看说明"
    @click="explainPinned"
  >
    <LockOutlined class="model-pinned-icon" />
    <span class="model-pinned-name">{{ pinnedLabel }}</span>
  </button>
  <a-select
    v-else
    class="model-select"
    :value="chat.selectedModelId || undefined"
    :options="options"
    :bordered="false"
    size="small"
    placeholder="未配置模型"
    :dropdown-match-select-width="false"
    :disabled="chat.generating"
    aria-label="选择模型"
    @change="(value: number) => chat.setModel(value)"
  />
</template>

<style scoped>
.model-select {
  width: 156px;
}

.model-select :deep(.ant-select-selector) {
  background: transparent !important;
  border: none !important;
  box-shadow: none !important;
  padding: 0 22px 0 8px !important;
}

.model-select :deep(.ant-select-selection-item) {
  color: var(--dt-text-secondary);
  font-size: 11.8px;
  font-weight: 620;
  line-height: 28px;
}

.model-select :deep(.ant-select-arrow) {
  color: var(--dt-text-faint);
  font-size: 9px;
  inset-inline-end: 6px;
}

.model-pinned {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 8px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: var(--dt-text-secondary);
  font-size: 11.8px;
  font-weight: 620;
  cursor: pointer;
}

.model-pinned:hover {
  background: var(--dt-hover);
}

.model-pinned-icon {
  flex: 0 0 auto;
  color: var(--dt-text-faint);
  font-size: 10px;
}

.model-pinned-name {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.model-pinned:hover .model-pinned-name {
  color: var(--dt-brand-hover);
}

@media (max-width: 900px) {
  .model-select {
    width: 118px;
  }
}
</style>
