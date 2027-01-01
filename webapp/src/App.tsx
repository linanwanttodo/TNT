import { useCallback, useEffect, useMemo, useRef, useState, type ReactElement } from 'react'
import { useI18n } from './i18n'
import { applyThemePref, readThemePref, resolveTheme, THEME_EVENT, type ResolvedTheme } from './theme'
import SettingsView from './settings/SettingsView'

type View = 'landing' | 'login' | 'register' | 'dashboard' | 'settings'
type User = { email: string; name: string; plan: string }
type Usage = {
  tokens: { total: number; input: number; output: number; cacheRead: number }
  cost: number
  days: { label: string; tokens: number; cost: number }[]
  models: { name: string; tokens: number; cost: number }[]
}

function getToken() { return localStorage.getItem('acplink_token') || '' }
function setToken(t: string) { localStorage.setItem('acplink_token', t) }
function clearToken() { localStorage.removeItem('acplink_token') }

async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(getToken() ? { Authorization: 'Bearer ' + getToken() } : {}),
      ...(init?.headers || {}),
    },
  })
  if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || 'request failed')
  return res.json()
}

const fmt = (n: number) => n.toLocaleString('en-US')

const Icon = ({ name, size = 22 }: { name: string; size?: number }) => {
  const paths: Record<string, ReactElement> = {
    sync: <><path d="M4 12a8 8 0 0 1 13.7-5.7L20 8" /><path d="M20 4v4h-4" /><path d="M20 12a8 8 0 0 1-13.7 5.7L4 16" /><path d="M4 20v-4h4" /></>,
    layers: <><path d="M12 3 3 8l9 5 9-5-9-5Z" /><path d="m3 13 9 5 9-5" /></>,
    review: <><circle cx="6" cy="6" r="2.5" /><circle cx="6" cy="18" r="2.5" /><circle cx="18" cy="12" r="2.5" /><path d="M6 8.5v7M8.5 18h4.5a5 13 0 0 0 2.8-5.8" /></>,
    chart: <><path d="M4 20V10M10 20V4M16 20v-7M22 20H2" /></>,
    desktop: <><rect x="3" y="4" width="18" height="12" rx="2" /><path d="M8 20h8M12 16v4" /></>,
    phone: <><rect x="7" y="2.5" width="10" height="19" rx="2.5" /><path d="M11 18.5h2" /></>,
    arrow: <><path d="M5 12h14M13 6l6 6-6 6" /></>,
    check: <><path d="m4 12.5 5 5L20 6.5" /></>,
    gear: <><circle cx="12" cy="12" r="3" /><path d="M19.4 15a1.7 1.7 0 0 0 .34 1.87l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.7 1.7 0 0 0-1.87-.34 1.7 1.7 0 0 0-1.03 1.56V21a2 2 0 1 1-4 0v-.09A1.7 1.7 0 0 0 8.9 19.3a1.7 1.7 0 0 0-1.87.34l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.7 1.7 0 0 0 .34-1.87 1.7 1.7 0 0 0-1.56-1.03H3a2 2 0 1 1 0-4h.09A1.7 1.7 0 0 0 4.7 8.9a1.7 1.7 0 0 0-.34-1.87l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.7 1.7 0 0 0 1.87.34h.09A1.7 1.7 0 0 0 10.18 3V3a2 2 0 1 1 4 0v.09a1.7 1.7 0 0 0 1.03 1.56 1.7 1.7 0 0 0 1.87-.34l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.7 1.7 0 0 0-.34 1.87v.09a1.7 1.7 0 0 0 1.56 1.03H21a2 2 0 1 1 0 4h-.09a1.7 1.7 0 0 0-1.56 1.03Z" /></>,
  }
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {paths[name] ?? null}
    </svg>
  )
}

