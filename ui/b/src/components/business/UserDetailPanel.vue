<script setup lang="ts">
/**
 * 用户详情栏：账号信息、套餐额度与安全处置。
 * 隐私边界：这里只展示账号字段与用量，不读取任何对话正文。
 */
import { computed } from 'vue'
import { KeyOutlined, LockOutlined, LogoutOutlined, TeamOutlined, UserOutlined } from '@ant-design/icons-vue'
import { formatDate, formatLastLogin, formatPercent, formatTokens, planLabel, roleLabel } from '@deeptalk/shared'
import type { User, UserPlan } from '@deeptalk/shared'

const props = defineProps<{
  user: User | null
  loading: boolean
  busy: boolean
  /** 可选的模型（管理员在模型页配好的启用模型），第一项是「跟随平台默认」 */
  modelOptions: { label: string; value: number }[]
}>()
const emit = defineEmits<{
  (event: 'quota'): void
  (event: 'reset'): void
  (event: 'logout-all'): void
  (event: 'toggle-disabled', disabled: boolean): void
  (event: 'change-plan', plan: UserPlan): void
  (event: 'change-model', modelId: number): void
  (event: 'close'): void
}>()

/**
 * 套餐选项。
 *
 * 编码必须与后端 plans 表一致（free / pro / ultimate / unlimited）：
 * 以前这里写的是 team，而后端种子数据是 ultimate，
 * 结果「旗舰版」选不到、选「团队版」后端直接回「套餐不存在」。
 * 说明文字也改成实际的计费口径（每月请求次数），不再是旧的 tokens 额度。
 */
const planOptions: { label: string; value: UserPlan }[] = [
  { label: '免费版 · 每月 200 次', value: 'free' },
  { label: '专业版 · 每月 1000 次', value: 'pro' },
  { label: '旗舰版 · 每月 5000 次', value: 'ultimate' },
  { label: '无限版 · 不限次数', value: 'unlimited' },
]

const user = computed(() => props.user)
const isAdmin = computed(() => user.value?.role === 'admin')
const usedPercent = computed(() => user.value?.used_percent ?? 0)
const unlimited = computed(() => user.value?.plan === 'unlimited' || (user.value?.quota_tokens ?? 0) <= 0)
const status = computed(() => {
  if (!user.value) return { label: '—', tone: 'normal' }
  if (user.value.disabled) return { label: '已限制', tone: 'danger' }
  if (!unlimited.value && usedPercent.value >= 90) return { label: '额度将尽', tone: 'warning' }
  return { label: '正常', tone: 'normal' }
})

/** 套餐切换：父组件负责确认与请求。 */
function onPlanChange(value: UserPlan): void {
  emit('change-plan', value)
}

/**
 * 模型切换：父组件负责请求。
 * 0 表示取消指定（跟随平台默认），所以这里不能把 0 当「什么都没选」忽略掉。
 */
function onModelChange(value: unknown): void {
  emit('change-model', Number(value) || 0)
}

/** 当前指定模型的展示名；没指定显示「跟随平台默认」。 */
const pinnedModelLabel = computed(() => {
  const id = user.value?.pinned_model_id ?? 0
  if (!id) return '跟随平台默认'
  const hit = props.modelOptions.find((item) => item.value === id)
  return hit ? hit.label : `已删除的模型 (#${id})`
})

/** 限制登录开关：父组件负责二次确认。 */
function onDisabledChange(value: unknown): void {
  emit('toggle-disabled', Boolean(value))
}
</script>

