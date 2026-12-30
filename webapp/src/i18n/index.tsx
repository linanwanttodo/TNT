import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import zhCN from './zh-CN'
import en from './en'

// 从简体中文字典推导出统一结构，新增语言时必须实现同样的 key 集合
type DictShape<T> = T extends string
  ? string
  : T extends readonly (infer U)[]
    ? DictShape<U>[]
    : { [K in keyof T]: DictShape<T[K]> }

export type Dictionary = DictShape<typeof zhCN>

// 每种语言的元数据：code 也用于 document.documentElement.lang 与 localStorage
export const LANGUAGES = [
  { code: 'zh-CN', label: '简体中文', dict: zhCN as Dictionary },
  { code: 'en', label: 'English', dict: en },
] as const

export type LanguageCode = (typeof LANGUAGES)[number]['code']

// 语言偏好持久化键（与桌面宿主 index.html 保持一致）
export const LANGUAGE_STORAGE_KEY = 'barezen.pref.language.v1'

function isLanguageCode(v: string | null): v is LanguageCode {
  return !!v && LANGUAGES.some((l) => l.code === v)
}

function readSavedLanguage(): LanguageCode {
  try {
    const saved = localStorage.getItem(LANGUAGE_STORAGE_KEY)
    if (isLanguageCode(saved)) return saved
  } catch {}
  return 'zh-CN'
}

// 按 "a.b.c" 路径在字典里查找；找不到时回退到简体中文，再回退到 key 本身
function lookup(dict: Dictionary, key: string): string | undefined {
  let cur: unknown = dict
  for (const part of key.split('.')) {
    if (cur && typeof cur === 'object' && part in (cur as Record<string, unknown>)) {
      cur = (cur as Record<string, unknown>)[part]
    } else {
      return undefined
    }
  }
  return typeof cur === 'string' ? cur : undefined
}

// 替换 {{name}} 形式的插值变量
function interpolate(template: string, vars?: Record<string, string | number>): string {
  if (!vars) return template
  return template.replace(/\{\{\s*(\w+)\s*\}\}/g, (m, name) => (name in vars ? String(vars[name]) : m))
}

export type Translate = (key: string, vars?: Record<string, string | number>) => string

type I18nContextValue = {
  lang: LanguageCode
  setLang: (lang: LanguageCode) => void
  t: Translate
  languages: typeof LANGUAGES
}

const I18nContext = createContext<I18nContextValue | null>(null)

export function I18nProvider({ children }: { children: ReactNode }) {
  const [lang, setLangState] = useState<LanguageCode>(() => readSavedLanguage())

  // 语言变化时同步 <html lang> 与本地存储
  useEffect(() => {
    document.documentElement.lang = lang
    try {
      localStorage.setItem(LANGUAGE_STORAGE_KEY, lang)
    } catch {}
  }, [lang])

  const setLang = useCallback((next: LanguageCode) => {
    if (isLanguageCode(next)) setLangState(next)
  }, [])

  const t = useCallback<Translate>(
    (key, vars) => {
      const current = LANGUAGES.find((l) => l.code === lang)?.dict
      const text = (current && lookup(current, key)) ?? lookup(zhCN as Dictionary, key) ?? key
      return interpolate(text, vars)
    },
    [lang],
  )

  const value = useMemo<I18nContextValue>(
    () => ({ lang, setLang, t, languages: LANGUAGES }),
    [lang, setLang, t],
  )

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

export function useI18n(): I18nContextValue {
  const ctx = useContext(I18nContext)
  if (!ctx) throw new Error('useI18n must be used inside I18nProvider')
  return ctx
}

// 供非组件代码（如事件回调）直接读取翻译，避免循环依赖
export function translateFor(lang: LanguageCode, key: string, vars?: Record<string, string | number>): string {
  const dict = LANGUAGES.find((l) => l.code === lang)?.dict ?? zhCN
  const text = lookup(dict as Dictionary, key) ?? lookup(zhCN as Dictionary, key) ?? key
  return interpolate(text, vars)
}