function Dots() {
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    const canvas = ref.current!
    const ctx = canvas.getContext('2d')!
    let raf = 0, t = 0
    const resize = () => {
      const dpr = Math.min(window.devicePixelRatio || 1, 2)
      canvas.width = window.innerWidth * dpr
      canvas.height = window.innerHeight * dpr
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    }
    resize()
    window.addEventListener('resize', resize)
    const draw = () => {
      const w = window.innerWidth, h = window.innerHeight
      ctx.clearRect(0, 0, w, h)
      const gap = 48
      for (let x = gap / 2; x < w; x += gap) {
        for (let y = gap / 2; y < h; y += gap) {
          const d = Math.hypot(x - w * 0.5, y - h * 0.35) / Math.max(w, h)
          const alpha = Math.max(0, 0.16 - d * 0.28) + (Math.sin(x * 0.01 + y * 0.01 + t) * 0.5 + 0.5) * 0.03
          ctx.fillStyle = `rgba(0,0,0,${alpha})`
          ctx.beginPath()
          ctx.arc(x, y, 1, 0, Math.PI * 2)
          ctx.fill()
        }
      }
      t += 0.01
      raf = requestAnimationFrame(draw)
    }
    draw()
    return () => { cancelAnimationFrame(raf); window.removeEventListener('resize', resize) }
  }, [])
  return <canvas ref={ref} className="dots" aria-hidden="true" />
}

function Nav({ go, user, onLogout, theme, onToggleTheme, onOpenSettings }: { go: (v: View) => void; user: User | null; onLogout: () => void; theme: ResolvedTheme; onToggleTheme: () => void; onOpenSettings: () => void }) {
  const { t } = useI18n()
  return (
    <header className="nav">
      <div className="nav-inner">
        <a className="brand" onClick={() => go('landing')}>
          <img className="brand-mark mark-light" src={`${import.meta.env.BASE_URL}site/tnt-mark-light.svg`} alt="" />
          <img className="brand-mark mark-dark" src={`${import.meta.env.BASE_URL}site/tnt-mark-dark.svg`} alt="" />
          {t('app.brand')}
        </a>
        <nav className="nav-links">
          <a onClick={() => go('landing')}>{t('app.navOverview')}</a>
          <a href="#features">{t('app.navFeatures')}</a>
          <a href="#download">{t('app.navDownload')}</a>
        </nav>
        <div className="nav-actions">
          <button className="link icon-link" onClick={onOpenSettings} aria-label={t('app.navSettings')} title={t('app.navSettings')}>
            <Icon name="gear" size={16} />
            <span>{t('app.navSettings')}</span>
          </button>
          <button className="link" onClick={onToggleTheme}>{theme === 'dark' ? t('app.light') : t('app.dark')}</button>
          {user ? (
            <>
              <button className="link" onClick={() => go('dashboard')}>{user.name}</button>
              <button className="pill" onClick={onLogout}>{t('app.logout')}</button>
            </>
          ) : (
            <>
              <button className="link" onClick={() => go('login')}>{t('app.login')}</button>
              <button className="pill" onClick={() => go('register')}>{t('app.start')}</button>
            </>
          )}
        </div>
      </div>
    </header>
  )
}

