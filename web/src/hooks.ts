import { useState, useSyncExternalStore } from 'react'

export function usePanelCollapsed(key: string, defaultCollapsed = false) {
  const [preference, setPreference] = useState(() => {
    try {
      const saved = localStorage.getItem(key)
      if (saved !== null) return saved === '1'
    } catch {
      // Без доступа к хранилищу настройка действует до ухода со страницы.
    }
  })
  const collapsed = preference ?? defaultCollapsed
  function toggle() {
    setPreference(!collapsed)
    try {
      localStorage.setItem(key, collapsed ? '0' : '1')
    } catch {
      // Локальное состояние панели уже обновлено.
    }
  }
  return [collapsed, toggle] as const
}

// useMediaQuery — совпадает ли сейчас медиазапрос; обновляется при изменении размера окна.
export function useMediaQuery(query: string): boolean {
  return useSyncExternalStore(
    (cb) => {
      const m = window.matchMedia(query)
      m.addEventListener('change', cb)
      return () => m.removeEventListener('change', cb)
    },
    () => window.matchMedia(query).matches,
  )
}
