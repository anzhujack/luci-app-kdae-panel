import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { APIError, getJSON } from '../api/client'
import type { RuntimeConnection, RuntimeConnectionsPage, RuntimeConnectionProtocol } from '../types/api'
import { useRuntimeConnectionsPolling } from '../composables/useRuntimeConnectionsPolling'

const DEFAULT_LIMIT = 100

export function useRuntimeConnections(options: { intervalMs?: number } = {}) {
  const page = ref<RuntimeConnectionsPage | null>(null)
  const loading = ref(true)
  const refreshing = ref(false)
  const error = ref('')
  const protocol = ref<RuntimeConnectionProtocol | ''>('')
  const query = ref('')
  const offset = ref(0)
  const limit = ref(DEFAULT_LIMIT)
  let requestGeneration = 0

  const items = computed(() => page.value?.items ?? [])
  const counts = computed(() => page.value?.counts ?? { tcp: 0, udp: 0, total: 0 })
  const hasPrevious = computed(() => offset.value > 0)
  const hasNext = computed(() => Boolean(page.value?.truncated))

  async function refresh(silent = true) {
    const generation = ++requestGeneration
    if (silent) refreshing.value = true
    else loading.value = true
    try {
      const params = new URLSearchParams({
        limit: String(limit.value),
        offset: String(offset.value),
      })
      if (protocol.value) params.set('protocol', protocol.value)
      if (query.value.trim()) params.set('q', query.value.trim())
      const next = await getJSON<RuntimeConnectionsPage>(`/api/v1/runtime/connections?${params.toString()}`)
      if (generation === requestGeneration) {
        page.value = next
        error.value = ''
      }
    } catch (reason) {
      if (generation !== requestGeneration) return
      if (reason instanceof APIError && reason.status === 503) {
        error.value = 'dae 活动连接接口暂不可用；代理主服务不受影响。'
      } else {
        error.value = reason instanceof Error ? reason.message : '读取活动连接失败'
      }
    } finally {
      if (generation === requestGeneration) {
        loading.value = false
        refreshing.value = false
      }
    }
  }

  function resetAndRefresh() {
    offset.value = 0
    void refresh()
  }

  function setProtocol(value: RuntimeConnectionProtocol | '') {
    protocol.value = value
    resetAndRefresh()
  }

  function setQuery(value: string) {
    query.value = value
    resetAndRefresh()
  }

  function previousPage() {
    offset.value = Math.max(0, offset.value - limit.value)
    void refresh()
  }

  function nextPage() {
    if (!hasNext.value) return
    offset.value += limit.value
    void refresh()
  }

  const polling = useRuntimeConnectionsPolling({
    refresh: () => refresh(true),
    intervalMs: options.intervalMs ?? 3000,
  })

  onMounted(() => {
    polling.start()
  })
  onBeforeUnmount(() => {
    polling.dispose()
  })

  return {
    page,
    items,
    counts,
    loading,
    refreshing,
    error,
    protocol,
    query,
    offset,
    limit,
    hasPrevious,
    hasNext,
    refresh,
    setProtocol,
    setQuery,
    previousPage,
    nextPage,
  }
}

export function connectionTargetLabel(connection: RuntimeConnection): string {
  return connection.domain || connection.destination || connection.target || '—'
}