function Hero({ go }: { go: (v: View) => void }) {
  const { t } = useI18n()
  const sideItems = [t('app.hero.sideItem1'), t('app.hero.sideItem2'), t('app.hero.sideItem3'), t('app.hero.sideItem4')]
  return (
    <section className="hero">
      <p className="eyebrow">{t('app.hero.eyebrow')}</p>
      <h1>{t('app.hero.titleLine1')}<br />{t('app.hero.titleLine2')}</h1>
      <p className="lede">{t('app.hero.lede')}</p>
      <div className="cta-row">
        <button className="pill dark" onClick={() => go('register')}>{t('app.hero.ctaStart')} <Icon name="arrow" size={15} /></button>
        <a className="pill light" href="#download">{t('app.hero.ctaDownload')}</a>
      </div>
      <div className="showcase">
        <div className="showcase-side">
          <div className="side-label">{t('app.hero.sideLabel')}</div>
          {sideItems.map((s, i) => (
            <div key={s} className={'side-item' + (i === 0 ? ' active' : '')}>
              <span className="status-dot" />
              <span>{s}</span>
            </div>
          ))}
        </div>
        <div className="showcase-main">
          <div className="showcase-head">
            <span className="showcase-title">{t('app.hero.showcaseTitle')}</span>
            <span className="tag">{t('app.hero.showcaseTag')}</span>
          </div>
          <div className="bubble user">{t('app.hero.bubbleUser')}</div>
          <div className="bubble agent">
            <div className="agent-line">
              <span className="tool-chip">{t('app.hero.bubbleAgentLine1')}</span>
              <span className="tool-chip">{t('app.hero.bubbleAgentLine2')}</span>
            </div>
            <p>{t('app.hero.bubbleAgentBody')}</p>
            <div className="change-row"><span>PaymentService.kt</span><span><b className="add">+21</b> <b className="del">−1</b></span></div>
          </div>
          <div className="showcase-composer">
            <span className="plus">+</span>
            <span className="ph">{t('app.hero.composerPlaceholder')}</span>
            <span className="chip">{t('app.hero.composerChip')}</span>
            <span className="send"><Icon name="arrow" size={14} /></span>
          </div>
        </div>
      </div>
    </section>
  )
}

const FEATURE_ICONS = ['sync', 'layers', 'review', 'chart', 'desktop', 'phone']

function Features() {
  const { t } = useI18n()
  return (
    <section id="features" className="section">
      <h2>{t('app.features.title')}</h2>
      <p className="section-sub">{t('app.features.sub')}</p>
      <div className="feature-grid">
        {FEATURE_ICONS.map((icon, i) => (
          <div key={icon} className="feature-card">
            <div className="feature-icon"><Icon name={icon} /></div>
            <h3>{t(`app.features.f${i + 1}Title`)}</h3>
            <p>{t(`app.features.f${i + 1}Text`)}</p>
          </div>
        ))}
      </div>
    </section>
  )
}

function Download() {
  const { t } = useI18n()
  return (
    <section id="download" className="section download">
      <h2>{t('app.download.title')}</h2>
      <p className="section-sub">{t('app.download.sub')}</p>
      <div className="download-grid">
        <div className="dl-card">
          <div className="dl-name">Linux</div>
          <div className="dl-sub">Debian / Ubuntu · amd64</div>
          <a className="pill light" href="/downloads/tnt-linux-amd64.deb">{t('app.download.deb')}</a>
        </div>
        <div className="dl-card">
          <div className="dl-name">Android</div>
          <div className="dl-sub">Android 12+ · arm64</div>
          <a className="pill light" href="/downloads/tnt-android.apk">{t('app.download.apk')}</a>
        </div>
        <div className="dl-card muted">
          <div className="dl-name">macOS</div>
          <div className="dl-sub">{t('app.download.macSub')}</div>
          <span className="pill light disabled">{t('app.download.soon')}</span>
        </div>
      </div>
    </section>
  )
}

function Landing({ go }: { go: (v: View) => void }) {
  const { t } = useI18n()
  return (
    <main>
      <Hero go={go} />
      <Features />
      <Download />
      <footer className="footer">
        <span>{t('app.footer.copyright')}</span>
        <span>{t('app.footer.stack')}</span>
      </footer>
    </main>
  )
}

