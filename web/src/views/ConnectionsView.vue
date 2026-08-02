<script setup lang="ts">
import { computed, h } from 'vue'
import {
  NAlert,
  NButton,
  NCard,
  NDataTable,
  NIcon,
  NInput,
  NRadioButton,
  NRadioGroup,
  NSpace,
  NTag,
  NText,
  type DataTableColumns,
} from 'naive-ui'
import {
  ChevronBackOutline,
  ChevronForwardOutline,
  RefreshOutline,
  SearchOutline,
} from '@vicons/ionicons5'
import { useRuntimeConnections } from '../composables/useRuntimeConnections'
import type { RuntimeConnection, RuntimeConnectionProtocol } from '../types/api'
import { formatDateTime, formatUptime } from '../utils/format'

const runtime = useRuntimeConnections({ intervalMs: 4000 })
const protocolOptions: Array<{ label: string; value: RuntimeConnectionProtocol | '' }> = [
  { label: '全部', value: '' },
  { label: 'TCP', value: 'tcp' },
  { label: 'UDP', value: 'udp' },
]
const visibleRange = computed(() => {
  if (!runtime.page.value || runtime.page.value.items.length === 0) return '0 条'
  const start = runtime.page.value.offset + 1
  const end = runtime.page.value.offset + runtime.page.value.items.length
  return `${start}–${end} / ${runtime.page.value.matched}`
})

function endpointCell(primary: string, secondary?: string) {
  return h('div', { class: 'connection-cell' }, [
    h('strong', { class: 'mono connection-primary' }, primary || '—'),
    secondary ? h('span', { class: 'mono connection-secondary' }, secondary) : null,
  ])
}

const columns: DataTableColumns<RuntimeConnection> = [
  {
    title: '协议',
    key: 'protocol',
    width: 70,
    render: (row) => h(NTag, {
      size: 'small',
      bordered: false,
      type: row.protocol === 'tcp' ? 'info' : 'success',
    }, { default: () => row.protocol.toUpperCase() }),
  },
  {
    title: '来源',
    key: 'source',
    width: 155,
    render: (row) => h('span', { class: 'mono connection-primary' }, row.source || '—'),
  },
  {
    title: '识别目标 / 原始目标',
    key: 'destination',
    width: 225,
    render: (row) => endpointCell(row.domain || row.destination, row.domain ? row.destination : undefined),
  },
  {
    title: '实际拨号目标',
    key: 'target',
    width: 180,
    render: (row) => h('span', { class: 'mono connection-primary' }, row.target || '—'),
  },
  {
    title: '出口',
    key: 'outbound',
    width: 160,
    render: (row) => endpointCell(row.outbound || '—', row.node),
  },
  {
    title: 'Mark',
    key: 'mark',
    width: 75,
    render: (row) => h('span', { class: 'mono' }, `0x${row.mark.toString(16)}`),
  },
  {
    title: '建立时间 / 持续',
    key: 'startedAt',
    width: 175,
    render: (row) => endpointCell(formatDateTime(row.startedAt), formatUptime(row.ageSeconds)),
  },
]
</script>

<template>
  <div class="page-stack connections-page">
    <div class="page-toolbar">
      <div>
        <h2>活动连接</h2>
        <NText depth="3">来自 dae 进程内部当前持有的 TCP flow 与 UDP session</NText>
      </div>
      <NButton secondary :loading="runtime.refreshing.value" @click="runtime.refresh(true)">
        <template #icon><NIcon><RefreshOutline /></NIcon></template>
        刷新
      </NButton>
    </div>

    <NAlert v-if="runtime.error.value" type="warning" :bordered="false">
      {{ runtime.error.value }}
    </NAlert>

    <div class="connection-summary" aria-label="活动连接计数">
      <div>
        <NText depth="3">总连接</NText>
        <strong>{{ runtime.counts.value.total }}</strong>
      </div>
      <div>
        <NText depth="3">TCP</NText>
        <strong>{{ runtime.counts.value.tcp }}</strong>
      </div>
      <div>
        <NText depth="3">UDP</NText>
        <strong>{{ runtime.counts.value.udp }}</strong>
      </div>
      <NText depth="3" class="connection-generated">
        快照 {{ formatDateTime(runtime.page.value?.generatedAt) }}
      </NText>
    </div>

    <NCard class="connections-table-card" content-style="padding: 0;">
      <div class="connections-toolbar">
        <NRadioGroup
          :value="runtime.protocol.value"
          size="small"
          @update:value="runtime.setProtocol($event as RuntimeConnectionProtocol | '')"
        >
          <NRadioButton v-for="option in protocolOptions" :key="option.value || 'all'" :value="option.value">
            {{ option.label }}
          </NRadioButton>
        </NRadioGroup>
        <NInput
          :value="runtime.query.value"
          clearable
          maxlength="128"
          placeholder="搜索域名、目标、出口或节点"
          class="connections-search"
          @update:value="runtime.setQuery"
        >
          <template #prefix><NIcon><SearchOutline /></NIcon></template>
        </NInput>
      </div>

      <NDataTable
        :columns="columns"
        :data="runtime.items.value"
        :loading="runtime.loading.value"
        :row-key="(row: RuntimeConnection) => row.id"
        :scroll-x="1040"
        :bordered="false"
        size="small"
      >
        <template #empty>
          <div class="connections-empty">
            <NText depth="3">当前筛选下没有活动连接</NText>
          </div>
        </template>
      </NDataTable>

      <div class="connections-pagination">
        <NText depth="3">{{ visibleRange }}</NText>
        <NSpace size="small">
          <NButton
            quaternary
            circle
            title="上一页"
            :disabled="!runtime.hasPrevious.value"
            @click="runtime.previousPage"
          >
            <template #icon><NIcon><ChevronBackOutline /></NIcon></template>
          </NButton>
          <NButton
            quaternary
            circle
            title="下一页"
            :disabled="!runtime.hasNext.value"
            @click="runtime.nextPage"
          >
            <template #icon><NIcon><ChevronForwardOutline /></NIcon></template>
          </NButton>
        </NSpace>
      </div>
    </NCard>
  </div>
</template>