<template>
  <aside class="user-detail">
    <div v-if="loading && !user" class="detail-loading">
      <a-skeleton avatar :paragraph="{ rows: 8 }" active />
    </div>

    <div v-else-if="!user" class="detail-empty">
      <span class="empty-icon"><UserOutlined /></span>
      <p>选择一位用户</p>
      <small>在左侧列表点击账号，查看额度与访问状态。</small>
    </div>

    <template v-else>
      <header class="detail-head">
        <span class="avatar">{{ user.avatar_text }}</span>
        <div class="identity">
          <strong>{{ user.display_name || user.nickname || user.email }}</strong>
          <span>{{ user.email }}</span>
        </div>
        <span class="status-pill" :class="status.tone">
          <i />
          {{ status.label }}
        </span>
      </header>

      <div class="detail-body">
        <section class="detail-section">
          <h3>账号</h3>
          <div class="row">
            <span>角色</span>
            <strong>{{ roleLabel(user.role) }}</strong>
          </div>
          <div class="row">
            <span>注册时间</span>
            <strong>{{ formatDate(user.created_at) }}</strong>
          </div>
          <div class="row">
            <span>最近登录</span>
            <strong>{{ formatLastLogin(user.last_login_at, user.last_login_city) }}</strong>
          </div>
          <div class="row">
            <span>登录 IP</span>
            <strong class="mono">{{ user.last_login_ip || '—' }}</strong>
          </div>
          <div class="row">
            <span>会话 / 消息</span>
            <strong>{{ user.conversation_count }} / {{ user.message_count }}</strong>
          </div>
        </section>

        <div class="divider" />

        <section class="detail-section">
          <div class="section-head">
            <h3>使用的模型</h3>
            <span class="plan-current">{{ pinnedModelLabel }}</span>
          </div>
          <a-select
            :value="user.pinned_model_id ?? 0"
            :options="modelOptions"
            class="plan-select"
            :disabled="busy"
            aria-label="指定该用户使用的模型"
            @change="onModelChange"
          />
          <p class="model-hint">
            指定后该用户的对话强制使用这个模型，用户自己选别的也不会生效；选「跟随平台默认」则用全局默认模型。
          </p>
        </section>

        <div class="divider" />

        <section class="detail-section">
          <div class="section-head">
            <h3>套餐与额度</h3>
            <span class="plan-current">{{ planLabel(user.plan) }}</span>
          </div>
          <a-select
            :value="user.plan"
            :options="planOptions"
            class="plan-select"
            :disabled="busy"
            aria-label="调整套餐"
            @change="onPlanChange"
          />
          <div v-if="!unlimited" class="quota-bar">
            <span :style="{ width: `${Math.min(100, usedPercent)}%` }" :class="{ warning: usedPercent >= 90 }" />
          </div>
          <div v-else class="quota-unlimited">不限月度 tokens</div>
          <div class="quota-meta">
            <span>已用 {{ formatTokens(user.used_tokens) }} / {{ unlimited ? '无限' : formatTokens(user.quota_tokens) }}</span>
            <span>{{ unlimited ? '不限' : formatPercent(usedPercent) }}</span>
          </div>
          <div class="quota-foot">
            <span>{{ unlimited ? '不设月度上限' : `重置 ${user.quota_reset_days || 0} 天` }}</span>
            <button v-if="!unlimited" type="button" class="link" :disabled="busy" @click="emit('quota')">调整额度 ›</button>
          </div>
        </section>

        <div class="divider" />

        <section class="detail-section">
          <h3>安全</h3>
          <div class="switch-row">
            <div class="switch-copy">
              <span>限制登录</span>
              <small>开启后已签发会话立即失效</small>
            </div>
            <a-switch
              :checked="user.disabled"
              :disabled="isAdmin || busy"
              :title="isAdmin ? '管理员账号不可被限制' : ''"
              @change="onDisabledChange"
            />
          </div>
          <a-button class="reset-btn" block :disabled="busy" @click="emit('reset')">
            <KeyOutlined />
            重置密码
          </a-button>
          <button type="button" class="logout-link" :disabled="busy" @click="emit('logout-all')">
            <LogoutOutlined />
            强制退出全部设备
          </button>
          <p class="security-hint">
            <LockOutlined />
            管理员操作会记录到审计日志
          </p>
        </section>

        <div class="detail-foot">
          <span><TeamOutlined /> 按账号隔离，不展示对话正文</span>
          <button type="button" class="done-btn" @click="emit('close')">完成</button>
        </div>
      </div>
    </template>
  </aside>
</template>

<style scoped>
/* 模型说明：解释「指定」和「默认」的区别，一句话就够 */
.model-hint {
  margin: 8px 0 0;
  color: var(--dt-text-muted);
  font-size: 12px;
  line-height: 1.5;
}

.user-detail {
  min-height: 420px;
  border: 1px solid var(--dt-line);
  border-radius: var(--dt-radius-card);
  background: var(--dt-surface);
  box-shadow: var(--dt-shadow-card);
  overflow: hidden;
}

.detail-loading {
  padding: 18px;
}

.detail-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 420px;
  padding: 24px;
  text-align: center;
}

.empty-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  margin-bottom: 4px;
  border-radius: 11px;
  background: var(--dt-brand-soft);
  color: var(--dt-brand);
  font-size: 17px;
}

.detail-empty p {
  margin: 0;
  color: var(--dt-text-secondary);
  font-size: 12.4px;
  font-weight: 600;
}

