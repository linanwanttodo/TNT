import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useI18n } from '../i18n'
import { applyThemePref, readThemePref, THEME_EVENT, type ThemePref } from '../theme'
import './settings.css'

/* ==========================================================================
   设置视图：从桌面宿主 go/web/index.html 完整迁移到 React
   · 左栏 240px：标题 + 搜索框 + 六个设置分区 + 底部账号入口
   · 右侧内容列：General / Profile / Models / Review / Shortcuts / Integrations
   · 所有可见文案通过 i18n 字典读取，语言与偏好写入 localStorage
   ========================================================================== */

type SectionId = 'general' | 'profile' | 'models' | 'review' | 'shortcuts' | 'integrations'

const SECTIONS: SectionId[] = ['general', 'profile', 'models', 'review', 'shortcuts', 'integrations']

type AgentModel = { id: string; name?: string; isDefault?: boolean }
type Agent = { id: string; name?: string; models?: AgentModel[] }
type AuthUser = { email?: string; name?: string }
type UsageData = {
  tokens?: { total?: number; input?: number; output?: number; cacheRead?: number }
  cost?: number
  models?: { name?: string; tokens?: number; cost?: number }[]
}

/* localStorage 键：与桌面宿主 index.html 完全一致，保证偏好互通 */
const SETTINGS_KEYS = {
  server: 'barezen.serverUrl.v1',
  token: 'barezen.authToken.v1',
  user: 'barezen.authUser.v1',
  agent: 'barezen.agentId.v1',
  model: 'barezen.modelId.v1',
}

const PREF_KEYS = {
  enterBehavior: 'barezen.pref.enterBehavior.v1',
  density: 'barezen.pref.density.v1',
  autoUpdate: 'barezen.pref.autoUpdate.v1',
  restoreTabs: 'barezen.pref.restoreTabs.v1',
  stream: 'barezen.pref.stream.v1',
  reviewDepth: 'barezen.pref.reviewDepth.v1',
  reviewWhen: 'barezen.pref.reviewWhen.v1',
  reviewAuto: 'barezen.pref.reviewAuto.v1',
  reviewBlock: 'barezen.pref.reviewBlock.v1',
  reviewCoverage: 'barezen.pref.reviewCoverage.v1',
}

const NOTIFY_KEYS = {
  finished: 'barezen.notify.finished.v1',
  input: 'barezen.notify.input.v1',
  approval: 'barezen.notify.approval.v1',
  failed: 'barezen.notify.failed.v1',
  permissionAsked: 'barezen.notify.permissionAsked.v1',
}

type PrefState = {
  enterBehavior: 'send' | 'newline'
  density: 'comfortable' | 'compact'
  autoUpdate: boolean
  restoreTabs: boolean
  stream: boolean
  reviewDepth: 'quick' | 'standard' | 'thorough'
  reviewWhen: 'turn' | 'request'
  reviewAuto: boolean
  reviewBlock: boolean
  reviewCoverage: boolean
}

const DEFAULT_PREFS: PrefState = {
  enterBehavior: 'send',
  density: 'comfortable',
  autoUpdate: true,
  restoreTabs: true,
  stream: true,
  reviewDepth: 'standard',
  reviewWhen: 'turn',
  reviewAuto: false,
  reviewBlock: true,
  reviewCoverage: true,
}

type NotifyState = { finished: boolean; input: boolean; approval: boolean; failed: boolean }

function readStorage(key: string): string {
  try {
    return localStorage.getItem(key) || ''
  } catch {
    return ''
  }
}

function writeStorage(key: string, value: string | null) {
  try {
    if (value == null || value === '') localStorage.removeItem(key)
    else localStorage.setItem(key, value)
  } catch {}
}

function loadPrefs(): PrefState {
  return {
    enterBehavior: readStorage(PREF_KEYS.enterBehavior) === 'newline' ? 'newline' : 'send',
    density: readStorage(PREF_KEYS.density) === 'compact' ? 'compact' : 'comfortable',
    autoUpdate: readStorage(PREF_KEYS.autoUpdate) !== '0',
    restoreTabs: readStorage(PREF_KEYS.restoreTabs) !== '0',
    stream: readStorage(PREF_KEYS.stream) !== '0',
    reviewDepth: (['quick', 'standard', 'thorough'] as const).includes(readStorage(PREF_KEYS.reviewDepth) as never)
      ? (readStorage(PREF_KEYS.reviewDepth) as PrefState['reviewDepth'])
      : 'standard',
    reviewWhen: readStorage(PREF_KEYS.reviewWhen) === 'request' ? 'request' : 'turn',
    reviewAuto: readStorage(PREF_KEYS.reviewAuto) === '1',
    reviewBlock: readStorage(PREF_KEYS.reviewBlock) !== '0',
    reviewCoverage: readStorage(PREF_KEYS.reviewCoverage) !== '0',
  }
}

function loadNotifyPrefs(): NotifyState {
  return {
    finished: readStorage(NOTIFY_KEYS.finished) !== '0',
    input: readStorage(NOTIFY_KEYS.input) !== '0',
    approval: readStorage(NOTIFY_KEYS.approval) !== '0',
    failed: readStorage(NOTIFY_KEYS.failed) !== '0',
  }
}

function loadAccount(): { server: string; token: string; user: AuthUser | null } {
  let user: AuthUser | null = null
  try {
    const raw = readStorage(SETTINGS_KEYS.user)
    user = raw ? (JSON.parse(raw) as AuthUser) : null
  } catch {
    user = null
  }
  return { server: readStorage(SETTINGS_KEYS.server), token: readStorage(SETTINGS_KEYS.token), user }
}

// 数字缩写：1.2k / 3.4M
function formatCompactNumber(n: number | undefined): string {
  const v = Number(n) || 0
  if (v >= 1e6) return (v / 1e6).toFixed(1) + 'M'
  if (v >= 1e3) return (v / 1e3).toFixed(1) + 'k'
  return String(v)
}

function trimBase(s: string): string {
  return (s || '').trim().replace(/\/+$/, '')
}

// 带认证头的服务端请求；base 为空时使用当前源
async function serverFetchWith(base: string, token: string, path: string, init?: RequestInit): Promise<Response> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json', ...(init?.headers as Record<string, string> | undefined) }
  if (token && !headers.Authorization) headers.Authorization = 'Bearer ' + token
  return fetch(base + path, { ...init, headers })
}

