import { getCurrentInstance, onBeforeUnmount } from 'vue'

export interface VisibilitySource {
  hidden: boolean
  addEventListener(type: 'visibilitychange', listener: () => void): void
  removeEventListener(type: 'visibilitychange', listener: () => void): void
}

interface RuntimeConnectionsPollingOptions {
  refresh: () => Promise<void>
  intervalMs?: number
  visibility?: VisibilitySource
}

/**
 * 活动连接是只读观测数据：页面可见时定时拉取，隐藏时暂停，避免后台页面
 * 持续唤醒 dae/panel；同一时间只允许一个请求，卸载时清理所有资源。
 */
export function useRuntimeConnectionsPolling(options: RuntimeConnectionsPollingOptions) {
  const visibility = options.visibility ?? (typeof document === 'undefined' ? undefined : document)
  const intervalMs = options.intervalMs ?? 3000
  let timer: ReturnType<typeof setTimeout> | undefined
  let inFlight = false
  let disposed = false

  function stop() {
    if (timer !== undefined) {
      clearTimeout(timer)
      timer = undefined
    }
  }

  function schedule() {
    stop()
    if (disposed || visibility?.hidden) return
    timer = setTimeout(() => {
      timer = undefined
      void tick()
    }, intervalMs)
  }

  async function tick() {
    if (disposed || visibility?.hidden || inFlight) return
    inFlight = true
    try {
      await options.refresh()
    } finally {
      inFlight = false
      schedule()
    }
  }

  function handleVisibilityChange() {
    if (disposed) return
    if (visibility?.hidden) {
      stop()
      return
    }
    void tick()
  }

  function start() {
    if (disposed) return
    stop()
    if (visibility?.hidden) return
    void tick()
  }

  function dispose() {
    if (disposed) return
    disposed = true
    stop()
    visibility?.removeEventListener('visibilitychange', handleVisibilityChange)
  }

  visibility?.addEventListener('visibilitychange', handleVisibilityChange)
  if (getCurrentInstance()) onBeforeUnmount(dispose)

  return { start, stop, dispose }
}
