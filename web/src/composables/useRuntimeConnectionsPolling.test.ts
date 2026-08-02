import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useRuntimeConnectionsPolling, type VisibilitySource } from './useRuntimeConnectionsPolling'

class FakeVisibilitySource implements VisibilitySource {
  hidden = false
  private listeners = new Set<() => void>()

  addEventListener(_type: 'visibilitychange', listener: () => void) {
    this.listeners.add(listener)
  }

  removeEventListener(_type: 'visibilitychange', listener: () => void) {
    this.listeners.delete(listener)
  }

  dispatch() {
    for (const listener of this.listeners) listener()
  }

  listenerCount() {
    return this.listeners.size
  }
}

describe('useRuntimeConnectionsPolling', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('立即刷新，且上一次请求未结束时不重叠发送', async () => {
    let release: () => void = () => {}
    const refresh = vi.fn(() => new Promise<void>((resolve) => { release = resolve }))
    const visibility = new FakeVisibilitySource()
    const polling = useRuntimeConnectionsPolling({ refresh, intervalMs: 100, visibility })

    polling.start()
    await Promise.resolve()
    expect(refresh).toHaveBeenCalledTimes(1)

    await vi.advanceTimersByTimeAsync(350)
    expect(refresh).toHaveBeenCalledTimes(1)

    release()
    await Promise.resolve()
    await vi.advanceTimersByTimeAsync(100)
    expect(refresh).toHaveBeenCalledTimes(2)

    polling.dispose()
  })

  it('页面隐藏时暂停，恢复可见立即刷新，dispose 清理 timer 与 listener', async () => {
    const refresh = vi.fn(async () => {})
    const visibility = new FakeVisibilitySource()
    visibility.hidden = true
    const polling = useRuntimeConnectionsPolling({ refresh, intervalMs: 100, visibility })

    polling.start()
    await vi.advanceTimersByTimeAsync(500)
    expect(refresh).not.toHaveBeenCalled()
    expect(visibility.listenerCount()).toBe(1)

    visibility.hidden = false
    visibility.dispatch()
    await Promise.resolve()
    expect(refresh).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(200)
    expect(refresh).toHaveBeenCalledTimes(3)

    visibility.hidden = true
    visibility.dispatch()
    await vi.advanceTimersByTimeAsync(500)
    expect(refresh).toHaveBeenCalledTimes(3)

    polling.dispose()
    expect(visibility.listenerCount()).toBe(0)
    visibility.hidden = false
    visibility.dispatch()
    await vi.advanceTimersByTimeAsync(500)
    expect(refresh).toHaveBeenCalledTimes(3)
  })
})