/* ---------- 图标：与 index.html 设置页相同的线性图标 ---------- */
const SECTION_ICONS: Record<SectionId, ReactNode> = {
  general: (
    <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round"><circle cx="8" cy="8" r="2.1" /><path d="M8 2l.8 1.6 1.8-.5.5 1.8 1.6.8-1 1.5 1 1.5-1.6.8-.5 1.8-1.8-.5L8 12.6l-.8-1.6-1.8.5-.5-1.8-1.6-.8 1-1.5-1-1.5 1.6-.8.5-1.8 1.8.5z" /></svg>
  ),
  profile: (
    <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round"><circle cx="8" cy="5.4" r="2.6" /><path d="M2.8 13.4c.6-2.4 2.6-3.8 5.2-3.8s4.6 1.4 5.2 3.8" /></svg>
  ),
  models: (
    <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round"><path d="M8 1.8l5 2.8v5.6L8 13l-5-2.8V4.6z" /><path d="M3 4.6L8 7.4l5-2.8M8 7.4V13" /></svg>
  ),
  review: (
    <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round"><path d="M2 4.4h12v7.2H7l-3 2.2v-2.2H2z" /><path d="M5 6.8l1.6 1.6L9.8 5.2" /></svg>
  ),
  shortcuts: (
    <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round"><rect x="1.8" y="3" width="12.4" height="10" rx="1.8" /><path d="M4.4 6h.01M6.8 6h.01M9.2 6h.01M11.6 6h.01M4.6 9.6h6.8" /></svg>
  ),
  integrations: (
    <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round"><path d="M6.2 9.8a2.8 2.8 0 010-4l1.6-1.6a2.8 2.8 0 014 4l-.8.8" /><path d="M9.8 6.2a2.8 2.8 0 010 4l-1.6 1.6a2.8 2.8 0 01-4-4l.8-.8" /></svg>
  ),
}

const PAGE_HEAD_ICONS: Record<SectionId, ReactNode> = {
  general: (
    <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round"><circle cx="10" cy="10" r="2.6" /><path d="M10 2.4l1 2 2.2-.6.6 2.2 2 1-1.2 1.8 1.2 1.8-2 1-.6 2.2-2.2-.6-1 2-1-2-2.2.6-.6-2.2-2-1 1.2-1.8-1.2-1.8 2-1 .6-2.2 2.2.6z" /></svg>
  ),
  profile: (
    <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round"><circle cx="10" cy="6.8" r="3.2" /><path d="M3.4 17c.8-3 3.3-4.8 6.6-4.8s5.8 1.8 6.6 4.8" /></svg>
  ),
  models: (
    <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round"><path d="M10 2.2l6.3 3.5v7L10 16.3l-6.3-3.6v-7z" /><path d="M3.7 5.7L10 9.3l6.3-3.6M10 9.3v7" /></svg>
  ),
  review: (
    <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round"><path d="M3 5.5h14v9H9l-3.8 2.8V14.5H3z" /><path d="M6.2 8.4l2 2 3.8-3.8" /></svg>
  ),
  shortcuts: (
    <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round"><rect x="2.2" y="4" width="15.6" height="12" rx="2.2" /><path d="M5.4 7.6h.01M8.4 7.6h.01M11.4 7.6h.01M14.4 7.6h.01M5.8 12h8.4" /></svg>
  ),
  integrations: (
    <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round"><path d="M7.8 12.4a3.5 3.5 0 010-5l2-2a3.5 3.5 0 015 5l-1 1" /><path d="M12.2 7.6a3.5 3.5 0 010 5l-2 2a3.5 3.5 0 01-5-5l1-1" /></svg>
  ),
}

const THEME_CHOICES: ThemePref[] = ['system', 'light', 'dark']

const SHORTCUT_ROWS = [
  { id: 'palette', keys: ['Ctrl/Cmd', 'K'] },
  { id: 'newTask', keys: ['Ctrl/Cmd', 'N'] },
  { id: 'settings', keys: ['Ctrl/Cmd', ','] },
  { id: 'panels', keys: ['Ctrl/Cmd', '1', '–', '5'] },
  { id: 'sidebar', keys: ['Ctrl/Cmd', 'B'] },
  { id: 'workspace', keys: ['Ctrl/Cmd', 'J'] },
  { id: 'send', keys: ['Enter'] },
  { id: 'newline', keys: ['Shift', 'Enter'] },
  { id: 'help', keys: ['?'] },
  { id: 'close', keys: ['Esc'] },
] as const

const NOTIFY_ROWS: { id: keyof NotifyState; key: string }[] = [
  { id: 'finished', key: 'finished' },
  { id: 'input', key: 'input' },
  { id: 'approval', key: 'approval' },
  { id: 'failed', key: 'failed' },
]

/* ---------- 设置搜索索引：翻译 key + 额外英文关键字 ---------- */
type SearchDef = {
  page: string[]
  sections: Record<string, { heading: string[]; rows: Record<string, string[]> }>
}

const SEARCH_INDEX: Record<SectionId, SearchDef> = {
  general: {
    page: ['settings.general.title', 'settings.general.desc'],
    sections: {
      appearance: {
        heading: ['settings.general.appearance.title', 'settings.general.appearance.desc', 'appearance theme'],
        rows: {
          theme: ['settings.general.theme.label', 'settings.general.theme.desc', 'theme dark light system'],
          language: ['settings.general.language.label', 'settings.general.language.desc', 'language locale'],
        },
      },
      behavior: {
        heading: ['settings.general.behavior.title', 'settings.general.behavior.desc', 'behavior composer updates'],
        rows: {
          enter: ['settings.general.enter.label', 'settings.general.enter.desc', 'enter send keyboard submit newline'],
          display: ['settings.general.display.label', 'settings.general.display.desc', 'density display compact comfortable'],
          autoUpdate: ['settings.general.autoUpdate.label', 'settings.general.autoUpdate.desc', 'updates auto check'],
          restoreTabs: ['settings.general.restoreTabs.label', 'settings.general.restoreTabs.desc', 'restore tabs session'],
        },
      },
      notifications: {
        heading: ['settings.general.notifications.title', 'settings.general.notifications.desc', 'notifications alerts'],
        rows: {
          browser: ['settings.general.notify.browserLabel', 'notifications permission browser'],
          finished: ['settings.general.notify.finished.label', 'settings.general.notify.finished.desc', 'turn complete notify'],
          input: ['settings.general.notify.input.label', 'settings.general.notify.input.desc', 'needs input notify'],
          approval: ['settings.general.notify.approval.label', 'settings.general.notify.approval.desc', 'authorization approval notify'],
          failed: ['settings.general.notify.failed.label', 'settings.general.notify.failed.desc', 'failed notify'],
        },
      },
    },
  },
  profile: {
    page: ['settings.profile.title', 'settings.profile.desc'],
    sections: {
      account: {
        heading: ['settings.profile.account.title', 'settings.profile.account.desc', 'account profile login'],
        rows: {
          status: ['settings.profile.status.label', 'settings.profile.status.notSignedIn', 'account status login email'],
          login: ['settings.profile.login.email', 'settings.profile.login.password', 'settings.profile.login.submit', 'login password'],
        },
      },
      usage: {
        heading: ['settings.profile.usage.title', 'settings.profile.usage.desc', 'usage tokens cost'],
        rows: {
          usage: ['settings.profile.usage.thisAccount.label', 'settings.profile.usage.totalTokens', 'tokens cost input output models spend'],
        },
      },
    },
  },
  models: {
    page: ['settings.models.title', 'settings.models.desc'],
    sections: {
      defaults: {
        heading: ['settings.models.defaults.title', 'settings.models.defaults.desc', 'models agents default model'],
        rows: {
          agent: ['settings.models.agent.label', 'settings.models.agent.desc', 'default agent'],
          model: ['settings.models.model.label', 'settings.models.model.desc', 'default model'],
          stream: ['settings.models.stream.label', 'settings.models.stream.desc', 'stream responses'],
        },
      },
      catalog: {
        heading: ['settings.models.available.title', 'settings.models.available.desc', 'catalog providers'],
        rows: {
          catalog: ['settings.models.available.title', 'settings.models.available.desc', 'models agents catalog available providers'],
        },
      },
    },
  },
  review: {
    page: ['settings.review.title', 'settings.review.desc'],
    sections: {
      defaults: {
        heading: ['settings.review.defaults.title', 'settings.review.defaults.desc', 'review automatic code changes'],
        rows: {
          depth: ['settings.review.depth.label', 'settings.review.depth.desc', 'review depth quick standard thorough'],
          when: ['settings.review.when.label', 'settings.review.when.desc', 'when review turn request'],
          auto: ['settings.review.auto.label', 'settings.review.auto.desc', 'auto review changes'],
          block: ['settings.review.block.label', 'settings.review.block.desc', 'block failing checks ci'],
          coverage: ['settings.review.coverage.label', 'settings.review.coverage.desc', 'include test coverage'],
        },
      },
    },
  },
  shortcuts: {
    page: ['settings.shortcuts.title', 'settings.shortcuts.desc'],
    sections: {
      keyboard: {
        heading: ['settings.shortcuts.keyboard.title', 'settings.shortcuts.keyboard.desc', 'shortcuts keyboard keybindings'],
        rows: {
          filter: ['settings.shortcuts.filter.label', 'settings.shortcuts.filter.desc', 'find shortcut search'],
          table: ['settings.shortcuts.table.command', 'settings.shortcuts.table.keybinding', 'command palette new task settings sidebar', 'shortcut'],
        },
      },
    },
  },
  integrations: {
    page: ['settings.integrations.title', 'settings.integrations.desc'],
    sections: {
      server: {
        heading: ['settings.integrations.server.title', 'settings.integrations.server.desc', 'server url host connection endpoint'],
        rows: {
          serverUrl: ['settings.integrations.serverUrl.label', 'settings.integrations.serverUrl.desc', 'server url host connection'],
        },
      },
      encryption: {
        heading: ['settings.integrations.encryption.title', 'settings.integrations.encryption.desc', 'e2ee encryption handshake noise'],
        rows: {
          e2ee: ['settings.integrations.e2ee.label', 'settings.integrations.e2ee.notTested', 'e2ee handshake encryption test'],
        },
      },
      updates: {
        heading: ['settings.integrations.updates.title', 'settings.integrations.updates.desc', 'updates version download release'],
        rows: {
          update: ['settings.integrations.update.label', 'settings.integrations.update.notChecked', 'update version download release check'],
        },
      },
    },
  },
}

