<script setup lang="ts">
// 模块职责：账号与密钥页——左栏 BYOK（自备模型密钥）配置，右栏平台积分余额、卡密兑换与收支流水。
// 渲染模式：SPA（nuxt.config.ts routeRules '/settings/**' ssr:false），localStorage 与登录态只在客户端访问。
// 关键数据流 / 状态机：BYOK——applyPreset 预填渠道 → saveByok 经 useByok 校验后写入 localStorage（仅本机），
//   页面只展示 maskApiKey 的打码结果；发起对比时由请求层以 X-BYOK-Config 头瞬态转发，服务端零存储零日志。
//   积分——handleRedeem POST /v1/billing/redeem → 用返回的 credit_balance 同步本页与全局 authUser →
//   fetchLedger 重拉第一页流水；loadMoreLedger 按 page 递增追加。
// 安全边界：API Key 绝不 POST 给后端保存，“校验配置”仅做本地格式检查、不发任何网络请求；
//   积分为整数（100 积分 = ¥1.00），仅展示层做 /100 折算，余额变动一律以服务端返回为准。
import { computed, onMounted, ref, watch } from 'vue'
import { useAuthModal } from '~/composables/useAuth'
import { useByok } from '~/composables/useByok'
import type { ByokPresetId } from '~/composables/useByok'

const config = useRuntimeConfig()
const { authUser, authLoaded, openAuthModal } = useAuthModal()

// ==================== 1. 流水原因字典 ====================
// 将后端流水 reason 枚举映射为中文；未知枚举原样透传，后端新增类型时不至于显示空白。
const reasonLabel: Record<string, string> = {
  signup_bonus: '注册赠送',
  redeem_code: '卡密兑换',
  replay_hold: '模型对比预扣',
  replay_settle: '模型对比结算',
  replay_charge: '模型重放扣费',
  replay_refund: '超时退还',
  optimize_hold: '提示词优化预扣',
  optimize_settle: '提示词优化结算',
  optimize_charge: '提示词优化扣费'
}

function formatReason(reason: string): string {
  return reasonLabel[reason] || reason
}

useHead({ title: '账号与密钥 — ForkCraft 复刻工坊' })
const byok = useByok()

const apiBase = computed(() => String(config.public.apiBase || '/api'))

// ==================== 2. 页面状态：BYOK 表单 / 积分流水 ====================
const selectedPreset = ref<ByokPresetId>('siliconflow')
const baseUrl = ref('https://api.siliconflow.cn/v1')
const apiKey = ref('')
const modelName = ref('deepseek-ai/DeepSeek-V3')
const byokMsg = ref<{ type: 'ok' | 'error'; text: string } | null>(null)
// savedMask 只保存打码后的展示串；明文密钥仅存在于 password 输入框与 localStorage。
const savedMask = ref('')

const redeemCode = ref('')
const redeeming = ref(false)
const redeemMsg = ref<{ type: 'ok' | 'error'; text: string } | null>(null)
const redeemHelpOpen = ref(false)
const balanceCredits = ref<number | null>(null)
const ledgerItems = ref<Array<{ reason: string; delta: number; balance_after: number; created_at: string }>>([])
const ledgerLoading = ref(false)
const ledgerError = ref('')
const ledgerPage = ref(1)
const ledgerHasMore = ref(false)
const ledgerLoadingMore = ref(false)

// ==================== 3. BYOK：预设 / 保存 / 清除 / 本地校验 ====================
// 预设只填充表单不落地；用户手改 Base URL 时模板 @input 会把 selectedPreset 置为 custom。
function applyPreset(presetId: Exclude<ByokPresetId, 'custom'>) {
  const preset = byok.getPreset(presetId)
  if (!preset) return
  selectedPreset.value = preset.id
  baseUrl.value = preset.base_url
  modelName.value = preset.default_model
  byokMsg.value = null
}

// 先经 validateBaseUrl 规范化再写 localStorage，存储用 normalized 值；成功后仅回显打码密钥，不在提示中暴露明文。
function saveByok() {
  byokMsg.value = null
  const urlCheck = byok.validateBaseUrl(baseUrl.value)
  if (!urlCheck.ok) {
    byokMsg.value = { type: 'error', text: urlCheck.error }
    return
  }
  const result = byok.save({
    preset: selectedPreset.value,
    base_url: urlCheck.normalized,
    api_key: apiKey.value.trim(),
    model_name: modelName.value.trim()
  })
  if (!result.ok || !result.config) {
    byokMsg.value = { type: 'error', text: result.error || '保存失败，请检查输入内容。' }
    return
  }
  savedMask.value = byok.maskApiKey(result.config.api_key)
  byokMsg.value = { type: 'ok', text: '已保存至当前浏览器本地存储。' }
}

