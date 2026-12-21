<script setup lang="ts">
/**
 * 语音统计：查看每次成功语音输入的时长与计费秒数，按每时 / 每天 / 每月 / 每年切换。
 *
 * 数据来源 GET /b/speech/stats（后端按服务器本地时区聚合、空桶补零）；
 * 页面只负责展示与估算费用：计费口径与 DeepSeek ASR 一致（逐条向上取整到秒），
 * 费用按限时价 0.39 元/小时估算，实际扣费以 DeepSeek 开放平台账单为准。
 */
import { computed, onMounted, ref } from 'vue'
import { message } from 'ant-design-vue'
import { AudioOutlined, DownloadOutlined, ReloadOutlined } from '@ant-design/icons-vue'
import { formatNumber } from '@deeptalk/shared'
import type { SpeechStats, SpeechStatsGranularity, SpeechUsageBucket } from '@deeptalk/shared'
import { fetchSpeechStats } from '@/services/admin'
import PageHeader from '@/components/base/PageHeader.vue'
import StatCard from '@/components/base/StatCard.vue'

/** DeepSeek ASR 当前限时价（元/小时）；仅用于页面估算，不改后端计费。 */
const LIMITED_PRICE_PER_HOUR = 0.39

/** 各粒度的窗口说明。 */
const GRANULARITY_HINT: Record<SpeechStatsGranularity, string> = {
  hour: '最近 24 小时，按小时',
  day: '最近 30 天，按自然日',
  month: '最近 12 个月，按自然月',
  year: '最近 5 年，按自然年',
}

/** 各粒度的中文名称（用于标题与导出）。 */
const GRANULARITY_LABEL: Record<SpeechStatsGranularity, string> = {
  hour: '每时',
  day: '每天',
  month: '每月',
  year: '每年',
}

const loading = ref(true)
const granularity = ref<SpeechStatsGranularity>('day')
const buckets = ref<SpeechUsageBucket[]>([])
const totals = ref<SpeechStats['totals']>({ count: 0, duration_ms: 0, billable_seconds: 0 })

/** 柱状图最高桶的时长，用来换算柱高百分比。 */
const maxDuration = computed(() => Math.max(1, ...buckets.value.map((item) => item.duration_ms)))
/** 预计费用（元）：按计费秒数 × 限时价折算。 */
const estimatedCost = computed(() => (totals.value.billable_seconds / 3600) * LIMITED_PRICE_PER_HOUR)

/** 把秒数格式化为「X 小时 Y 分」「Y 分 Z 秒」或「Z 秒」，不展示无意义的 0 尾项。 */
function formatSeconds(totalSeconds: number): string {
  const total = Math.max(0, Math.round(totalSeconds))
  if (total === 0) return '0 秒'
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = total % 60
  if (hours > 0) return minutes > 0 ? `${hours} 小时 ${minutes} 分` : `${hours} 小时`
  if (minutes > 0) return seconds > 0 ? `${minutes} 分 ${seconds} 秒` : `${minutes} 分`
  return `${seconds} 秒`
}

/** 毫秒时长展示：不足 1 秒时保留毫秒，避免短录音显示成 0 秒。 */
function formatDuration(ms: number): string {
  if (ms <= 0) return '0 秒'
  if (ms < 1000) return `${Math.round(ms)} 毫秒`
  return formatSeconds(ms / 1000)
}

/** 费用展示：小于 1 分钱时保留 4 位小数，否则保留 2 位。 */
function formatCost(yuan: number): string {
  if (!Number.isFinite(yuan) || yuan <= 0) return '¥0.00'
  if (yuan < 0.01) return `¥${yuan.toFixed(4)}`
  return `¥${yuan.toFixed(2)}`
}

/** 单个桶的预计费用（元）。 */
function bucketCost(bucket: SpeechUsageBucket): number {
  return (bucket.billable_seconds / 3600) * LIMITED_PRICE_PER_HOUR
}

/** 该桶占窗口计费时长的百分比；窗口为空时为 0。 */
function sharePercent(bucket: SpeechUsageBucket): number {
  if (!totals.value.billable_seconds) return 0
  return Math.round((bucket.billable_seconds / totals.value.billable_seconds) * 100)
}

/** 柱高百分比；非零数据至少 2% 保证肉眼可见。 */
function barHeight(ms: number): string {
  if (!ms) return '0%'
  return `${Math.max(2, Math.round((ms / maxDuration.value) * 100))}%`
}

/** 横轴标签抽稀：桶多时隔几个显示一个，末尾始终显示。 */
function showLabel(index: number): boolean {
  const total = buckets.value.length
  if (total <= 12) return true
  const step = total <= 24 ? 2 : 3
  return index % step === 0 || index === total - 1
}

