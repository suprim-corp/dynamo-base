import { onBeforeUnmount, ref } from 'vue'
import { connectRealtime, type LiveStatus, type RealtimeConnection } from '../lib/realtime'

export function useRealtimeRefresh(onRefresh: () => void) {
  const status = ref<LiveStatus>('off')
  const paused = ref(false)
  let connection: RealtimeConnection | null = null
  let timer: number | undefined

  function cancelTimer(): void {
    if (timer !== undefined) {
      window.clearTimeout(timer)
      timer = undefined
    }
  }

  function schedule(): void {
    if (paused.value) {
      return
    }
    cancelTimer()
    timer = window.setTimeout(() => {
      timer = undefined
      onRefresh()
    }, 200)
  }

  function stop(): void {
    cancelTimer()
    if (connection) {
      connection.close()
      connection = null
    }
    status.value = 'off'
  }

  function start(topic: string): void {
    stop()
    if (paused.value) {
      return
    }
    try {
      connection = connectRealtime({
        topic,
        onEvent: schedule,
        onStatus: (next) => {
          status.value = next
        },
      })
    } catch {
      status.value = 'error'
    }
  }

  function toggle(topic: string): void {
    paused.value = !paused.value
    if (paused.value) {
      stop()
    } else {
      start(topic)
    }
  }

  onBeforeUnmount(stop)

  return { status, paused, start, stop, toggle }
}
