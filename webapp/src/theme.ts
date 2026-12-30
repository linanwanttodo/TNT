// 主题偏好工具：桌面宿主与 React 设置页共用同一份持久化配置
export type ThemePref = 'system' | 'light' | 'dark'
export type ResolvedTheme = 'light' | 'dark'

export const THEME_STORAGE_KEY = 'barezen.theme.v1'
// 自定义事件：通知其它组件主题已经变化（例如侧栏与设置页需同步）
export const THEME_EVENT = 'barezen:theme'

const LEGACY_KEY = 'bz-theme'

export function systemTheme(): ResolvedTheme {
  return typeof window !== 'undefined' && window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches
    ? 'light'
    : 'dark'
}

// 读取用户主题偏好，兼容旧版 bz-theme 键
export function readThemePref(): ThemePref {
  try {
    const saved = localStorage.getItem(THEME_STORAGE_KEY)
    if (saved === 'light' || saved === 'dark' || saved === 'system') return saved
    const legacy = localStorage.getItem(LEGACY_KEY)
    if (legacy === 'light' || legacy === 'dark') return legacy
  } catch {}
  return 'system'
}

export function resolveTheme(pref: ThemePref): ResolvedTheme {
  return pref === 'system' ? systemTheme() : pref
}

// 应用主题：写入 data-theme（system 时按系统配色解析）并持久化
export function applyThemePref(pref: ThemePref): ResolvedTheme {
  const resolved = resolveTheme(pref)
  document.documentElement.setAttribute('data-theme', resolved)
  try {
    localStorage.setItem(THEME_STORAGE_KEY, pref)
    localStorage.removeItem(LEGACY_KEY)
  } catch {}
  window.dispatchEvent(new CustomEvent(THEME_EVENT, { detail: { pref, resolved } }))
  return resolved
}