/* ---------- 通用小控件 ---------- */
function SetSection({ title, desc, hidden, children }: { title: string; desc: string; hidden?: boolean; children: ReactNode }) {
  return (
    <section className="set-section" hidden={hidden}>
      <div className="set-section-head">
        <h2>{title}</h2>
        <p>{desc}</p>
      </div>
      {children}
    </section>
  )
}

function Card({ children }: { children: ReactNode }) {
  return <div className="set-card">{children}</div>
}

function Row({
  label,
  desc,
  control,
  stack,
  hidden,
  className = '',
}: {
  label: string
  desc?: string
  control: ReactNode
  stack?: boolean
  hidden?: boolean
  className?: string
}) {
  return (
    <div className={'set-row' + (desc ? ' has-desc' : '') + (stack ? ' set-row-stack' : '') + (className ? ' ' + className : '')} hidden={hidden}>
      <div className="set-row-text">
        <span className="set-row-label">{label}</span>
        {desc && <span className="set-row-desc">{desc}</span>}
      </div>
      <div className="set-row-control">{control}</div>
    </div>
  )
}

function Switch({ checked, onChange, label }: { checked: boolean; onChange: (v: boolean) => void; label: string }) {
  return <input className="set-switch" type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} aria-label={label} />
}

function PageHead({ page }: { page: SectionId }) {
  const { t } = useI18n()
  return (
    <header className="set-page-head">
      <span className="set-page-icon">{PAGE_HEAD_ICONS[page]}</span>
      <div>
        <h1>{t(`settings.${page}.title`)}</h1>
        <p>{t(`settings.${page}.desc`)}</p>
      </div>
    </header>
  )
}

/* ==========================================================================
   设置主视图
   ========================================================================== */