function AuthForm({ mode, onDone, go }: { mode: 'login' | 'register'; onDone: (u: User) => void; go: (v: View) => void }) {
  const { t } = useI18n()
  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    setLoading(true)
    try {
      const res = await api<{ token: string; user: User }>('/api/auth/' + mode, {
        method: 'POST',
        body: JSON.stringify({ email, password, name }),
      })
      setToken(res.token)
      onDone(res.user)
    } catch (err) {
      setError(err instanceof Error ? err.message : t('app.auth.failed'))
    } finally {
      setLoading(false)
    }
  }
  return (
    <div className="auth-wrap">
      <form className="auth-card" onSubmit={submit}>
        <h2>{mode === 'login' ? t('app.auth.loginTitle') : t('app.auth.registerTitle')}</h2>
        <p className="auth-sub">{mode === 'login' ? t('app.auth.loginSub') : t('app.auth.registerSub')}</p>
        {mode === 'register' && (
          <label>{t('app.auth.name')}
            <input value={name} onChange={(e) => setName(e.target.value)} placeholder={t('app.auth.namePlaceholder')} required />
          </label>
        )}
        <label>{t('app.auth.email')}
          <input type="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="you@example.com" required />
        </label>
        <label>{t('app.auth.password')}
          <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} placeholder={t('app.auth.passwordPlaceholder')} minLength={6} required />
        </label>
        {error && <div className="auth-error">{error}</div>}
        <button className="pill dark full" disabled={loading}>{loading ? t('app.auth.wait') : mode === 'login' ? t('app.auth.submitLogin') : t('app.auth.submitRegister')}</button>
        <div className="auth-switch">
          {mode === 'login' ? <>{t('app.auth.noAccount')}<a onClick={() => go('register')}>{t('app.auth.registerNow')}</a></> : <>{t('app.auth.hasAccount')}<a onClick={() => go('login')}>{t('app.auth.goLogin')}</a></>}
        </div>
      </form>
    </div>
  )
}

function Dashboard({ user, onLogout }: { user: User; onLogout: () => void }) {
  const { t } = useI18n()
  const [usage, setUsage] = useState<Usage | null>(null)
  const [error, setError] = useState('')
  useEffect(() => { api<Usage>('/api/usage').then(setUsage).catch((e) => setError(e.message)) }, [])
  const maxDay = useMemo(() => Math.max(1, ...(usage?.days || []).map((d) => d.tokens)), [usage])
  const maxModel = useMemo(() => Math.max(1, ...(usage?.models || []).map((m) => m.tokens)), [usage])
  const hit = usage ? Math.round((usage.tokens.cacheRead / Math.max(1, usage.tokens.input)) * 100) : 0
  return (
    <main className="dash">
      <div className="dash-head">
        <div>
          <h1>{user.name}</h1>
          <p className="dash-sub">{user.email} · {t('app.dash.plan', { plan: user.plan })}</p>
        </div>
        <button className="pill light" onClick={onLogout}>{t('app.logoutFull')}</button>
      </div>
      {error && <div className="auth-error">{error}</div>}
      {!usage ? (
        <div className="loading">{t('app.dash.loading')}</div>
      ) : (
        <>
          <div className="stat-grid">
            <div className="stat-card"><div className="stat-label">{t('app.dash.totalTokens')}</div><div className="stat-value">{fmt(usage.tokens.total)}</div></div>
            <div className="stat-card"><div className="stat-label">{t('app.dash.input')}</div><div className="stat-value">{fmt(usage.tokens.input)}</div></div>
            <div className="stat-card"><div className="stat-label">{t('app.dash.output')}</div><div className="stat-value">{fmt(usage.tokens.output)}</div></div>
            <div className="stat-card"><div className="stat-label">{t('app.dash.totalCost')}</div><div className="stat-value">${usage.cost.toFixed(2)}</div></div>
          </div>
          <div className="dash-panels">
            <div className="panel-card">
              <h3>{t('app.dash.recentUsage')}</h3>
              <div className="bar-chart">
                {usage.days.map((d) => (
                  <div key={d.label} className="bar-col">
                    <div className="bar-tip">{fmt(d.tokens)} · ${d.cost.toFixed(2)}</div>
                    <div className="bar" style={{ height: `${Math.max(4, (d.tokens / maxDay) * 100)}%` }} />
                    <span className="bar-label">{d.label}</span>
                  </div>
                ))}
              </div>
            </div>
            <div className="panel-card">
              <h3>{t('app.dash.byModel')}</h3>
              <div className="model-list">
                {usage.models.map((m) => (
                  <div key={m.name} className="model-row">
                    <div className="model-head"><span>{m.name}</span><span>{fmt(m.tokens)} · ${m.cost.toFixed(2)}</span></div>
                    <div className="usage-bar"><i style={{ width: `${(m.tokens / maxModel) * 100}%` }} /></div>
                  </div>
                ))}
              </div>
            </div>
          </div>
          <div className="panel-card">
            <h3>{t('app.dash.cache')}</h3>
            <div className="eff-grid">
              <div><div className="stat-label">{t('app.dash.cacheRead')}</div><div className="eff-val">{fmt(usage.tokens.cacheRead)}</div></div>
              <div><div className="stat-label">{t('app.dash.cacheHit')}</div><div className="eff-val">{hit}%</div></div>
              <div><div className="stat-label">{t('app.dash.avgPerMillion')}</div><div className="eff-val">${((usage.cost / Math.max(1, usage.tokens.total)) * 1_000_000).toFixed(2)}</div></div>
            </div>
          </div>
        </>
      )}
    </main>
  )
}