function clearByok() {
  byok.clear()
  apiKey.value = ''
  savedMask.value = ''
  byokMsg.value = { type: 'ok', text: '已清除本地保存的模型密钥。' }
}

// 纯本地格式校验，零网络请求：URL 合法性、Key 非空且无控制字符、模型名 1–128 字符且拒绝控制字符（防请求头注入）。
function validateByok() {
  byokMsg.value = null
  const urlCheck = byok.validateBaseUrl(baseUrl.value)
  if (!urlCheck.ok) {
    byokMsg.value = { type: 'error', text: urlCheck.error }
    return
  }
  if (!byok.isValidApiKey(apiKey.value.trim())) {
    byokMsg.value = { type: 'error', text: 'API Key 格式不正确：不能为空，且不能包含空格或换行等控制字符。' }
    return
  }
  const model = modelName.value.trim()
  if (!model || model.length > 128 || /[\u0000-\u001F\u007F]/.test(model)) {
    byokMsg.value = { type: 'error', text: '模型名不正确：需为 1–128 个字符，且不能包含换行等控制字符。' }
    return
  }
  byokMsg.value = { type: 'ok', text: '校验通过：接口地址、模型名与密钥格式均有效。尚未保存，也未发起任何网络请求。' }
}

// ==================== 4. 积分流水：首屏与追加加载 ====================
async function fetchLedger() {
  ledgerLoading.value = true
  ledgerError.value = ''
  try {
    const res = await fetch(`${apiBase.value}/v1/billing/ledger?page=1`, { credentials: 'include' })
    // 401 静默返回：模板会展示登录引导，不叠加错误提示。
    if (res.status === 401) return
    if (!res.ok) {
      ledgerError.value = '积分流水加载失败，请重试。'
      return
    }
    const payload = await res.json()
    if (payload?.code === 0 && payload?.data) {
      // 余额以服务端为准，并回写全局 authUser，让顶栏等其他组件同步最新积分。
      if (typeof payload.data.balance === 'number') {
        balanceCredits.value = payload.data.balance
        if (authUser.value) authUser.value.credit_balance = payload.data.balance
      }
      if (Array.isArray(payload.data.items)) {
        ledgerItems.value = payload.data.items
        ledgerPage.value = 1
        // 无总数字段：用“本页条数 >= page_size”推断可能还有下一页，多请求一次空页即自然终止。
        ledgerHasMore.value = payload.data.items.length >= (Number(payload.data.page_size) || 20)
      }
    } else {
      ledgerError.value = payload?.message || '积分流水加载失败，请重试。'
    }
  } catch {
    ledgerError.value = '网络连接异常，暂时无法拉取积分流水。'
  } finally {
    ledgerLoading.value = false
  }
}

// 防重入 + hasMore 双守卫；仅成功才推进 ledgerPage，失败重试仍请求同一页，不会跳页丢记录。
async function loadMoreLedger() {
  if (ledgerLoadingMore.value || !ledgerHasMore.value) return
  ledgerLoadingMore.value = true
  ledgerError.value = ''
  const nextPage = ledgerPage.value + 1
  try {
    const res = await fetch(`${apiBase.value}/v1/billing/ledger?page=${nextPage}`, { credentials: 'include' })
    if (res.status === 401) {
      ledgerHasMore.value = false
      return
    }
    if (!res.ok) {
      ledgerError.value = '加载更多流水失败，请重试。'
      return
    }
    const payload = await res.json()
    if (payload?.code === 0 && payload?.data && Array.isArray(payload.data.items)) {
      ledgerItems.value = [...ledgerItems.value, ...payload.data.items]
      ledgerPage.value = nextPage
      ledgerHasMore.value = payload.data.items.length >= (Number(payload.data.page_size) || 20)
      if (typeof payload.data.balance === 'number') {
        balanceCredits.value = payload.data.balance
        if (authUser.value) authUser.value.credit_balance = payload.data.balance
      }
    } else {
      ledgerError.value = payload?.message || '加载更多流水失败，请重试。'
    }
  } catch {
    ledgerError.value = '网络连接异常，暂时无法拉取更多流水。'
  } finally {
    ledgerLoadingMore.value = false
  }
}

