import { computed, onBeforeUnmount, ref } from 'vue'
import {
  connectMonitor,
  parseTopics,
  type MonitorConnection,
  type MonitorEvent,
  type MonitorStatus,
} from '../lib/realtime_monitor'

const MAX_EVENTS = 200

export function useRealtimeMonitor() {
  const topicInput = ref('')
  const status = ref<MonitorStatus>('idle')
  const statusMessage = ref('')
  const events = ref<MonitorEvent[]>([])
  const paused = ref(false)
  const inputError = ref('')
  let connection: MonitorConnection | null = null
  let sequence = 0

  const connected = computed(() => status.value !== 'idle')

  function stop(): void {
    if (connection) {
      connection.close()
      connection = null
    }
    status.value = 'idle'
    statusMessage.value = ''
  }

  function start(): void {
    const topics = parseTopics(topicInput.value)
    if (topics.length === 0) {
      inputError.value = 'Enter at least one topic, for example a collection id.'
      return
    }
    inputError.value = ''
    stop()
    paused.value = false
    connection = connectMonitor({
      topics,
      onStatus: (next, message) => {
        status.value = next
        statusMessage.value = message ?? ''
      },
      onEvent: (incoming) => {
        if (paused.value) {
          return
        }
        sequence += 1
        events.value = [{ seq: sequence, ...incoming }, ...events.value].slice(0, MAX_EVENTS)
      },
    })
  }

  function togglePause(): void {
    paused.value = !paused.value
  }

  function clear(): void {
    events.value = []
  }

  onBeforeUnmount(stop)

  return {
    topicInput,
    status,
    statusMessage,
    events,
    paused,
    inputError,
    connected,
    start,
    stop,
    togglePause,
    clear,
  }
}
