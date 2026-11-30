<script setup lang="ts">
/**
 * 配额条：展示某一类资源的「已用 / 上限」。
 * 说明：上限为 -1 表示不限，此时显示「不限」并且不画进度条。
 */
import { computed } from 'vue'
import { planLabel } from '@deeptalk/shared'

const props = defineProps<{
  /** 资源名称，如「MCP 服务器」「Skill」 */
  label: string
  /** 已用数量 */
  used: number
  /** 上限；-1 表示不限 */
  limit: number
  /** 当前套餐编码，如 free / pro */
  plan: string
  /** 是否已达上限（达到后禁止新增） */
  full: boolean
  /** 配额是否已加载；未加载时显示占位符，避免把「未知」误显示成「不限」 */
  ready?: boolean
}>()

/** 上限文案：-1 显示「不限」，其余显示数字。 */
const limitText = computed(() => (props.limit < 0 ? '不限' : String(props.limit)))

/** 已用比例；不限、上限为 0 或未加载时返回 0，此时不画进度条。 */
const percent = computed(() => {
  if (!props.ready || props.limit <= 0) return 0
  return Math.min(100, Math.round((props.used / props.limit) * 100))
})
</script>

<template>
  <div class="quota-bar" :class="{ full }">
    <div class="quota-main">
      <span class="quota-label">{{ label }}</span>
      <span class="quota-value">
        <span class="quota-prefix">已用</span>
        <template v-if="ready">
          <strong>{{ used }}</strong>
          <span class="quota-sep">/</span>
          <span>{{ limitText }}</span>
        </template>
        <template v-else>
          <strong>—</strong>
          <span class="quota-sep">/</span>
          <span>—</span>
        </template>
      </span>
    </div>
    <div class="quota-side">
      <span class="quota-plan">{{ ready ? planLabel(plan) : '—' }}</span>
      <span v-if="full" class="quota-full">已达上限</span>
    </div>
    <div v-if="ready && limit > 0" class="quota-track" aria-hidden="true">
      <i class="quota-fill" :class="{ warn: percent >= 80 }" :style="{ width: `${percent}%` }" />
    </div>
  </div>
</template>

<style scoped>
.quota-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 10px;
  padding: 10px 12px;
  border: 1px solid var(--dt-line);
  border-radius: 11px;
  background: var(--dt-bg);
}

.quota-main {
  display: flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
}

.quota-label {
  color: var(--dt-text-secondary);
  font-size: 12px;
  font-weight: 650;
}

.quota-value {
  color: var(--dt-text-muted);
  font-size: 11.6px;
}

.quota-value strong {
  color: var(--dt-text);
  font-size: 13.4px;
  font-weight: 700;
}

.quota-prefix {
  margin-right: 3px;
  color: var(--dt-text-faint);
}

.quota-sep {
  margin: 0 3px;
  color: var(--dt-text-disabled);
}

.quota-side {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-left: auto;
}

.quota-plan {
  padding: 1px 8px;
  border: 1px solid var(--dt-line);
  border-radius: 999px;
  background: var(--dt-surface);
  color: var(--dt-text-muted);
  font-size: 10.4px;
}

.quota-full {
  color: var(--dt-warning-text);
  font-size: 10.6px;
  font-weight: 600;
}

.quota-track {
  flex: 0 0 100%;
  height: 4px;
  overflow: hidden;
  border-radius: 999px;
  background: var(--dt-line-soft);
}

.quota-fill {
  display: block;
  height: 100%;
  border-radius: 999px;
  background: var(--dt-brand);
  transition: width 0.2s ease;
}

/* 快满时用警示色，避免用户点新建才发现超限 */
.quota-fill.warn {
  background: var(--dt-warning);
}
</style>