.detail-empty small {
  color: var(--dt-text-faint);
  font-size: 9.8px;
  max-width: 190px;
  line-height: 15px;
}

.detail-head {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 14px 16px;
  border-bottom: 1px solid var(--dt-line-soft);
}

.avatar {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 38px;
  height: 38px;
  border-radius: 50%;
  background: var(--dt-brand-soft);
  color: var(--dt-brand-hover);
  font-size: 14px;
  font-weight: 700;
  flex: 0 0 auto;
}

.identity {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  flex: 1;
}

.identity strong {
  color: var(--dt-text);
  font-size: 13px;
  font-weight: 650;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.identity span {
  color: var(--dt-text-faint);
  font-size: 9.8px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 20px;
  padding: 0 7px;
  border-radius: 999px;
  font-size: 9.2px;
  font-weight: 600;
  white-space: nowrap;
}

.status-pill i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: currentColor;
}

.status-pill.normal {
  background: var(--dt-success-soft);
  color: var(--dt-success-text);
}

.status-pill.warning {
  background: var(--dt-warning-soft);
  color: var(--dt-warning-text);
}

.status-pill.danger {
  background: var(--dt-danger-soft);
  color: var(--dt-danger-text);
}

.detail-body {
  padding: 4px 16px 12px;
}

.detail-section {
  padding: 12px 0;
}

.detail-section h3 {
  margin: 0 0 9px;
  color: var(--dt-text-muted);
  font-size: 10.2px;
  font-weight: 650;
  letter-spacing: 0.2px;
}

.section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.plan-current {
  color: var(--dt-text-faint);
  font-size: 9.4px;
}

.row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 5px 0;
  font-size: 10.4px;
}

.row span {
  color: var(--dt-text-faint);
  flex: 0 0 auto;
}

.row strong {
  color: var(--dt-text-secondary);
  font-size: 10.4px;
  font-weight: 550;
  text-align: right;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.row strong.mono {
  font-family: var(--dt-mono);
  font-size: 9.4px;
}

.divider {
  height: 1px;
  background: var(--dt-line-soft);
}

.plan-select {
  width: 100%;
  margin: 2px 0 9px;
}

.plan-select :deep(.ant-select-selector) {
  height: 32px !important;
  border-radius: 8px !important;
  font-size: 10.8px;
}

.quota-unlimited {
  margin-top: 10px;
  padding: 7px 9px;
  border-radius: 7px;
  background: var(--dt-warning-soft);
  color: var(--dt-danger-text);
  font-size: 10.5px;
  text-align: center;
}

.quota-bar {
  height: 5px;
  border-radius: 999px;
  background: var(--dt-line);
  overflow: hidden;
}

.quota-bar span {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--dt-brand);
}

.quota-bar span.warning {
  background: var(--dt-warning);
}

.quota-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 5px;
  color: var(--dt-text-muted);
  font-size: 9.4px;
}

.quota-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 7px;
  color: var(--dt-text-faint);
  font-size: 9.2px;
}

.link {
  padding: 0;
  border: none;
  background: transparent;
  color: var(--dt-brand);
  font-size: 9.8px;
  cursor: pointer;
}

.link:hover {
  color: var(--dt-brand-hover);
}

.switch-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 0 9px;
}

.switch-copy {
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.switch-copy span {
  color: var(--dt-text-secondary);
  font-size: 10.6px;
  font-weight: 550;
}

.switch-copy small {
  color: var(--dt-text-faint);
  font-size: 9.2px;
}

.reset-btn {
  height: 32px;
  margin: 3px 0 8px;
  border-radius: 8px;
  font-size: 10.8px;
}

.logout-link {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--dt-text-muted);
  font-size: 9.8px;
  cursor: pointer;
}

.logout-link:hover {
  color: var(--dt-danger-text);
}

.security-hint {
  display: flex;
  align-items: center;
  gap: 5px;
  margin: 10px 0 0;
  padding-top: 9px;
  border-top: 1px solid var(--dt-line-soft);
  color: var(--dt-text-faint);
  font-size: 9px;
}

.detail-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 10px;
  border-top: 1px solid var(--dt-line-soft);
  color: var(--dt-text-faint);
  font-size: 8.8px;
}

.detail-foot span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.done-btn {
  border: none;
  background: transparent;
  color: var(--dt-brand);
  font-size: 10.2px;
  cursor: pointer;
  white-space: nowrap;
}
</style>