// ==================== 5. 卡密兑换与余额展示 ====================
async function handleRedeem() {
  redeemMsg.value = null
  const code = redeemCode.value.trim()
  if (!code) {
    redeemMsg.value = { type: 'error', text: '请输入 16 位充值卡密。' }
    return
  }
  // redeeming 锁防重复提交：卡密单次有效，重复请求虽会被后端拒绝，仍需前端拦截。
  redeeming.value = true
  try {
    const res = await fetch(`${apiBase.value}/v1/billing/redeem`, {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ code })
    })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      redeemMsg.value = { type: 'error', text: '请先登录后再兑换充值卡密。' }
      openAuthModal()
      return
    }
    if (!res.ok || payload?.code !== 0) {
      redeemMsg.value = { type: 'error', text: payload?.message || '卡密无效或暂不可用，请核对后重试。' }
      return
    }
    if (typeof payload?.data?.credit_balance === 'number') {
      balanceCredits.value = payload.data.credit_balance
      if (authUser.value) authUser.value.credit_balance = payload.data.credit_balance
    }
    // 成功后清空输入、回写全局余额，并重拉流水让“卡密兑换”记录立即可见。
    redeemCode.value = ''
    redeemMsg.value = { type: 'ok', text: '兑换成功，积分已实时到账。' }
    await fetchLedger()
  } catch {
    redeemMsg.value = { type: 'error', text: '当前服务暂不可达，请稍后再试。' }
  } finally {
    redeeming.value = false
  }
}

// 优先流水接口的实时余额，未加载时回退 authUser 快照；/100 仅用于展示折算，计费一律用整数积分。
const formattedBalance = computed(() => {
  if (balanceCredits.value === null) {
    if (authUser.value && typeof authUser.value.credit_balance === 'number') {
      const credits = authUser.value.credit_balance
      return `${credits} 积分（¥${(credits / 100).toFixed(2)}）`
    }
    return ledgerLoading.value ? '加载中…' : '暂不可用'
  }
  return `${balanceCredits.value} 积分（¥${(balanceCredits.value / 100).toFixed(2)}）`
})

// ==================== 6. 生命周期与登录态联动 ====================
// 登出即重置余额/流水/分页与提示，防止上一账号数据残留。
watch(authUser, (user, prevUser) => {
  if (!user) {
    balanceCredits.value = null
    ledgerItems.value = []
    ledgerPage.value = 1
    ledgerHasMore.value = false
    redeemMsg.value = null
    return
  }
  // prevUser 守卫区分“登录”与“资料刷新”：仅 null→user 时拉流水，避免 authUser 每次更新都重复请求。
  if (!prevUser) {
    void fetchLedger()
  }
})

// 从 localStorage 回填表单（明文进 type=password 输入框便于修改）；
// 已登录则直接拉流水，补足 watch 只响应“变化”而覆盖不到初始已登录的空档。
onMounted(() => {
  const existing = byok.load()
  if (existing) {
    selectedPreset.value = existing.preset
    baseUrl.value = existing.base_url
    apiKey.value = existing.api_key
    modelName.value = existing.model_name
    savedMask.value = byok.maskApiKey(existing.api_key)
  }
  if (authUser.value) {
    void fetchLedger()
  }
})
</script>

