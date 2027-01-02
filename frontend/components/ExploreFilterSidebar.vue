<script setup lang="ts">
// 模块职责：发现页筛选侧栏 —— 同一份筛选组配置（filterGroups）驱动三种形态：
//   桌面完整侧栏（full）/ 窄窗图标栏（rail）/ 移动端抽屉（drawer），并管理形态切换与视口探测。
// 渲染模式：随发现页（/）SSR 直出；视口探测与 resize/keydown 监听仅在 onMounted 后注册，SSR 安全。
// 关键数据流：props 输入筛选状态（activeCategory/activeModel/activeTag）、类型计数与抽屉开合；
//   所有筛选变更经 select-category / select-model / select-tag / reset-filters 事件交还父页面，
//   由父页面统一做 URL 同步与数据刷新；update:state 上报当前形态供父页面控制移动端筛选按钮。
// 安全边界：纯展示组件，零网络请求；模型图标来自本地静态资源映射，文本一律插值输出。
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { MODEL_BRANDS } from '~/utils/models'
import { EXPLORE_HOT_TAGS, PRIMARY_MODEL_KEYS } from '~/utils/exploreFallback'
import type { ExploreCategoryKey } from '~/utils/exploreFallback'

const props = defineProps<{
  categories: Array<{ key: ExploreCategoryKey; label: string }>
  categoryCounts: Record<string, number>
  activeCategory: ExploreCategoryKey
  activeModel: string
  activeTag: string
  totalItems: number
  hasActiveFilter: boolean
  drawerOpen: boolean
}>()

const emit = defineEmits<{
  (e: 'select-category', key: ExploreCategoryKey): void
  (e: 'select-model', key: string): void
  (e: 'select-tag', keyword: string): void
  (e: 'reset-filters'): void
  (e: 'update:drawerOpen', open: boolean): void
  (e: 'update:state', state: 'full' | 'rail' | 'hidden'): void
}>()

// ==================== 1. 共享筛选组配置（三种形态唯一数据源） ====================
const showAllModels = ref(false)
const featuredBrands = computed(() => MODEL_BRANDS.filter((b) => PRIMARY_MODEL_KEYS.has(b.key)))
const sidebarBrands = computed(() => (showAllModels.value ? MODEL_BRANDS : featuredBrands.value))

interface FilterOption {
  key: string
  label: string
  count: number
  iconUrl: string
  active: boolean
}

interface FilterGroup {
  key: 'category' | 'model' | 'tag'
  title: string
  options: FilterOption[]
}

// 完整侧栏与抽屉直接遍历该配置；图标栏取其中的类型组与精选模型子集，
// 保证三种形态的选项、文案与选中态永远一致，不再各自维护一份列表。
const filterGroups = computed<FilterGroup[]>(() => [
  {
    key: 'category',
    title: '作品类型',
    options: props.categories.map((cat) => ({
      key: cat.key,
      label: cat.label,
      count: props.categoryCounts[cat.key] || 0,
      iconUrl: '',
      active: props.activeCategory === cat.key
    }))
  },
  {
    key: 'model',
    title: '实测模型',
    options: [
      { key: 'all', label: '全部模型', count: 0, iconUrl: '', active: props.activeModel === 'all' },
      ...sidebarBrands.value.map((brand) => ({
        key: brand.key,
        label: brand.label,
        count: 0,
        iconUrl: brand.iconUrl,
        active: props.activeModel === brand.key
      }))
    ]
  },
  {
    key: 'tag',
    title: '热门标签',
    options: EXPLORE_HOT_TAGS.map((tag) => ({
      key: tag.keyword,
      label: tag.label,
      count: 0,
      iconUrl: '',
      active: props.activeTag === tag.keyword
    }))
  }
])

function onGroupSelect(groupKey: FilterGroup['key'], optionKey: string) {
  if (groupKey === 'category') emit('select-category', optionKey as ExploreCategoryKey)
  else if (groupKey === 'model') emit('select-model', optionKey)
  else emit('select-tag', optionKey)
}

// ==================== 2. 图标栏 SVG 路径 ====================
const categoryRailIcons: Record<string, string[]> = {
  all: ['M4 4h6v6H4z', 'M14 4h6v6h-6z', 'M4 14h6v6H4z', 'M14 14h6v6h-6z'],
  html_app: [
    'M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z',
    'M10 9l5 3-5 3z'
  ],
  doc_report: [
    'M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z',
    'M14 2v6h6',
    'M8 13h8',
    'M8 17h5'
  ],
  image_gallery: [
    'M3 5h18v14H3z',
    'M8.5 10a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3z',
    'M21 15l-5-5L6 19'
  ]
}