/** 柱状图悬停提示：时间、次数、实际时长、计费时长与预计费用。 */
function bucketTooltip(bucket: SpeechUsageBucket): string {
  return `${bucket.key} · ${bucket.count} 次 · ${formatDuration(bucket.duration_ms)} · 计费 ${formatSeconds(bucket.billable_seconds)} · 预计 ${formatCost(bucketCost(bucket))}`
}

/** 按当前粒度加载统计。 */
async function load(showError = true): Promise<void> {
  loading.value = true
  try {
    const data = await fetchSpeechStats(granularity.value)
    buckets.value = data.buckets
    totals.value = data.totals
  } catch (error) {
    if (showError) message.error(error instanceof Error ? error.message : '语音统计加载失败')
    buckets.value = []
    totals.value = { count: 0, duration_ms: 0, billable_seconds: 0 }
  } finally {
    loading.value = false
  }
}

/** 切换粒度并重新拉取。 */
async function changeGranularity(value: SpeechStatsGranularity): Promise<void> {
  granularity.value = value
  await load()
}

/** 导出当前粒度的明细 CSV。 */
function exportCsv(): void {
  const header = ['时间', '次数', '语音时长(秒)', '计费时长(秒)', '预计费用(元)', '计费占比%']
  const rows = buckets.value.map((item) => [
    item.key,
    String(item.count),
    (item.duration_ms / 1000).toFixed(2),
    String(item.billable_seconds),
    bucketCost(item).toFixed(4),
    String(sharePercent(item)),
  ])
  const csv = [header, ...rows].map((row) => row.map((cell) => `"${cell}"`).join(',')).join('\n')
  const blob = new Blob(['\uFEFF' + csv], { type: 'text/csv;charset=utf-8' })
  const link = document.createElement('a')
  link.href = URL.createObjectURL(blob)
  link.download = `deeptalk-speech-${granularity.value}-${new Date().toISOString().slice(0, 10)}.csv`
  link.click()
  URL.revokeObjectURL(link.href)
  message.success('已导出 CSV')
}

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="speech-page">
    <PageHeader
      title="语音统计"
      subtitle="记录每次成功语音输入的音频时长；按每时 / 每天 / 每月 / 每年查看趋势与预计费用。"
    >
      <template #actions>
        <a-segmented
          :value="granularity"
          :options="[
            { label: '每时', value: 'hour' },
            { label: '每天', value: 'day' },
            { label: '每月', value: 'month' },
            { label: '每年', value: 'year' },
          ]"
          @change="changeGranularity"
        />
        <a-button :disabled="!buckets.length || totals.count === 0" @click="exportCsv">
          <DownloadOutlined />
          导出
        </a-button>
        <a-button :loading="loading" @click="load()">
          <ReloadOutlined />
          刷新
        </a-button>
      </template>
    </PageHeader>

    <div class="stat-grid">
      <StatCard
        label="语音输入次数"
        :value="formatNumber(totals.count)"
        :sub="`${GRANULARITY_LABEL[granularity]} · ${GRANULARITY_HINT[granularity]}`"
      />
      <StatCard label="语音总时长" :value="formatDuration(totals.duration_ms)" sub="按音频实际时长累计" />
      <StatCard
        label="计费时长"
        :value="formatSeconds(totals.billable_seconds)"
        sub="逐条向上取整到秒（DeepSeek 计费口径）"
      />
      <StatCard label="预计费用" :value="formatCost(estimatedCost)" sub="按限时价 0.39 元/小时估算" />
    </div>

    <section class="panel chart-panel">
      <div class="panel-head">
        <div>
          <h2>语音时长趋势</h2>
          <p>{{ GRANULARITY_LABEL[granularity] }} · {{ GRANULARITY_HINT[granularity] }} · 鼠标悬停查看单桶明细</p>
        </div>
        <span class="chart-total">{{ formatDuration(totals.duration_ms) }}</span>
      </div>

      <div v-if="loading" class="chart-loading">
        <a-skeleton :paragraph="{ rows: 4 }" active />
      </div>
      <div v-else-if="totals.count === 0" class="empty-state chart-empty">
        暂无语音用量数据，C 端使用语音输入后会出现在这里
      </div>
      <div
        v-else
        class="chart"
        role="img"
        :aria-label="`语音时长趋势柱状图（${GRANULARITY_LABEL[granularity]}）`"
      >
        <div class="grid-lines" aria-hidden="true">
          <span /><span /><span /><span />
        </div>
        <a-tooltip
          v-for="(item, index) in buckets"
          :key="item.key"
          :title="bucketTooltip(item)"
          placement="top"
        >
          <div class="bar-slot">
            <div class="bar-track">
              <span
                class="bar"
                :class="{ 'is-empty': !item.duration_ms }"
                :style="{ height: barHeight(item.duration_ms) }"
              />
            </div>
            <small v-if="showLabel(index)" class="bar-label">{{ item.label }}</small>
            <small v-else class="bar-label">&nbsp;</small>
          </div>
        </a-tooltip>
      </div>
    </section>

    <section class="panel">
      <div class="panel-head">
        <div>
          <h2>明细（{{ GRANULARITY_LABEL[granularity] }}）</h2>
          <p>与上方柱状图同源；费用按 DeepSeek 限时价 0.39 元/小时估算，实际以 DeepSeek 开放平台账单为准</p>
        </div>
        <AudioOutlined class="panel-icon" />
      </div>
      <div class="table-wrap">
        <table class="speech-table">
          <thead>
            <tr>
              <th>时间</th>
              <th>次数</th>
              <th>语音时长</th>
              <th>计费时长</th>
              <th>预计费用</th>
              <th>计费占比</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in buckets" :key="item.key" :class="{ 'is-zero': !item.count }">
              <td>{{ item.key }}</td>
              <td>{{ formatNumber(item.count) }}</td>
              <td>{{ formatDuration(item.duration_ms) }}</td>
              <td>{{ formatSeconds(item.billable_seconds) }}</td>
              <td>{{ formatCost(bucketCost(item)) }}</td>
              <td>
                <span class="share">
                  <i :style="{ width: `${sharePercent(item)}%` }" />
                </span>
                {{ sharePercent(item) }}%
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="!loading && totals.count === 0" class="empty-state">暂无语音用量数据</div>
    </section>
  </div>