<template>
  <div class="mx-auto w-full max-w-7xl px-4 py-7 sm:px-6 lg:px-8">
    <div class="flex flex-wrap items-center gap-2.5">
      <h1 class="text-2xl font-bold tracking-tight text-[#18181B]">账号与密钥</h1>
      <InfoHint
        text="模型 API Key 仅保存在当前浏览器本地，发起对比时仅用于转发当次请求，服务端不保存也不记录。"
        label="本地密钥说明"
      />
      <span class="inline-flex items-center gap-1.5 rounded-full bg-[#ECFDF5] px-2.5 py-0.5 text-[11px] font-medium text-[#15803D]">
        <span class="h-1.5 w-1.5 rounded-full bg-[#22C55E]" aria-hidden="true"></span>
        密钥仅存本地
      </span>
    </div>

    <div class="mt-6 grid min-w-0 items-start gap-6 lg:grid-cols-12">
      <!-- 左侧：BYOK 密钥配置 -->
      <section class="fc-card min-w-0 p-6 lg:col-span-7">
        <div class="flex min-w-0 flex-wrap items-center justify-between gap-2 border-b border-black/[0.06] pb-3.5">
          <h2 class="text-[15px] font-bold text-[#18181B]">自备模型密钥（BYOK）</h2>
          <span v-if="savedMask" class="fc-badge fc-num min-w-0 max-w-full truncate bg-[#ECFDF5] text-[#15803D]">本地已存 {{ savedMask }}</span>
        </div>

        <div class="mt-4">
          <p class="mb-2 text-xs font-semibold text-[#52525B]">常用渠道</p>
          <div class="grid min-w-0 grid-cols-1 gap-2 sm:grid-cols-2">
            <button
              v-for="preset in byok.presets"
              :key="preset.id"
              type="button"
              class="fc-btn fc-btn-secondary fc-btn-sm min-w-0 justify-start px-3 py-2"
              :class="selectedPreset === preset.id ? '!border-[#E5484D] !bg-[#FFF5F5] !text-[#E5484D]' : ''"
              :aria-pressed="selectedPreset === preset.id"
              @click="applyPreset(preset.id)"
            >
              <span aria-hidden="true" class="inline-flex shrink-0">
                <ModelCostBadge :model-name="preset.default_model" :show-cost="false" />
              </span>
              <span class="min-w-0 whitespace-normal text-left leading-snug">{{ preset.short_name }}</span>
            </button>
          </div>
        </div>

        <div class="mt-5 space-y-3.5">
          <div>
            <label class="mb-1.5 block text-xs font-semibold text-[#18181B]" for="byok-url">接口地址（Base URL）</label>
            <input
              id="byok-url"
              v-model="baseUrl"
              type="url"
              class="fc-input font-mono text-xs"
              placeholder="https://api.siliconflow.cn/v1"
              @input="selectedPreset = 'custom'"
            />
          </div>

          <div>
            <label class="mb-1.5 block text-xs font-semibold text-[#18181B]" for="byok-model">默认模型名</label>
            <input
              id="byok-model"
              v-model="modelName"
              type="text"
              class="fc-input font-mono text-xs"
              placeholder="deepseek-ai/DeepSeek-V3"
            />
          </div>

          <div>
            <label class="mb-1.5 block text-xs font-semibold text-[#18181B]" for="byok-key">API Key</label>
            <input
              id="byok-key"
              v-model="apiKey"
              type="password"
              autocomplete="off"
              class="fc-input font-mono text-xs"
              placeholder="sk-..."
            />
          </div>
        </div>

        <p
          v-if="byokMsg"
          class="mt-3.5 rounded-[6px] px-3 py-2 text-xs"
          :class="byokMsg.type === 'ok' ? 'bg-[#ECFDF5] text-[#15803D]' : 'bg-[#FEF2F2] text-[#B91C1C]'"
          role="status"
        >
          {{ byokMsg.text }}
        </p>

        <div class="mt-5 flex min-w-0 flex-wrap items-center gap-2.5">
          <button type="button" class="fc-btn fc-btn-primary min-w-0" @click="saveByok">保存到本机浏览器</button>
          <button type="button" class="fc-btn fc-btn-secondary min-w-0" @click="validateByok">校验配置</button>
          <button v-if="savedMask || apiKey" type="button" class="fc-btn fc-btn-secondary hover:!border-[#FECACA] hover:!bg-[#FEF2F2] hover:!text-[#DC2626]" @click="clearByok">清除密钥</button>
        </div>
      </section>

      <!-- 右侧：余额与充值卡密 -->
      <section class="fc-card min-w-0 p-6 lg:col-span-5">
        <div class="flex min-w-0 flex-wrap items-center justify-between gap-2 border-b border-black/[0.06] pb-3.5">
          <h2 class="text-[15px] font-bold text-[#18181B]">平台积分</h2>
          <span class="fc-num min-w-0 text-xs text-[#8A8A93]">100 积分 = ¥1.00</span>
        </div>

        <template v-if="!authLoaded">
          <div class="fc-subpanel mt-4 p-4 text-xs text-[#8A8A93]">正在加载账号状态…</div>
        </template>

        <template v-else-if="!authUser">
          <div class="fc-subpanel mt-4 flex flex-col items-start gap-3 p-4">
            <p class="text-sm font-semibold text-[#18181B]">登录后查看余额与兑换卡密</p>
            <p class="text-xs leading-relaxed text-[#52525B]">使用平台积分可免配置直接并发对比多款国产模型。</p>
            <button
              type="button"
              class="fc-btn fc-btn-secondary px-4 py-1.5 text-xs"
              @click="openAuthModal({ reason: '登录后即可查看积分余额、兑换充值卡密及历史收支流水。' })"
            >
              登录 / 注册
            </button>
          </div>
        </template>

        <template v-else>
          <div class="fc-subpanel mt-4 min-w-0 p-4">
            <div class="text-xs text-[#8A8A93]">当前可用余额</div>
            <div class="fc-num mt-1 break-words text-2xl font-bold text-[#18181B]">{{ formattedBalance }}</div>
          </div>

          <div
            v-if="ledgerError"
            class="mt-3 flex items-center justify-between gap-2 rounded-[6px] bg-[#FEF2F2] px-3 py-2 text-xs text-[#B91C1C]"
            role="alert"
          >
            <span>{{ ledgerError }}</span>
            <button type="button" class="fc-btn fc-btn-secondary fc-btn-sm shrink-0" @click="fetchLedger">
              重试
            </button>
          </div>

          <form class="mt-4 flex min-w-0 flex-wrap gap-2" @submit.prevent="handleRedeem">
            <input
              v-model="redeemCode"
              type="text"
              class="fc-input fc-num min-w-0 flex-1 basis-40"
              placeholder="输入 16 位充值卡密"
              :disabled="redeeming"
            />
            <button type="submit" class="fc-btn fc-btn-secondary shrink-0 font-semibold" :disabled="redeeming || !redeemCode.trim()">
              {{ redeeming ? '兑换中…' : '兑换' }}
            </button>
          </form>

          <p
            v-if="redeemMsg"
            class="mt-3 rounded-[6px] px-3 py-2 text-xs"
            :class="redeemMsg.type === 'ok' ? 'bg-[#ECFDF5] text-[#15803D]' : 'bg-[#FEF2F2] text-[#B91C1C]'"
            role="status"
          >
            {{ redeemMsg.text }}
          </p>

          <div class="mt-3 rounded-[6px] border border-black/[0.08] bg-[#FAF9F6] px-3 py-2">
            <button
              type="button"
              class="w-full select-none text-left text-[11.5px] font-medium text-[#52525B] transition-colors hover:text-[#18181B]"
              :aria-expanded="redeemHelpOpen"
              aria-controls="redeem-help-panel"
              @click="redeemHelpOpen = !redeemHelpOpen"
            >
              如何获取充值卡密？
            </button>
            <div v-if="redeemHelpOpen" id="redeem-help-panel" class="mt-2 space-y-1.5 text-[11px] leading-relaxed text-[#8A8A93]">
              <p>内测期间，充值卡密通过官方社区与内测邀请渠道限量发放，请留意站内公告与社群通知。</p>
              <p>每张卡密仅可兑换一次，兑换后积分实时到账，折算比例为 100 积分 = ¥1.00。</p>
              <p>暂时没有卡密也不影响体验：在左侧配置自备模型密钥（BYOK）即可发起对比，BYOK 模式不消耗平台积分。</p>
            </div>
          </div>

          <div class="mt-5">
            <h3 class="mb-2 text-xs font-semibold text-[#52525B]">最近流水</h3>
            <div v-if="ledgerLoading && ledgerItems.length === 0" class="fc-subpanel px-3 py-4 text-center text-xs text-[#8A8A93]">
              正在加载积分流水…
            </div>
            <div v-else-if="ledgerItems.length === 0 && !ledgerError" class="fc-subpanel px-3 py-4 text-center text-xs text-[#8A8A93]">
              暂无收支记录
            </div>
            <div v-else class="min-w-0 overflow-x-auto">
              <table class="w-full min-w-[240px] border-collapse text-xs">
                <thead>
                  <tr class="border-b border-black/[0.06] text-left text-[#8A8A93]">
                    <th class="py-1.5 font-medium">项目</th>
                    <th class="py-1.5 font-medium">变动</th>
                    <th class="py-1.5 font-medium">余额</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(item, idx) in ledgerItems" :key="idx" class="border-b border-black/[0.04]">
                    <td class="py-2 text-[#18181B]">{{ formatReason(item.reason) }}</td>
                    <td class="fc-num py-2 font-semibold" :class="item.delta >= 0 ? 'text-[#15803D]' : 'text-[#DC2626]'">
                      {{ item.delta >= 0 ? '+' : '' }}{{ item.delta }}
                    </td>
                    <td class="fc-num py-2 text-[#52525B]">{{ item.balance_after }}</td>
                  </tr>
                </tbody>
              </table>
              <div v-if="ledgerHasMore" class="mt-2.5 flex justify-center">
                <button
                  type="button"
                  class="fc-btn fc-btn-secondary fc-btn-sm"
                  :disabled="ledgerLoadingMore"
                  @click="loadMoreLedger"
                >
                  {{ ledgerLoadingMore ? '加载中…' : '加载更多流水' }}
                </button>
              </div>
            </div>
          </div>
        </template>
      </section>
    </div>
  </div>
</template>