const allModelsRailIcon = [
  'M12 3l9 5-9 5-9-5z',
  'M3 13l9 5 9-5',
  'M3 17l9 4 9-4'
]

const slidersIcon = [
  'M4 6h16',
  'M9 4v4',
  'M4 12h16',
  'M15 10v4',
  'M4 18h16',
  'M11 16v4'
]

const closeIcon = ['M6 6l12 12', 'M18 6L6 18']

// ==================== 3. 形态状态机：full / rail / hidden ====================
const sidebarMode = ref<'auto' | 'expanded' | 'collapsed'>('auto')
const viewportStage = ref<'full' | 'rail' | 'hidden'>('full')

// 用 innerWidth 相对屏幕可用宽度的比例判断「窗口占屏比」：
// 桌面分屏小窗也按窄屏降级，而不是只看绝对像素断点。
function updateViewportStage() {
  const screenWidth = window.screen?.availWidth || window.screen?.width || 1440
  const baseWidth = Math.min(screenWidth, 1440)
  const ratio = baseWidth > 0 ? window.innerWidth / baseWidth : 1
  const nextStage: 'full' | 'rail' | 'hidden' =
    window.innerWidth < 640 || ratio < 0.3
      ? 'hidden'
      : window.innerWidth < 1024 && ratio < 0.7
        ? 'rail'
        : 'full'
  if (nextStage !== viewportStage.value) {
    viewportStage.value = nextStage
    sidebarMode.value = 'auto'
    if (nextStage !== 'hidden' && props.drawerOpen) emit('update:drawerOpen', false)
  }
}

const effectiveSidebarState = computed<'full' | 'rail' | 'hidden'>(() => {
  if (viewportStage.value === 'hidden') return 'hidden'
  if (sidebarMode.value === 'expanded') return 'full'
  if (sidebarMode.value === 'collapsed') return 'rail'
  return viewportStage.value
})

watch(
  effectiveSidebarState,
  (state) => {
    emit('update:state', state)
  },
  { immediate: true }
)

function openDrawer() {
  emit('update:drawerOpen', true)
}

function closeDrawer() {
  emit('update:drawerOpen', false)
}

function onDrawerKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && props.drawerOpen) closeDrawer()
}