</template>

<style scoped>
.speech-page {
  max-width: 1400px;
}

.stat-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  margin-bottom: 16px;
}

.panel {
  margin-bottom: 16px;
  padding: 16px 18px;
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-card);
  background: var(--dt-surface);
  box-shadow: var(--dt-shadow-card);
}

.panel-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
}

.panel-head h2 {
  margin: 0 0 3px;
  color: var(--dt-text);
  font-size: 13px;
  font-weight: 650;
}

.panel-head p {
  margin: 0;
  color: var(--dt-text-faint);
  font-size: 10.2px;
}

.panel-icon {
  color: var(--dt-text-faint);
  font-size: 16px;
}

.chart-total {
  color: var(--dt-brand);
  font-size: 11.4px;
  font-weight: 650;
}

.chart {
  position: relative;
  display: flex;
  align-items: flex-end;
  gap: 6px;
  height: 230px;
  padding-top: 8px;
}

.grid-lines {
  position: absolute;
  inset: 8px 0 22px;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  pointer-events: none;
}

.grid-lines span {
  display: block;
  border-top: 1px dashed var(--dt-line-soft);
}

.bar-slot {
  position: relative;
  z-index: 1;
  display: flex;
  flex: 1;
  flex-direction: column;
  align-items: center;
  height: 100%;
  min-width: 0;
}

.bar-track {
  display: flex;
  align-items: flex-end;
  justify-content: center;
  width: 100%;
  height: 198px;
}

.bar {
  width: 72%;
  max-width: 28px;
  border-radius: 5px 5px 3px 3px;
  background: linear-gradient(180deg, var(--dt-brand) 0%, var(--dt-brand-hover) 100%);
  transition: height 0.3s ease;
}

.bar.is-empty {
  height: 2px !important;
  background: var(--dt-line);
}

.bar-slot:hover .bar {
  filter: brightness(1.08);
}

.bar-label {
  margin-top: 6px;
  color: var(--dt-text-faint);
  font-size: 9px;
  white-space: nowrap;
}

.chart-loading {
  height: 230px;
}

.chart-empty {
  display: grid;
  place-items: center;
  height: 230px;
  padding: 0;
}

.table-wrap {
  overflow-x: auto;
}

.speech-table {
  width: 100%;
  border-collapse: collapse;
}

.speech-table th {
  padding: 8px 10px;
  border-bottom: 1px solid var(--dt-line-soft);
  color: var(--dt-text-faint);
  font-size: 9.8px;
  font-weight: 550;
  text-align: left;
  white-space: nowrap;
}

.speech-table td {
  padding: 9px 10px;
  border-bottom: 1px solid var(--dt-line-soft);
  color: var(--dt-text-secondary);
  font-size: 10.8px;
  white-space: nowrap;
}

.speech-table tr:last-child td {
  border-bottom: none;
}

.speech-table tr.is-zero td {
  color: var(--dt-text-faint);
}

.share {
  display: inline-block;
  width: 46px;
  height: 4px;
  margin-right: 6px;
  border-radius: 999px;
  background: var(--dt-line);
  overflow: hidden;
  vertical-align: middle;
}

.share i {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--dt-brand);
}

.empty-state {
  padding: 30px;
  color: var(--dt-text-faint);
  font-size: 11px;
  text-align: center;
}

@media (max-width: 1024px) {
  .stat-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 640px) {
  .stat-grid {
    grid-template-columns: 1fr;
  }

  .chart {
    gap: 2px;
    height: 190px;
  }

  .bar-track {
    height: 158px;
  }
}
</style>
