<script setup lang="ts">
import { buildModelTooltip, formatCostCny, formatModelDisplayName, resolveModelBrand } from '~/utils/models'

const props = withDefaults(
  defineProps<{
    modelName?: string | null
    cost?: number | null
    showCost?: boolean
    size?: 'sm' | 'md'
  }>(),
  {
    modelName: '',
    cost: null,
    showCost: true,
    size: 'sm'
  }
)

const brand = computed(() => resolveModelBrand(props.modelName))
const costText = computed(() => {
  if (!props.showCost || props.cost === null || props.cost === undefined) return ''
  const num = Number(props.cost)
  if (!Number.isFinite(num) || num <= 0) return ''
  return formatCostCny(num)
})
const showBrandLabel = computed(() => !costText.value && props.size === 'md')
const displayName = computed(() => formatModelDisplayName(props.modelName))
const tooltip = computed(() => {
  if (!props.showCost || props.cost === null || props.cost === undefined || Number(props.cost) <= 0) {
    return buildModelTooltip(displayName.value)
  }
  return buildModelTooltip(displayName.value, props.cost)
})
</script>

<template>
  <span
    class="fc-model-badge fc-num"
    :class="[
      size === 'md' ? 'fc-model-badge-md' : 'fc-model-badge-sm',
      !costText && !showBrandLabel ? 'fc-model-badge-icon-only' : ''
    ]"
    tabindex="0"
    role="img"
    :aria-label="tooltip"
  >
    <img
      :src="brand.iconUrl"
      alt=""
      width="16"
      height="16"
      class="fc-model-ico"
      decoding="async"
    />
    <span v-if="costText" class="fc-model-cost">{{ costText }}</span>
    <span v-else-if="showBrandLabel" class="fc-model-name">{{ brand.label }}</span>
    <span class="fc-model-tooltip" role="tooltip">{{ tooltip }}</span>
  </span>
</template>

<style scoped>
.fc-model-badge {
  position: relative;
  display: inline-flex;
  align-items: center;
  border: 1px solid rgba(24, 24, 27, 0.07);
  border-radius: 5px;
  background: #f4f3ef;
  color: #27272a;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
  flex-shrink: 0;
  cursor: default;
  outline: none;
}

.fc-model-badge-sm {
  gap: 4px;
  padding: 2px 6px 2px 2px;
  font-size: 11px;
}

.fc-model-badge-md {
  gap: 5px;
  padding: 3px 8px 3px 3px;
  font-size: 12px;
}

.fc-model-badge-icon-only {
  padding: 2px;
}

.fc-model-name {
  font-weight: 600;
  color: #3f3f46;
}

.fc-model-badge:focus-visible {
  outline: 2px solid rgba(250, 92, 92, 0.5);
  outline-offset: 2px;
}

.fc-model-ico {
  display: inline-block;
  width: 16px;
  height: 16px;
  flex-shrink: 0;
  border-radius: 3px;
  background: #ffffff;
  object-fit: contain;
}

.fc-model-tooltip {
  position: absolute;
  bottom: calc(100% + 7px);
  left: 50%;
  z-index: 90;
  transform: translateX(-50%) translateY(2px);
  padding: 4px 8px;
  border-radius: 4px;
  background: #1f2937;
  color: #ffffff;
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.18);
  font-family: -apple-system, BlinkMacSystemFont, 'PingFang SC', 'Microsoft YaHei', 'Segoe UI', sans-serif;
  font-size: 11px;
  font-weight: 600;
  line-height: 1.4;
  white-space: nowrap;
  pointer-events: none;
  opacity: 0;
  visibility: hidden;
  transition: opacity 0.12s ease, transform 0.12s ease, visibility 0.12s ease;
}

.fc-model-tooltip::before {
  content: '';
  position: absolute;
  top: 100%;
  left: 50%;
  transform: translateX(-50%);
  border: 5px solid transparent;
  border-top-color: #1f2937;
}

.fc-model-badge:hover .fc-model-tooltip,
.fc-model-badge:focus-visible .fc-model-tooltip,
.fc-model-badge:focus-within .fc-model-tooltip {
  opacity: 1;
  visibility: visible;
  transform: translateX(-50%) translateY(0);
}
</style>