onMounted(() => {
  updateViewportStage()
  window.addEventListener('resize', updateViewportStage)
  window.addEventListener('keydown', onDrawerKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', updateViewportStage)
  window.removeEventListener('keydown', onDrawerKeydown)
})
</script>

<template>
  <!-- 形态一：桌面完整侧栏 -->
  <aside
    v-show="effectiveSidebarState === 'full'"
    class="fc-sidebar fc-sidebar-full"
    aria-label="作品筛选"
  >
    <div v-for="(group, groupIndex) in filterGroups" :key="group.key" class="fc-side-group">
      <div v-if="groupIndex === 0" class="fc-side-group-head">
        <h3>{{ group.title }}</h3>
        <button
          type="button"
          class="fc-sidebar-collapse"
          title="收起为图标栏"
          aria-label="收起为图标栏"
          :aria-expanded="true"
          @click="sidebarMode = 'collapsed'"
        >
          « 收起
        </button>
      </div>
      <h3 v-else>{{ group.title }}</h3>

      <div v-if="group.key === 'tag'" class="flex flex-wrap gap-1.5">
        <button
          v-for="opt in group.options"
          :key="opt.key"
          type="button"
          class="fc-tag-btn"
          :class="{ active: opt.active }"
          :aria-pressed="opt.active"
          @click="onGroupSelect(group.key, opt.key)"
        >
          {{ opt.label }}
        </button>
      </div>
      <ul v-else class="fc-side-list">
        <li v-for="opt in group.options" :key="opt.key">
          <button
            type="button"
            class="fc-side-item"
            :class="{ active: opt.active }"
            :aria-pressed="opt.active"
            @click="onGroupSelect(group.key, opt.key)"
          >
            <span v-if="opt.iconUrl" class="flex min-w-0 items-center gap-1.5">
              <img
                :src="opt.iconUrl"
                alt=""
                width="16"
                height="16"
                class="h-4 w-4 shrink-0 object-contain"
                loading="lazy"
              />
              <span class="truncate">{{ opt.label }}</span>
            </span>
            <span v-else>{{ opt.label }}</span>
            <span v-if="group.key === 'category'" class="fc-num text-[11px]">{{ opt.count }}</span>
          </button>
        </li>
      </ul>
      <button
        v-if="group.key === 'model' && MODEL_BRANDS.length > featuredBrands.length"
        type="button"
        class="mt-1.5 px-2 py-1 text-[11.5px] font-medium text-[#71717A] transition-colors hover:text-[#18181B]"
        :aria-expanded="showAllModels"
        @click="showAllModels = !showAllModels"
      >
        {{ showAllModels ? '收起更多模型' : `展开全部模型（${MODEL_BRANDS.length}）` }}
      </button>
    </div>
  </aside>

  <!-- 形态二：窄窗图标栏 -->
  <aside
    v-show="effectiveSidebarState === 'rail'"
    class="fc-side-rail"
    aria-label="作品筛选快捷栏"
  >
    <button
      type="button"
      class="fc-rail-btn fc-rail-expand"
      title="展开筛选面板"
      aria-label="展开筛选面板"
      :aria-expanded="sidebarMode === 'expanded' || drawerOpen"
      @click="sidebarMode = 'expanded'"
    >
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="1.8"
        stroke-linecap="round"
        stroke-linejoin="round"
        aria-hidden="true"
      >
        <path v-for="d in slidersIcon" :key="d" :d="d" />
      </svg>
    </button>

    <div class="fc-rail-divider" aria-hidden="true"></div>

    <ul class="fc-rail-list">
      <li v-for="opt in filterGroups[0].options" :key="opt.key">
        <button
          type="button"
          class="fc-rail-btn"
          :class="{ active: opt.active }"
          :title="opt.label"
          :aria-label="opt.label"
          :aria-pressed="opt.active"
          @click="onGroupSelect('category', opt.key)"
        >
          <svg
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path v-for="d in categoryRailIcons[opt.key]" :key="d" :d="d" />
          </svg>
        </button>
      </li>
    </ul>

    <div class="fc-rail-divider" aria-hidden="true"></div>

    <ul class="fc-rail-list">
      <li>
        <button
          type="button"
          class="fc-rail-btn"
          :class="{ active: activeModel === 'all' }"
          title="全部模型"
          aria-label="全部模型"
          :aria-pressed="activeModel === 'all'"
          @click="emit('select-model', 'all')"
        >
          <svg
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path v-for="d in allModelsRailIcon" :key="d" :d="d" />
          </svg>
        </button>
      </li>
      <li v-for="brand in featuredBrands" :key="brand.key">
        <button
          type="button"
          class="fc-rail-btn"
          :class="{ active: activeModel === brand.key }"
          :title="brand.label"
          :aria-label="`模型筛选：${brand.label}`"
          :aria-pressed="activeModel === brand.key"
          @click="emit('select-model', brand.key)"
        >
          <img
            :src="brand.iconUrl"
            alt=""
            width="18"
            height="18"
            class="fc-rail-model-icon h-[18px] w-[18px] object-contain"
            loading="lazy"
          />
        </button>
      </li>
    </ul>
  </aside>

  <!-- 窄屏左缘把手：侧栏完全隐藏时的抽屉入口 -->
  <button
    v-if="effectiveSidebarState === 'hidden' && !drawerOpen"
    type="button"
    class="fc-edge-handle"
    title="展开筛选侧栏"
    aria-label="展开筛选侧栏"
    :aria-expanded="false"
    @click="openDrawer"
  >
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      stroke-width="2"
      stroke-linecap="round"
      stroke-linejoin="round"
      aria-hidden="true"
    >
      <path d="M9 6l6 6-6 6" />
    </svg>
    <span>筛选</span>
  </button>

  <!-- 形态三：移动端抽屉（与完整侧栏共用 filterGroups 配置） -->
  <div v-if="drawerOpen" class="fc-drawer-root" role="dialog" aria-modal="true" aria-label="作品筛选面板">
    <div class="fc-drawer-backdrop" @click="closeDrawer"></div>
    <aside class="fc-drawer-panel">
      <div class="fc-drawer-head">
        <div class="min-w-0">
          <p class="fc-drawer-title">筛选作品</p>
          <p class="fc-drawer-sub">共 {{ totalItems }} 个作品</p>
        </div>
        <button
          type="button"
          class="fc-drawer-close"
          title="关闭筛选"
          aria-label="关闭筛选"
          @click="closeDrawer"
        >
          <svg
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path v-for="d in closeIcon" :key="d" :d="d" />
          </svg>
        </button>
      </div>

      <div class="fc-drawer-body">
        <div v-for="group in filterGroups" :key="group.key" class="fc-side-group">
          <h3>{{ group.title }}</h3>
          <div v-if="group.key === 'tag'" class="flex flex-wrap gap-1.5">
            <button
              v-for="opt in group.options"
              :key="opt.key"
              type="button"
              class="fc-tag-btn"
              :class="{ active: opt.active }"
              :aria-pressed="opt.active"
              @click="onGroupSelect(group.key, opt.key)"
            >
              {{ opt.label }}
            </button>
          </div>
          <ul v-else class="fc-side-list">
            <li v-for="opt in group.options" :key="opt.key">
              <button
                type="button"
                class="fc-side-item"
                :class="{ active: opt.active }"
                :aria-pressed="opt.active"
                @click="onGroupSelect(group.key, opt.key)"
              >
                <span v-if="opt.iconUrl" class="flex min-w-0 items-center gap-1.5">
                  <img
                    :src="opt.iconUrl"
                    alt=""
                    width="16"
                    height="16"
                    class="h-4 w-4 shrink-0 object-contain"
                    loading="lazy"
                  />
                  <span class="truncate">{{ opt.label }}</span>
                </span>
                <span v-else>{{ opt.label }}</span>
                <span v-if="group.key === 'category'" class="fc-num text-[11px]">{{ opt.count }}</span>
              </button>
            </li>
          </ul>
          <button
            v-if="group.key === 'model' && MODEL_BRANDS.length > featuredBrands.length"
            type="button"
            class="mt-1.5 px-2 py-1 text-[11.5px] font-medium text-[#71717A] transition-colors hover:text-[#18181B]"
            :aria-expanded="showAllModels"
            @click="showAllModels = !showAllModels"
          >
            {{ showAllModels ? '收起更多模型' : `展开全部模型（${MODEL_BRANDS.length}）` }}
          </button>
        </div>
      </div>

      <div class="fc-drawer-foot">
        <button
          v-if="hasActiveFilter"
          type="button"
          class="fc-btn fc-btn-secondary flex-1 px-3 py-1.5 text-xs"
          @click="emit('reset-filters')"
        >
          重置筛选
        </button>
        <button type="button" class="fc-btn fc-btn-primary flex-1 px-3 py-1.5 text-xs" @click="closeDrawer">
          完成
        </button>
      </div>
    </aside>
  </div>
</template>

<style scoped>
.fc-sidebar {
  display: flex;
  flex-direction: column;
  align-self: stretch;
  gap: 18px;
  padding: 20px 14px 32px 24px;
  background: transparent;
  border-right: 1px solid rgba(24, 24, 27, 0.06);
}

.fc-sidebar-full {
  flex: 0 0 228px;
  width: 228px;
  min-width: 0;
}

.fc-side-rail {
  display: flex;
  flex: 0 0 56px;
  width: 56px;
  min-width: 0;
  align-self: stretch;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 14px 0;
  background: transparent;
  border-right: 1px solid rgba(24, 24, 27, 0.06);
  overflow-x: hidden;
  overflow-y: auto;
}

.fc-rail-btn {
  display: inline-flex;
  width: 36px;
  height: 36px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: #606060;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.fc-rail-btn svg {
  display: block;
  width: 18px;
  height: 18px;
}

.fc-rail-model-icon {
  display: block;
  flex-shrink: 0;
}

.fc-sidebar-collapse {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 4px 8px;
  border: 1px solid rgba(24, 24, 27, 0.09);
  border-radius: 6px;
  background: #ffffff;
  color: #52525b;
  font-size: 11px;
  font-weight: 600;
  line-height: 1.2;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease, border-color 0.15s ease;
}

.fc-sidebar-collapse:hover {
  background: #fff1f2;
  border-color: rgba(229, 72, 77, 0.35);
  color: #e5484d;
}

.fc-rail-btn:hover {
  background: #f2f1ed;
  color: #18181b;
}

.fc-rail-btn.active {
  background: #fff1f2;
  color: #e5484d;
}

.fc-rail-expand {
  border: 1px solid rgba(24, 24, 27, 0.09);
  background: #ffffff;
}

.fc-rail-list {
  display: flex;
  width: 100%;
  flex-direction: column;
  align-items: center;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.fc-rail-divider {
  width: 24px;
  height: 1px;
  flex-shrink: 0;
  background: #ececec;
}

.fc-side-group h3 {
  margin: 0 0 8px;
  font-size: 11.5px;
  font-weight: 800;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  color: #858585;
}

.fc-side-group-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;
}

.fc-side-group-head h3 {
  margin: 0;
}

.fc-edge-handle {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  position: fixed;
  left: 0;
  top: 50%;
  transform: translateY(-50%);
  z-index: 35;
  padding: 10px 4px;
  border: 1px solid #dadada;
  border-left: none;
  border-radius: 0 6px 6px 0;
  background: #ffffff;
  color: #606060;
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.1em;
  line-height: 1;
  writing-mode: vertical-rl;
  cursor: pointer;
  box-shadow: 1px 1px 4px rgba(0, 0, 0, 0.08);
  transition: border-color 0.15s ease, color 0.15s ease, background-color 0.15s ease;
}

.fc-edge-handle svg {
  display: block;
  width: 12px;
  height: 12px;
  flex-shrink: 0;
}

.fc-edge-handle:hover {
  border-color: #fa5c5c;
  color: #fa5c5c;
}

.fc-side-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.fc-side-item {
  display: flex;
  width: 100%;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  border: none;
  border-radius: 6px;
  background: transparent;
  padding: 6px 9px;
  font-size: 13px;
  color: #52525b;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.fc-side-item:hover {
  background: #eceae4;
  color: #18181b;
}

.fc-side-item.active {
  background: #fff1f2;
  color: #be123c;
  font-weight: 600;
}

.fc-tag-btn {
  border: 1px solid rgba(24, 24, 27, 0.08);
  border-radius: 6px;
  background: #ffffff;
  padding: 3px 8px;
  font-size: 11.5px;
  color: #52525b;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease, border-color 0.15s ease;
}

.fc-tag-btn:hover {
  border-color: rgba(24, 24, 27, 0.2);
  color: #18181b;
}

.fc-tag-btn.active {
  border-color: rgba(229, 72, 77, 0.35);
  background: #fff1f2;
  color: #be123c;
  font-weight: 600;
}

.fc-drawer-root {
  position: fixed;
  inset: 0;
  z-index: 120;
  display: flex;
}

.fc-drawer-backdrop {
  position: absolute;
  inset: 0;
  background: rgba(20, 20, 20, 0.45);
}

.fc-drawer-panel {
  position: relative;
  display: flex;
  flex-direction: column;
  width: min(300px, 86vw);
  height: 100%;
  background: #ffffff;
  border-right: 1px solid #e8e8e8;
  box-shadow: 0 12px 40px rgba(0, 0, 0, 0.18);
  animation: fc-drawer-in 0.18s ease-out;
}

@keyframes fc-drawer-in {
  from {
    opacity: 0.6;
    transform: translateX(-16px);
  }
  to {
    opacity: 1;
    transform: none;
  }
}

.fc-drawer-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  padding: 14px 16px;
  border-bottom: 1px solid #e8e8e8;
}

.fc-drawer-title {
  margin: 0;
  font-size: 14px;
  font-weight: 800;
  color: #222222;
}

.fc-drawer-sub {
  margin: 2px 0 0;
  font-size: 11.5px;
  color: #858585;
}

.fc-drawer-close {
  display: inline-flex;
  width: 30px;
  height: 30px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  border: 1px solid #e2e2e2;
  border-radius: 3px;
  background: #ffffff;
  color: #606060;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.fc-drawer-close svg {
  display: block;
  width: 16px;
  height: 16px;
}

.fc-drawer-close:hover {
  background: #f4f4f4;
  color: #222222;
}

.fc-drawer-body {
  display: flex;
  flex: 1;
  min-height: 0;
  flex-direction: column;
  gap: 18px;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 16px;
}

.fc-drawer-foot {
  display: flex;
  gap: 8px;
  padding: 12px 16px;
  border-top: 1px solid #e8e8e8;
  background: #ffffff;
}

/* JS 视口探测生效前的兜底：窄屏直接隐藏两种侧栏形态，避免首帧闪现 */
@media (max-width: 639.98px) {
  .fc-sidebar-full,
  .fc-side-rail {
    display: none;
  }

  .fc-edge-handle {
    display: none;
  }
}
</style>