export default function SettingsView({ onClose, initialSection = 'general' }: { onClose: () => void; initialSection?: SectionId }) {
  const { t, lang, setLang, languages } = useI18n()

  const [activeSection, setActiveSection] = useState<SectionId>(initialSection)
  const [search, setSearch] = useState('')
  const [toast, setToast] = useState('')
  const toastTimer = useRef<number | undefined>(undefined)
  const contentRef = useRef<HTMLElement>(null)

  const showToast = useCallback((msg: string) => {
    setToast(msg)
    window.clearTimeout(toastTimer.current)
    toastTimer.current = window.setTimeout(() => setToast(''), 2800)
  }, [])

  useEffect(() => () => window.clearTimeout(toastTimer.current), [])

  // 全屏设置视图禁用背景滚动，并支持 Esc 关闭
  useEffect(() => {
    const prev = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => {
      document.body.style.overflow = prev
      window.removeEventListener('keydown', onKey)
    }
  }, [onClose])

  /* ---------- 账户 / 服务器配置 ---------- */
  const [account, setAccount] = useState(() => loadAccount())
  const [hostServer, setHostServer] = useState('')
  const base = trimBase(account.server || hostServer)

  useEffect(() => {
    fetch('/config.json')
      .then((r) => (r.ok ? r.json() : null))
      .then((c) => {
        if (c && typeof c.server === 'string') setHostServer(c.server)
      })
      .catch(() => {})
  }, [])

  const persistAccount = useCallback((next: { server: string; token: string; user: AuthUser | null }) => {
    writeStorage(SETTINGS_KEYS.server, next.server)
    writeStorage(SETTINGS_KEYS.token, next.token)
    writeStorage(SETTINGS_KEYS.user, next.user ? JSON.stringify(next.user) : '')
  }, [])

  /* ---------- 本地偏好 ---------- */
  const [prefs, setPrefs] = useState<PrefState>(() => loadPrefs())

  const setPref = useCallback(<K extends keyof PrefState>(key: K, value: PrefState[K]) => {
    setPrefs((prev) => ({ ...prev, [key]: value }))
    if (typeof value === 'boolean') writeStorage(PREF_KEYS[key], value ? '1' : '0')
    else writeStorage(PREF_KEYS[key], String(value))
  }, [])

  // 主题：与桌面宿主共用同一套 localStorage 键
  const [themePref, setThemePref] = useState<ThemePref>(() => readThemePref())
  useEffect(() => {
    const sync = () => setThemePref(readThemePref())
    window.addEventListener(THEME_EVENT, sync)
    return () => window.removeEventListener(THEME_EVENT, sync)
  }, [])

  const chooseTheme = (pref: ThemePref) => {
    applyThemePref(pref)
    setThemePref(pref)
    showToast(t('settings.toast.theme', { name: t(`settings.general.theme.${pref}`) }))
  }

  const chooseLanguage = (code: string) => {
    const next = languages.find((l) => l.code === code)
    if (!next) return
    setLang(next.code)
    showToast(t('settings.toast.language', { name: next.label }))
  }

  /* ---------- 通知 ---------- */
  const [notify, setNotify] = useState<NotifyState>(() => loadNotifyPrefs())
  const notifySupported = typeof window !== 'undefined' && 'Notification' in window
  const [notifPermission, setNotifPermission] = useState<string>(() => (notifySupported ? Notification.permission : 'unsupported'))

  const refreshNotifPermission = useCallback(() => {
    setNotifPermission(notifySupported ? Notification.permission : 'unsupported')
  }, [notifySupported])

  // 首次启动只请求一次通知权限，之后由设置页按钮手动触发
  useEffect(() => {
    if (!notifySupported) return
    try {
      if (Notification.permission !== 'default') return
      if (readStorage(NOTIFY_KEYS.permissionAsked) === '1') return
      writeStorage(NOTIFY_KEYS.permissionAsked, '1')
      Notification.requestPermission().then(() => refreshNotifPermission()).catch(() => {})
    } catch {}
  }, [notifySupported, refreshNotifPermission])

  const requestNotify = () => {
    if (!notifySupported) return
    try {
      Notification.requestPermission().then(() => refreshNotifPermission()).catch(() => refreshNotifPermission())
    } catch {
      refreshNotifPermission()
    }
  }

  const setNotifyPref = (key: keyof NotifyState, value: boolean) => {
    setNotify((prev) => ({ ...prev, [key]: value }))
    writeStorage(NOTIFY_KEYS[key], value ? '1' : '0')
  }

  const notifyStatusText = (() => {
    if (!notifySupported) return { text: t('settings.general.notify.unsupported'), tone: 'err' }
    if (notifPermission === 'granted') return { text: t('settings.general.notify.granted'), tone: 'ok' }
    if (notifPermission === 'denied') return { text: t('settings.general.notify.denied'), tone: 'err' }
    return { text: t('settings.general.notify.notRequested'), tone: '' }
  })()
  const notifyButtonLabel = notifPermission === 'denied' ? t('settings.general.notify.retryPermission') : t('settings.general.notify.requestPermission')

  /* ---------- Profile：登录 / 用量 ---------- */
  const [loginEmail, setLoginEmail] = useState('')
  const [loginPassword, setLoginPassword] = useState('')
  const [loginBusy, setLoginBusy] = useState(false)
  const [loginError, setLoginError] = useState('')
  const [usage, setUsage] = useState<{ status: 'idle' | 'loading' | 'ready' | 'error' | 'expired' | 'signedout'; data?: UsageData; error?: string }>({ status: 'signedout' })

  const loadMe = useCallback(
    async (tok: string, b: string) => {
      if (!tok) return
      try {
        const r = await serverFetchWith(b, tok, '/api/me')
        if (!r.ok) return
        const d = await r.json().catch(() => ({}))
        const u = (d.user || d) as AuthUser
        if (u && typeof u === 'object' && (u.email || u.name)) {
          setAccount((prev) => {
            const next = { ...prev, user: u }
            persistAccount(next)
            return next
          })
        }
      } catch {}
    },
    [persistAccount],
  )

  const loadUsage = useCallback(
    async (tok: string, b: string) => {
      if (!tok) {
        setUsage({ status: 'signedout' })
        return
      }
      setUsage({ status: 'loading' })
      try {
        const r = await serverFetchWith(b, tok, '/api/usage')
        const d = await r.json().catch(() => ({}))
        if (r.status === 401 || r.status === 403) {
          setAccount((prev) => {
            const next = { ...prev, token: '' }
            persistAccount(next)
            return next
          })
          setUsage({ status: 'expired', error: (d && d.error) || '' })
          return
        }
        if (!r.ok) throw new Error((d && d.error) || 'HTTP ' + r.status)
        setUsage({ status: 'ready', data: d as UsageData })
      } catch (e) {
        setUsage({ status: 'error', error: e instanceof Error ? e.message : String(e) })
      }
    },
    [persistAccount],
  )

  const signedIn = !!(account.token && account.user)
  const accountName = account.user ? account.user.name || account.user.email || '' : ''

  const loginStatus = (() => {
    if (loginBusy) return { text: t('settings.profile.status.signingIn'), tone: '' }
    if (loginError) return { text: t('settings.profile.status.loginFailed', { error: loginError }), tone: '' }
    if (signedIn) return { text: t('settings.profile.status.signedInAs', { name: account.user?.email || account.user?.name || t('settings.foot.account') }), tone: 'ok' }
    if (account.token) return { text: t('settings.profile.status.signedInNoDetails'), tone: 'ok' }
    return { text: t('settings.profile.status.notSignedIn'), tone: '' }
  })()

  const performLogin = async () => {
    const email = loginEmail.trim()
    const password = loginPassword
    if (!email || !password) {
      showToast(t('settings.profile.login.needCredentials'))
      return
    }
    setLoginBusy(true)
    setLoginError('')
    try {
      const r = await serverFetchWith(base, account.token, '/api/auth/login', {
        method: 'POST',
        body: JSON.stringify({ email, password }),
      })
      const d = await r.json().catch(() => ({}))
      if (!r.ok) throw new Error((d && d.error) || 'HTTP ' + r.status)
      const next = { server: account.server, token: (d && d.token) || '', user: (d && d.user) || { email } }
      setAccount(next)
      persistAccount(next)
      setLoginPassword('')
      showToast(t('settings.profile.toast.signedIn'))
      void loadMe(next.token, base)
      void loadUsage(next.token, base)
    } catch (e) {
      setLoginError(e instanceof Error ? e.message : String(e))
    } finally {
      setLoginBusy(false)
    }
  }

  const performLogout = async () => {
    try {
      if (account.token) await serverFetchWith(base, account.token, '/api/auth/logout', { method: 'POST' })
    } catch {}
    const next = { ...account, token: '', user: null }
    setAccount(next)
    persistAccount(next)
    setLoginError('')
    setUsage({ status: 'signedout' })
  }

  // 切换到 Profile 时刷新账号信息与用量；已有 token 时自动拉取
  useEffect(() => {
    if (activeSection !== 'profile' || !account.token) return
    void loadMe(account.token, base)
    void loadUsage(account.token, base)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeSection, account.token])

  /* ---------- Models ---------- */
  const [agents, setAgents] = useState<Agent[]>([])
  const [catalogLoading, setCatalogLoading] = useState(true)
  const [agentId, setAgentId] = useState(() => readStorage(SETTINGS_KEYS.agent))
  const [modelId, setModelId] = useState(() => readStorage(SETTINGS_KEYS.model))

  useEffect(() => {
    let cancelled = false
    fetch('/api/agents')
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error('HTTP ' + r.status))))
      .then((d) => {
        if (cancelled) return
        const list: Agent[] = Array.isArray(d?.agents) ? d.agents : []
        setAgents(list)
        setAgentId((prev) => prev || (list[0] ? list[0].id : ''))
      })
      .catch(() => {
        if (!cancelled) setAgents([])
      })
      .finally(() => {
        if (!cancelled) setCatalogLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [])

  const currentAgent = agents.find((a) => a.id === agentId) || agents[0]
  const currentModels: AgentModel[] = currentAgent?.models || []

  const changeAgent = (id: string) => {
    setAgentId(id)
    setModelId('')
    writeStorage(SETTINGS_KEYS.agent, id)
    writeStorage(SETTINGS_KEYS.model, '')
  }

  const changeModel = (id: string) => {
    setModelId(id)
    writeStorage(SETTINGS_KEYS.model, id)
  }

  /* ---------- Integrations：服务器 / E2EE / 更新 ---------- */
  const [serverInput, setServerInput] = useState(() => trimBase(account.server || '') || (typeof location !== 'undefined' ? location.origin : ''))
  useEffect(() => {
    if (!account.server && hostServer) setServerInput(trimBase(hostServer))
  }, [hostServer, account.server])

  const saveServer = () => {
    const nextServer = trimBase(serverInput)
    const next = { ...account, server: nextServer }
    setAccount(next)
    persistAccount(next)
    setServerInput(nextServer || trimBase(hostServer) || (typeof location !== 'undefined' ? location.origin : ''))
    showToast(t('settings.integrations.toast.serverSaved'))
    void checkForUpdates(false, nextServer)
  }

  const resetServer = () => {
    const next = { ...account, server: '' }
    setAccount(next)
    persistAccount(next)
    setServerInput(trimBase(hostServer) || (typeof location !== 'undefined' ? location.origin : ''))
    showToast(t('settings.integrations.toast.serverReset'))
    void checkForUpdates(false, '')
  }

  const [e2ee, setE2ee] = useState<{ status: 'idle' | 'running' | 'ok' | 'error'; text?: string }>({ status: 'idle' })

  const testE2ee = async () => {
    setE2ee({ status: 'running' })
    try {
      const r = await fetch('/api/e2ee/handshake')
      const d = await r.json().catch(() => ({}))
      if (!r.ok || !d.ok) throw new Error((d && d.error) || 'HTTP ' + r.status)
      setE2ee({
        status: 'ok',
        text: t('settings.integrations.e2ee.ok', {
          protocol: d.protocol || 'Noise',
          messages: d.handshakeMessages || 3,
          bytes: d.handshakeBytes || 0,
        }),
      })
    } catch (e) {
      setE2ee({ status: 'error', text: t('settings.integrations.e2ee.failed', { error: e instanceof Error ? e.message : String(e) }) })
    }
  }

  const [update, setUpdate] = useState<{ status: 'idle' | 'checking' | 'ok' | 'error'; text?: string }>({ status: 'idle' })

  const checkForUpdates = useCallback(
    async (manual: boolean, serverOverride?: string) => {
      if (manual) setUpdate({ status: 'checking' })
      const server = serverOverride !== undefined ? serverOverride : account.server
      try {
        const query = server ? '?server=' + encodeURIComponent(server) : ''
        const r = await fetch('/api/update/check' + query, { cache: 'no-store' })
        const d = await r.json().catch(() => ({}))
        if (!r.ok) throw new Error((d && d.error) || 'HTTP ' + r.status)
        const latestSuffix = d.latest ? t('settings.integrations.update.latestSuffix', { latest: d.latest }) : ''
        setUpdate({
          status: 'ok',
          text: d.updateAvailable
            ? t('settings.integrations.update.available', { latest: d.latest || '', current: d.current || 'dev' })
            : t('settings.integrations.update.upToDate', { current: d.current || 'dev', latest: latestSuffix }),
        })
      } catch (e) {
        if (manual) setUpdate({ status: 'error', text: t('settings.integrations.update.failed', { error: e instanceof Error ? e.message : String(e) }) })
      }
    },
    [account.server, t],
  )

  // 启动时静默检查一次更新；文案变化（切换语言）时重新检查以刷新状态文本
  useEffect(() => {
    void checkForUpdates(false)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lang])

  /* ---------- Shortcuts ---------- */
  const [shortcutQuery, setShortcutQuery] = useState('')

  /* ---------- 设置搜索 ---------- */
  const q = search.trim().toLowerCase()

  const haystack = useCallback(
    (keys: string[]) => keys.map((k) => t(k)).join(' ').toLowerCase(),
    [t],
  )

  const searchState = useMemo(() => {
    if (!q) return null
    const sectionHit: Record<string, boolean> = {}
    const rowHit: Record<string, boolean> = {}
    const pageHit: Record<SectionId, boolean> = {} as Record<SectionId, boolean>
    for (const page of SECTIONS) {
      const def = SEARCH_INDEX[page]
      const pageText = haystack(def.page)
      let anyPage = false
      for (const [secId, sec] of Object.entries(def.sections)) {
        const secKey = page + '.' + secId
        const sectionLevel = pageText.includes(q) || haystack(sec.heading).includes(q)
        sectionHit[secKey] = sectionLevel
        let anySec = sectionLevel
        for (const [rowId, keys] of Object.entries(sec.rows)) {
          const hit = sectionLevel || haystack(keys).includes(q)
          rowHit[`${secKey}.${rowId}`] = hit
          if (hit) anySec = true
        }
        if (anySec) anyPage = true
      }
      pageHit[page] = anyPage
    }
    const firstMatch = SECTIONS.find((p) => pageHit[p]) || ''
    return { sectionHit, rowHit, pageHit, firstMatch }
  }, [q, haystack])

  const displayPage: SectionId = q ? (searchState?.firstMatch as SectionId) || activeSection : activeSection

  const rowVisible = (page: SectionId, secId: string, rowId: string) => {
    if (!q || !searchState) return true
    return !!searchState.rowHit[`${page}.${secId}.${rowId}`]
  }
  const sectionVisible = (page: SectionId, secId: string) => {
    if (!q || !searchState) return true
    return !!searchState.sectionHit[`${page}.${secId}`] || Object.keys(SEARCH_INDEX[page].sections[secId].rows).some((rowId) => rowVisible(page, secId, rowId))
  }

  const selectSection = (id: SectionId) => {
    setActiveSection(id)
    setSearch('')
    setShortcutQuery('')
  }

  // 页面切换时把内容区滚回顶部
  useEffect(() => {
    if (contentRef.current) contentRef.current.scrollTop = 0
  }, [displayPage])

  /* ---------- Shortcuts 过滤 ---------- */
  const shortcutRows = SHORTCUT_ROWS.filter((row) => {
    const fq = shortcutQuery.trim().toLowerCase()
    if (!fq) return true
    const text = [t(`settings.shortcuts.rows.${row.id}.label`), t(`settings.shortcuts.rows.${row.id}.when`), ...row.keys].join(' ').toLowerCase()
    return text.includes(fq)
  })

  const usageStat = (value: string, label: string) => (
    <div className="usage-stat">
      <b>{value}</b>
      <span>{label}</span>
    </div>
  )

  const renderPageVisible = (page: SectionId) => !q || displayPage === page

  return (
    <div className="settings-view" data-testid="settings-view">
      {/* 左栏：240px 设置导航 */}
      <aside className="settings-nav" aria-label={t('settings.searchAria')}>
        <header className="settings-nav-head">
          <button className="icon-btn" type="button" onClick={onClose} title={t('common.back')} aria-label={t('common.back')}>
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round"><path d="M9.5 3.5L5 8l4.5 4.5" /></svg>
          </button>
          <span className="settings-nav-title">{t('settings.title')}</span>
        </header>
        <div className="settings-search">
          <div className="settings-search-wrap">
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round"><circle cx="7" cy="7" r="4.4" /><path d="M10.4 10.4L14 14" /></svg>
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t('settings.searchPlaceholder')}
              aria-label={t('settings.searchAria')}
              autoComplete="off"
              spellCheck={false}
            />
          </div>
        </div>
        <div className="settings-nav-scroll">
          <nav className="settings-nav-list" aria-label={t('settings.title')}>
            {SECTIONS.map((id) => {
              const hidden = q && searchState && !searchState.pageHit[id]
              const active = id === displayPage
              return (
                <button
                  key={id}
                  className={'settings-nav-item' + (active ? ' active' : '')}
                  type="button"
                  hidden={!!hidden}
                  aria-current={active ? 'page' : undefined}
                  onClick={() => selectSection(id)}
                >
                  {SECTION_ICONS[id]}
                  <span>{t(`settings.nav.${id}`)}</span>
                </button>
              )
            })}
          </nav>
        </div>
        <footer className="settings-nav-foot">
          <span className="avatar">{signedIn && accountName ? accountName.charAt(0).toUpperCase() : '?'}</span>
          <div className="foot-text">
            <span className="foot-name">{signedIn ? accountName : t('settings.foot.notSignedIn')}</span>
            <span className="foot-sub">{signedIn ? account.user?.email || account.user?.name || t('settings.foot.account') : t('settings.foot.profileUsage')}</span>
          </div>
          <button className="text-btn ghost" type="button" onClick={() => selectSection('profile')}>{t('settings.foot.account')}</button>
        </footer>
      </aside>

      {/* 右侧内容区 */}
      <main className="settings-content" ref={contentRef}>
        <div className="settings-page">
          {/* ================= General ================= */}
          {displayPage === 'general' && renderPageVisible('general') && (
            <section className="settings-section-view active" data-settings-view="general">
              <PageHead page="general" />

              <SetSection title={t('settings.general.appearance.title')} desc={t('settings.general.appearance.desc')} hidden={!sectionVisible('general', 'appearance')}>
                <Card>
                  <Row
                    label={t('settings.general.theme.label')}
                    desc={t('settings.general.theme.desc')}
                    stack
                    hidden={!rowVisible('general', 'appearance', 'theme')}
                    control={
                      <div className="theme-picker" role="group" aria-label={t('settings.general.theme.aria')}>
                        {THEME_CHOICES.map((choice) => {
                          const on = themePref === choice
                          return (
                            <button
                              key={choice}
                              type="button"
                              className={'theme-choice' + (on ? ' active' : '')}
                              data-theme-choice={choice}
                              aria-pressed={on}
                              onClick={() => chooseTheme(choice)}
                            >
                              <span className="theme-preview" aria-hidden="true">
                                <span className="tp-side"><i></i><i></i><i></i><i></i></span>
                                <span className="tp-main"><b></b><i></i><i></i></span>
                              </span>
                              <span className="tc-name">{t(`settings.general.theme.${choice}`)}<span className="tc-dot"></span></span>
                            </button>
                          )
                        })}
                      </div>
                    }
                  />
                  <Row
                    label={t('settings.general.language.label')}
                    desc={t('settings.general.language.desc')}
                    hidden={!rowVisible('general', 'appearance', 'language')}
                    control={
                      <select className="set-select" value={lang} onChange={(e) => chooseLanguage(e.target.value)} aria-label={t('settings.general.language.aria')}>
                        {languages.map((l) => (
                          <option key={l.code} value={l.code}>{l.label}</option>
                        ))}
                      </select>
                    }
                  />
                </Card>
              </SetSection>

              <SetSection title={t('settings.general.behavior.title')} desc={t('settings.general.behavior.desc')} hidden={!sectionVisible('general', 'behavior')}>
                <Card>
                  <Row
                    label={t('settings.general.enter.label')}
                    desc={t('settings.general.enter.desc')}
                    hidden={!rowVisible('general', 'behavior', 'enter')}
                    control={
                      <div className="set-seg" role="group" aria-label={t('settings.general.enter.aria')}>
                        {(['send', 'newline'] as const).map((mode) => (
                          <button
                            key={mode}
                            type="button"
                            className={prefs.enterBehavior === mode ? 'active' : ''}
                            data-enter-behavior={mode}
                            onClick={() => setPref('enterBehavior', mode)}
                          >
                            {t(`settings.general.enter.${mode}`)}
                          </button>
                        ))}
                      </div>
                    }
                  />
                  <Row
                    label={t('settings.general.display.label')}
                    desc={t('settings.general.display.desc')}
                    hidden={!rowVisible('general', 'behavior', 'display')}
                    control={
                      <select className="set-select" value={prefs.density} onChange={(e) => setPref('density', e.target.value as PrefState['density'])} aria-label={t('settings.general.display.aria')}>
                        <option value="comfortable">{t('settings.general.display.comfortable')}</option>
                        <option value="compact">{t('settings.general.display.compact')}</option>
                      </select>
                    }
                  />
                  <Row
                    label={t('settings.general.autoUpdate.label')}
                    desc={t('settings.general.autoUpdate.desc')}
                    hidden={!rowVisible('general', 'behavior', 'autoUpdate')}
                    control={<Switch checked={prefs.autoUpdate} onChange={(v) => setPref('autoUpdate', v)} label={t('settings.general.autoUpdate.label')} />}
                  />
                  <Row
                    label={t('settings.general.restoreTabs.label')}
                    desc={t('settings.general.restoreTabs.desc')}
                    hidden={!rowVisible('general', 'behavior', 'restoreTabs')}
                    control={<Switch checked={prefs.restoreTabs} onChange={(v) => setPref('restoreTabs', v)} label={t('settings.general.restoreTabs.label')} />}
                  />
                </Card>
              </SetSection>

              <SetSection title={t('settings.general.notifications.title')} desc={t('settings.general.notifications.desc')} hidden={!sectionVisible('general', 'notifications')}>
                <Card>
                  <Row
                    label={t('settings.general.notify.browserLabel')}
                    desc={notifyStatusText.text}
                    hidden={!rowVisible('general', 'notifications', 'browser')}
                    control={
                      notifySupported && notifPermission !== 'granted' ? (
                        <button className="text-btn" type="button" onClick={requestNotify}>{notifyButtonLabel}</button>
                      ) : null
                    }
                  />
                  {NOTIFY_ROWS.map((row) => (
                    <Row
                      key={row.id}
                      label={t(`settings.general.notify.${row.key}.label`)}
                      desc={t(`settings.general.notify.${row.key}.desc`)}
                      hidden={!rowVisible('general', 'notifications', row.key)}
                      control={<Switch checked={notify[row.id]} onChange={(v) => setNotifyPref(row.id, v)} label={t(`settings.general.notify.${row.key}.label`)} />}
                    />
                  ))}
                </Card>
              </SetSection>
            </section>
          )}

          {/* ================= Profile ================= */}
          {displayPage === 'profile' && renderPageVisible('profile') && (
            <section className="settings-section-view active" data-settings-view="profile">
              <PageHead page="profile" />

              <SetSection title={t('settings.profile.account.title')} desc={t('settings.profile.account.desc')} hidden={!sectionVisible('profile', 'account')}>
                <Card>
                  <Row
                    label={t('settings.profile.status.label')}
                    desc={loginStatus.text}
                    hidden={!rowVisible('profile', 'account', 'status')}
                    control={signedIn ? <button className="text-btn ghost" type="button" onClick={performLogout}>{t('settings.profile.logout')}</button> : null}
                  />
                  {!signedIn && (
                    <div className="set-form" hidden={!rowVisible('profile', 'account', 'login')}>
                      <div className="set-form-row">
                        <input
                          className="set-input grow"
                          type="email"
                          value={loginEmail}
                          onChange={(e) => setLoginEmail(e.target.value)}
                          spellCheck={false}
                          autoComplete="username"
                          placeholder={t('settings.profile.login.email')}
                          aria-label={t('settings.profile.login.email')}
                        />
                        <input
                          className="set-input grow"
                          type="password"
                          value={loginPassword}
                          onChange={(e) => setLoginPassword(e.target.value)}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter') {
                              e.preventDefault()
                              void performLogin()
                            }
                          }}
                          autoComplete="current-password"
                          placeholder={t('settings.profile.login.password')}
                          aria-label={t('settings.profile.login.password')}
                        />
                        <button className="primary-btn" type="button" disabled={loginBusy} onClick={() => void performLogin()}>{t('settings.profile.login.submit')}</button>
                      </div>
                    </div>
                  )}
                </Card>
              </SetSection>

              <SetSection title={t('settings.profile.usage.title')} desc={t('settings.profile.usage.desc')} hidden={!sectionVisible('profile', 'usage')}>
                <Card>
                  <Row
                    label={t('settings.profile.usage.thisAccount.label')}
                    desc={t('settings.profile.usage.thisAccount.desc')}
                    hidden={!rowVisible('profile', 'usage', 'usage')}
                    control={<button className="text-btn" type="button" onClick={() => void loadUsage(account.token, base)}>{t('settings.profile.usage.refresh')}</button>}
                  />
                  <div id="usageBody" hidden={!rowVisible('profile', 'usage', 'usage')}>
                    {usage.status === 'signedout' && <div className="settings-note set-pad">{t('settings.profile.usage.signIn')}</div>}
                    {usage.status === 'loading' && <div className="settings-note set-pad">{t('settings.profile.usage.loading')}</div>}
                    {usage.status === 'expired' && <div className="settings-note err set-pad">{t('settings.profile.usage.sessionExpired', { error: usage.error || '' })}</div>}
                    {usage.status === 'error' && <div className="settings-note err set-pad">{t('settings.profile.usage.failed', { error: usage.error || '' })}</div>}
                    {usage.status === 'ready' && usage.data && (
                      <>
                        <div className="usage-grid">
                          {usageStat(formatCompactNumber(usage.data.tokens?.total), t('settings.profile.usage.totalTokens'))}
                          {usageStat('$' + (Number(usage.data.cost) || 0).toFixed(2), t('settings.profile.usage.estCost'))}
                          {usageStat(formatCompactNumber(usage.data.tokens?.input), t('settings.profile.usage.inputTokens'))}
                          {usageStat(formatCompactNumber(usage.data.tokens?.output), t('settings.profile.usage.outputTokens'))}
                        </div>
                        {(usage.data.models || []).map((m, i) => (
                          <div className="usage-row" key={(m.name || 'model') + i}>
                            <span className="name">{m.name || t('settings.profile.usage.modelFallback')}</span>
                            <span className="val">{formatCompactNumber(m.tokens)} · ${(Number(m.cost) || 0).toFixed(2)}</span>
                          </div>
                        ))}
                      </>
                    )}
                  </div>
                </Card>
              </SetSection>
            </section>
          )}

          {/* ================= Models ================= */}
          {displayPage === 'models' && renderPageVisible('models') && (
            <section className="settings-section-view active" data-settings-view="models">
              <PageHead page="models" />

              <SetSection title={t('settings.models.defaults.title')} desc={t('settings.models.defaults.desc')} hidden={!sectionVisible('models', 'defaults')}>
                <Card>
                  <Row
                    label={t('settings.models.agent.label')}
                    desc={t('settings.models.agent.desc')}
                    hidden={!rowVisible('models', 'defaults', 'agent')}
                    control={
                      <select className="set-select" value={currentAgent ? currentAgent.id : ''} onChange={(e) => changeAgent(e.target.value)} aria-label={t('settings.models.agent.aria')}>
                        {agents.length ? agents.map((a) => <option key={a.id} value={a.id}>{a.name || a.id}</option>) : <option value="">{t('settings.models.agent.placeholder')}</option>}
                      </select>
                    }
                  />
                  <Row
                    label={t('settings.models.model.label')}
                    desc={t('settings.models.model.desc')}
                    hidden={!rowVisible('models', 'defaults', 'model')}
                    control={
                      <select className="set-select" value={currentModels.some((m) => m.id === modelId) ? modelId : ''} onChange={(e) => changeModel(e.target.value)} aria-label={t('settings.models.model.aria')}>
                        {currentModels.length ? currentModels.map((m) => <option key={m.id} value={m.id}>{m.name || m.id}</option>) : <option value="">{t('settings.models.model.placeholder')}</option>}
                      </select>
                    }
                  />
                  <Row
                    label={t('settings.models.stream.label')}
                    desc={t('settings.models.stream.desc')}
                    hidden={!rowVisible('models', 'defaults', 'stream')}
                    control={<Switch checked={prefs.stream} onChange={(v) => setPref('stream', v)} label={t('settings.models.stream.label')} />}
                  />
                </Card>
              </SetSection>

              <SetSection title={t('settings.models.available.title')} desc={t('settings.models.available.desc')} hidden={!sectionVisible('models', 'catalog')}>
                <Card>
                  <div className="set-catalog" id="modelsCatalog" hidden={!rowVisible('models', 'catalog', 'catalog')}>
                    {catalogLoading && <div className="set-empty">{t('settings.models.loading')}</div>}
                    {!catalogLoading && !agents.length && <div className="set-empty">{t('settings.models.empty')}</div>}
                    {!catalogLoading && agents.flatMap((a) => {
                      const badge = String(a.name || a.id || '?').replace(/[^A-Za-z0-9]/g, '').slice(0, 2).toUpperCase() || 'AI'
                      const list = a.models || []
                      if (!list.length) {
                        return [
                          <div className="set-catalog-row" key={a.id + '-empty'}>
                            <span className="agent-badge">{badge}</span>
                            <span className="agent-name">{a.name || a.id}</span>
                            <span className="agent-meta">{t('settings.models.noModels')}</span>
                          </div>,
                        ]
                      }
                      return list.map((m) => (
                        <div className="set-catalog-row" key={a.id + '-' + m.id}>
                          <span className="agent-badge">{badge}</span>
                          <span className="agent-name">{m.name || m.id}</span>
                          <span className="agent-meta">
                            {(a.name || a.id) + (m.isDefault ? ' · ' + t('settings.models.defaultTag') : '')}
                          </span>
                        </div>
                      ))
                    })}
                  </div>
                </Card>
              </SetSection>
            </section>
          )}

          {/* ================= Review ================= */}
          {displayPage === 'review' && renderPageVisible('review') && (
            <section className="settings-section-view active" data-settings-view="review">
              <PageHead page="review" />

              <SetSection title={t('settings.review.defaults.title')} desc={t('settings.review.defaults.desc')} hidden={!sectionVisible('review', 'defaults')}>
                <Card>
                  <Row
                    label={t('settings.review.depth.label')}
                    desc={t('settings.review.depth.desc')}
                    hidden={!rowVisible('review', 'defaults', 'depth')}
                    control={
                      <select className="set-select" value={prefs.reviewDepth} onChange={(e) => setPref('reviewDepth', e.target.value as PrefState['reviewDepth'])} aria-label={t('settings.review.depth.aria')}>
                        <option value="quick">{t('settings.review.depth.quick')}</option>
                        <option value="standard">{t('settings.review.depth.standard')}</option>
                        <option value="thorough">{t('settings.review.depth.thorough')}</option>
                      </select>
                    }
                  />
                  <Row
                    label={t('settings.review.when.label')}
                    desc={t('settings.review.when.desc')}
                    hidden={!rowVisible('review', 'defaults', 'when')}
                    control={
                      <select className="set-select" value={prefs.reviewWhen} onChange={(e) => setPref('reviewWhen', e.target.value as PrefState['reviewWhen'])} aria-label={t('settings.review.when.aria')}>
                        <option value="turn">{t('settings.review.when.turn')}</option>
                        <option value="request">{t('settings.review.when.request')}</option>
                      </select>
                    }
                  />
                  <Row
                    label={t('settings.review.auto.label')}
                    desc={t('settings.review.auto.desc')}
                    hidden={!rowVisible('review', 'defaults', 'auto')}
                    control={<Switch checked={prefs.reviewAuto} onChange={(v) => setPref('reviewAuto', v)} label={t('settings.review.auto.label')} />}
                  />
                  <Row
                    label={t('settings.review.block.label')}
                    desc={t('settings.review.block.desc')}
                    hidden={!rowVisible('review', 'defaults', 'block')}
                    control={<Switch checked={prefs.reviewBlock} onChange={(v) => setPref('reviewBlock', v)} label={t('settings.review.block.label')} />}
                  />
                  <Row
                    label={t('settings.review.coverage.label')}
                    desc={t('settings.review.coverage.desc')}
                    hidden={!rowVisible('review', 'defaults', 'coverage')}
                    control={<Switch checked={prefs.reviewCoverage} onChange={(v) => setPref('reviewCoverage', v)} label={t('settings.review.coverage.label')} />}
                  />
                </Card>
              </SetSection>
            </section>
          )}

          {/* ================= Shortcuts ================= */}
          {displayPage === 'shortcuts' && renderPageVisible('shortcuts') && (
            <section className="settings-section-view active" data-settings-view="shortcuts">
              <PageHead page="shortcuts" />

              <SetSection title={t('settings.shortcuts.keyboard.title')} desc={t('settings.shortcuts.keyboard.desc')} hidden={!sectionVisible('shortcuts', 'keyboard')}>
                <Card>
                  <Row
                    label={t('settings.shortcuts.filter.label')}
                    desc={t('settings.shortcuts.filter.desc')}
                    hidden={!rowVisible('shortcuts', 'keyboard', 'filter')}
                    control={
                      <input
                        className="set-input"
                        type="search"
                        value={shortcutQuery}
                        onChange={(e) => setShortcutQuery(e.target.value)}
                        placeholder={t('settings.shortcuts.filter.placeholder')}
                        aria-label={t('settings.shortcuts.filter.aria')}
                        autoComplete="off"
                        spellCheck={false}
                      />
                    }
                  />
                  <div className="set-table-wrap" hidden={!rowVisible('shortcuts', 'keyboard', 'table')}>
                    <table className="set-table" aria-label={t('settings.shortcuts.table.aria')}>
                      <thead>
                        <tr>
                          <th scope="col">{t('settings.shortcuts.table.command')}</th>
                          <th scope="col">{t('settings.shortcuts.table.keybinding')}</th>
                          <th scope="col">{t('settings.shortcuts.table.when')}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {shortcutRows.map((row) => (
                          <tr key={row.id}>
                            <td>{t(`settings.shortcuts.rows.${row.id}.label`)}</td>
                            <td>
                              <span className="set-keys">
                                {row.keys.map((k, i) =>
                                  k === '–' ? (
                                    <span className="set-key-sep" key={i}>–</span>
                                  ) : (
                                    <span className="palette-key" key={i}>{k}</span>
                                  ),
                                )}
                              </span>
                            </td>
                            <td>{t(`settings.shortcuts.rows.${row.id}.when`)}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                    {shortcutRows.length === 0 && <div className="set-empty">{t('settings.shortcuts.empty')}</div>}
                  </div>
                </Card>
              </SetSection>
            </section>
          )}

          {/* ================= Integrations ================= */}
          {displayPage === 'integrations' && renderPageVisible('integrations') && (
            <section className="settings-section-view active" data-settings-view="integrations">
              <PageHead page="integrations" />

              <SetSection title={t('settings.integrations.server.title')} desc={t('settings.integrations.server.desc')} hidden={!sectionVisible('integrations', 'server')}>
                <Card>
                  <Row
                    label={t('settings.integrations.serverUrl.label')}
                    desc={t('settings.integrations.serverUrl.desc')}
                    stack
                    hidden={!rowVisible('integrations', 'server', 'serverUrl')}
                    control={
                      <>
                        <input
                          className="set-input grow"
                          type="url"
                          value={serverInput}
                          onChange={(e) => setServerInput(e.target.value)}
                          spellCheck={false}
                          autoComplete="off"
                          placeholder={t('settings.integrations.serverUrl.placeholder')}
                          aria-label={t('settings.integrations.serverUrl.aria')}
                        />
                        <button className="primary-btn" type="button" onClick={saveServer}>{t('settings.integrations.save')}</button>
                        <button className="text-btn ghost" type="button" onClick={resetServer}>{t('settings.integrations.reset')}</button>
                      </>
                    }
                  />
                </Card>
              </SetSection>

              <SetSection title={t('settings.integrations.encryption.title')} desc={t('settings.integrations.encryption.desc')} hidden={!sectionVisible('integrations', 'encryption')}>
                <Card>
                  <Row
                    label={t('settings.integrations.e2ee.label')}
                    desc={e2ee.status === 'idle' ? t('settings.integrations.e2ee.notTested') : e2ee.status === 'running' ? t('settings.integrations.e2ee.running') : e2ee.text}
                    hidden={!rowVisible('integrations', 'encryption', 'e2ee')}
                    control={<button className="text-btn" type="button" onClick={() => void testE2ee()}>{t('settings.integrations.e2ee.button')}</button>}
                  />
                </Card>
              </SetSection>

              <SetSection title={t('settings.integrations.updates.title')} desc={t('settings.integrations.updates.desc')} hidden={!sectionVisible('integrations', 'updates')}>
                <Card>
                  <Row
                    label={t('settings.integrations.update.label')}
                    desc={update.status === 'idle' ? t('settings.integrations.update.notChecked') : update.status === 'checking' ? t('settings.integrations.update.checking') : update.text}
                    hidden={!rowVisible('integrations', 'updates', 'update')}
                    control={<button className="text-btn" type="button" onClick={() => void checkForUpdates(true)}>{t('settings.integrations.update.checkNow')}</button>}
                  />
                </Card>
              </SetSection>
            </section>
          )}
        </div>
      </main>

      <div className={'toast' + (toast ? ' show' : '')} role="status" aria-live="polite">{toast}</div>
    </div>
  )
}