export default function App() {
  const [view, setView] = useState<View>('landing')
  const [user, setUser] = useState<User | null>(null)
  const [theme, setTheme] = useState<ResolvedTheme>(() => resolveTheme(readThemePref()))

  // 与设置页共享主题偏好：监听自定义事件与系统配色变化
  useEffect(() => {
    const syncFromStorage = () => setTheme(resolveTheme(readThemePref()))
    applyThemePref(readThemePref())
    window.addEventListener(THEME_EVENT, syncFromStorage)
    const mq = window.matchMedia ? window.matchMedia('(prefers-color-scheme: light)') : null
    const onSystemChange = () => {
      if (readThemePref() === 'system') applyThemePref('system')
    }
    mq?.addEventListener?.('change', onSystemChange)
    return () => {
      window.removeEventListener(THEME_EVENT, syncFromStorage)
      mq?.removeEventListener?.('change', onSystemChange)
    }
  }, [])

  useEffect(() => {
    const h = window.location.hash.replace('#', '')
    if (h === 'login' || h === 'register' || h === 'dashboard' || h === 'settings') setView(h as View)
    if (getToken()) {
      api<{ user: User }>('/api/me').then((r) => { setUser(r.user); if (h === 'dashboard' || h === 'login' || h === 'register') setView('dashboard') }).catch(() => clearToken())
    }
  }, [])

  const go = useCallback((v: View) => {
    if (v === 'dashboard' && !user) v = 'login'
    setView(v)
    history.replaceState(null, '', v === 'landing' ? '/app/' : '#' + v)
    window.scrollTo({ top: 0, behavior: 'smooth' })
  }, [user])
  const onAuth = (u: User) => { setUser(u); go('dashboard') }
  const onLogout = () => { clearToken(); setUser(null); go('landing') }
  const toggleTheme = () => { applyThemePref(theme === 'dark' ? 'light' : 'dark') }
  const openSettings = useCallback(() => go('settings'), [go])
  const closeSettings = useCallback(() => go('landing'), [go])

  // 全屏设置视图独占整个视口，不显示落地页导航与背景点阵
  if (view === 'settings') {
    return <SettingsView onClose={closeSettings} />
  }

  return (
    <div className="app">
      <Dots />
      <Nav go={go} user={user} onLogout={onLogout} theme={theme} onToggleTheme={toggleTheme} onOpenSettings={openSettings} />
      <div key={view} className="view-enter">
        {view === 'landing' && <Landing go={go} />}
        {(view === 'login' || view === 'register') && <AuthForm mode={view} onDone={onAuth} go={go} />}
        {view === 'dashboard' && user && <Dashboard user={user} onLogout={onLogout} />}
      </div>
    </div>
  )
}
