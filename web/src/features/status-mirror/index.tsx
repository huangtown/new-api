import { Activity, CircleAlert, CircleOff, type LucideIcon } from 'lucide-react'
/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useEffect, useState, type FormEvent } from 'react'

import './status-mirror.css'

const POLL_INTERVAL_MS = 10_000
const DEFAULT_TITLE = '服务状态'
const STATUS_FAVICON =
  "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 32 32'%3E%3Crect width='32' height='32' rx='9' fill='%231eb58b'/%3E%3Cpath d='M6 17h5l3-8 5 15 3-7h4' fill='none' stroke='%23fff' stroke-width='2.4' stroke-linecap='round' stroke-linejoin='round'/%3E%3C/svg%3E"

type StatusLevel = 'idle' | 'moderate' | 'busy' | 'full' | 'unavailable'

type AccountState = 'available' | 'busy' | 'limited' | 'offline'

type UsageLimit = {
  used: number
  limit?: number | null
}

type LoadData = {
  accounts: {
    total: number
    available: number
    busy: number
    limited: number
    offline: number
  }
  concurrency: UsageLimit
  rpm: UsageLimit
  five_hour_quota?: {
    remaining_percent: number | null
    accounts: number
  }
  load_percent?: number | null
  recovers_in_seconds?: number | null
}

type StatusGroup = LoadData & {
  level: StatusLevel
  name: string
}

type StatusQuota = {
  kind?: string
  group?: string | null
  scope?: unknown
  remaining_percent: number | null
  resets_at?: number | null
}

type StatusAccount = {
  name: string
  groups: string[]
  state: AccountState
  recovers_in_seconds?: number | null
  quotas: StatusQuota[]
  quota_checked_at?: number | null
}

type StatusSnapshot = {
  title?: string
  expires_at?: number | null
  overall: LoadData
  groups: StatusGroup[]
  accounts?: StatusAccount[]
  updated_at: number
}

type StatusView =
  | { kind: 'loading' }
  | { kind: 'ready'; snapshot: StatusSnapshot; stale: boolean }
  | { kind: 'locked' }
  | { kind: 'closed'; reason: string }
  | { kind: 'failed' }

const accountStateConfig: Record<
  AccountState,
  { label: string; tone: 'success' | 'warning' | 'danger' | 'neutral' }
> = {
  available: { label: '可用', tone: 'success' },
  busy: { label: '满载', tone: 'warning' },
  limited: { label: '限流', tone: 'danger' },
  offline: { label: '离线', tone: 'neutral' },
}

const levelConfig: Record<
  StatusLevel,
  {
    label: string
    tone: 'success' | 'warning' | 'danger'
    summary: string
  }
> = {
  idle: { label: '空闲', tone: 'success', summary: '负载较低，可正常使用' },
  moderate: { label: '适中', tone: 'success', summary: '负载适中，可正常使用' },
  busy: {
    label: '繁忙',
    tone: 'warning',
    summary: '负载较高，请求可能变慢或被限流',
  },
  full: { label: '已满', tone: 'danger', summary: '当前容量已满，请稍后重试' },
  unavailable: { label: '不可用', tone: 'danger', summary: '暂时没有可用账号' },
}

function formatDuration(seconds: number, includeSecondPart = false) {
  const units = [
    [86_400, '天'],
    [3_600, '小时'],
    [60, '分钟'],
    [1, '秒'],
  ] as const
  const unitIndex = units.findIndex(([unit]) => seconds >= unit)
  const [unit, label] = units[Math.max(0, unitIndex)]
  const nextUnit = units[unitIndex + 1]
  const primary = `${Math.floor(seconds / unit)} ${label}`
  if (!nextUnit) return primary

  const secondary = Math.floor((seconds % unit) / nextUnit[0])
  return secondary || includeSecondPart
    ? `${primary} ${secondary} ${nextUnit[1]}`
    : primary
}

function formatResetNote(timestamp: number | null | undefined, now: number) {
  if (!Number.isFinite(timestamp)) return ''
  if ((timestamp as number) <= now) return '待刷新'
  return `${formatDuration(Math.max(1, Math.floor(((timestamp as number) - now) / 1_000)), true)}后重置`
}

function formatLimit(limit: UsageLimit) {
  if (limit.limit === 0) return '—'
  return `${limit.used} / ${limit.limit ?? '不限'}`
}

function limitPercent(limit: UsageLimit) {
  return limit.limit ? Math.min(100, (limit.used / limit.limit) * 100) : 0
}

function getScopeLabel(scope: unknown) {
  if (typeof scope === 'string') return scope.trim()
  if (!scope || typeof scope !== 'object') return ''
  const value = scope as Record<string, unknown>
  for (const key of ['display_name', 'id']) {
    if (typeof value[key] === 'string' && value[key].trim()) {
      return value[key].trim()
    }
  }
  for (const key of ['model', 'surface']) {
    const nested = getScopeLabel(value[key])
    if (nested) return nested
  }
  return ''
}

function quotaLabel(quota: StatusQuota) {
  const scope = getScopeLabel(quota.scope)
  if (scope) return `本周 ${scope}`
  const labels: Record<string, string> = {
    session: '5 小时',
    weekly_all: '本周',
    weekly_scoped: '本周',
    weekly_opus: '本周 Opus',
    weekly_sonnet: '本周 Sonnet',
  }
  return labels[quota.kind ?? ''] ?? quota.group ?? quota.kind ?? ''
}

function getOverallLevel(groups: StatusGroup[]) {
  const levels = groups.map((group) => group.level)
  const every = (...expected: StatusLevel[]) =>
    levels.length > 0 && levels.every((level) => expected.includes(level))
  const some = (expected: StatusLevel) =>
    levels.some((level) => level === expected)

  if (every('unavailable')) return levelConfig.unavailable
  if (every('full', 'unavailable')) return levelConfig.full
  if (some('full') || some('unavailable')) {
    return { tone: 'warning' as const, summary: '部分分组已满或不可用' }
  }
  if (every('busy')) return levelConfig.busy
  if (some('busy')) {
    return { tone: 'warning' as const, summary: '部分分组负载较高' }
  }
  if (some('moderate')) return levelConfig.moderate
  return levelConfig.idle
}

function useSystemTheme() {
  const [theme, setTheme] = useState<'light' | 'dark'>('light')

  useEffect(() => {
    const media = window.matchMedia('(prefers-color-scheme: dark)')
    const updateTheme = () => setTheme(media.matches ? 'dark' : 'light')
    updateTheme()
    media.addEventListener('change', updateTheme)
    return () => media.removeEventListener('change', updateTheme)
  }, [])

  return theme
}

function useStatusSnapshot(scope: string, accessVersion: number): StatusView {
  const [view, setView] = useState<StatusView>({ kind: 'loading' })

  useEffect(() => {
    let timer: number | undefined
    let controller: AbortController | undefined
    let disposed = false

    const schedule = () => {
      if (!document.hidden) {
        timer = window.setTimeout(fetchStatus, POLL_INTERVAL_MS)
      }
    }

    const fetchStatus = async () => {
      if (disposed) return
      if (timer !== undefined) window.clearTimeout(timer)
      controller?.abort()
      controller = new AbortController()

      try {
        const response = await fetch(
          `/api/public/status/${encodeURIComponent(scope)}`,
          {
            cache: 'no-store',
            signal: controller.signal,
          }
        )
        const isClosed = response.status === 404 || response.status === 410
        const payload = (await response.json().catch(() => null)) as
          | { code?: string; error?: string }
          | StatusSnapshot
          | null

        if (disposed || controller.signal.aborted) return
        if (
          response.status === 401 &&
          payload &&
          'code' in payload &&
          payload.code === 'STATUS_MIRROR_AUTH_REQUIRED'
        ) {
          setView({ kind: 'locked' })
          return
        }
        if (isClosed) {
          setView({
            kind: 'closed',
            reason:
              payload && 'error' in payload && payload.error
                ? payload.error
                : '分享链接无效',
          })
        } else if (!response.ok) {
          throw new Error(`HTTP ${response.status}`)
        } else {
          setView({
            kind: 'ready',
            snapshot: payload as StatusSnapshot,
            stale: false,
          })
        }
      } catch {
        if (disposed || controller.signal.aborted) return
        setView((current) =>
          current.kind === 'ready'
            ? { ...current, stale: true }
            : { kind: 'failed' }
        )
      }

      schedule()
    }

    const handleVisibilityChange = () => {
      if (document.hidden) {
        if (timer !== undefined) window.clearTimeout(timer)
        controller?.abort()
        return
      }
      void fetchStatus()
    }

    void fetchStatus()
    document.addEventListener('visibilitychange', handleVisibilityChange)
    return () => {
      disposed = true
      if (timer !== undefined) window.clearTimeout(timer)
      controller?.abort()
      document.removeEventListener('visibilitychange', handleVisibilityChange)
    }
  }, [accessVersion, scope])

  return view
}

function StatusBadge(props: {
  label: string
  tone: 'success' | 'warning' | 'danger' | 'neutral'
}) {
  return (
    <span className={`level ${props.tone}`}>
      <span className='level-dot' />
      {props.label}
    </span>
  )
}

function Meter(props: {
  label: string
  value: string
  percent: number
  tone?: 'series' | 'positive' | 'caution' | 'negative'
  note?: string
}) {
  return (
    <div className='meter'>
      <div className='meter-head'>
        <span>{props.label}</span>
        <strong>{props.value}</strong>
      </div>
      <div className='track' aria-hidden='true'>
        <span
          className={props.tone ?? 'series'}
          style={{ width: `${props.percent}%` }}
        />
      </div>
      {props.note && <p className='meter-note'>{props.note}</p>}
    </div>
  )
}

function UsageMeter(props: { label: string; value: UsageLimit }) {
  const percent = limitPercent(props.value)
  let tone: 'series' | 'caution' | 'negative' = 'series'
  if (percent >= 100) tone = 'negative'
  else if (percent >= 80) tone = 'caution'

  return (
    <Meter
      label={props.label}
      value={formatLimit(props.value)}
      percent={percent}
      tone={tone}
    />
  )
}

function QuotaMeter(props: {
  label: string
  percent: number | null
  note?: string
  missing?: string
}) {
  if (props.percent === null || props.percent === undefined) {
    return (
      <Meter
        label={props.label}
        value={props.missing ?? '暂无数据'}
        percent={0}
        note={props.note}
      />
    )
  }

  let tone: 'positive' | 'caution' | 'negative' = 'positive'
  if (props.percent <= 10) tone = 'negative'
  else if (props.percent <= 30) tone = 'caution'

  return (
    <Meter
      label={props.label}
      value={`${props.percent}%`}
      percent={props.percent}
      tone={tone}
      note={props.note}
    />
  )
}

function AvailabilityMeter(props: { load: LoadData }) {
  const states = (['available', 'busy', 'limited', 'offline'] as const)
    .map((id) => ({
      id,
      ...accountStateConfig[id],
      count: props.load.accounts[id],
    }))
    .filter((state) => state.count > 0)

  return (
    <div className='meter'>
      <div className='meter-head'>
        <span>可用账号</span>
        <strong>
          {props.load.accounts.available} / {props.load.accounts.total}
        </strong>
      </div>
      <div className='track segments' aria-hidden='true'>
        {states.map((state) => (
          <span
            className={state.id}
            key={state.id}
            style={{ flexGrow: state.count }}
          />
        ))}
      </div>
      <ul className='legend'>
        {states.map((state) => (
          <li key={state.id}>
            <span className={`swatch ${state.id}`} />
            {state.label} {state.count}
          </li>
        ))}
      </ul>
    </div>
  )
}

function RecoveryNote(props: { load: LoadData }) {
  if (
    props.load.recovers_in_seconds === null ||
    props.load.recovers_in_seconds === undefined
  ) {
    return null
  }
  return (
    <p className='recovery'>
      预计 {formatDuration(Math.max(1, props.load.recovers_in_seconds))}后恢复
    </p>
  )
}

function GroupCard(props: { group: StatusGroup }) {
  const config = levelConfig[props.group.level] ?? levelConfig.unavailable
  return (
    <section className='card'>
      <header>
        <h2>{props.group.name}</h2>
        <StatusBadge label={config.label} tone={config.tone} />
      </header>
      <div className='load'>
        <strong>
          {props.group.load_percent === null ||
          props.group.load_percent === undefined
            ? '—'
            : `${props.group.load_percent}%`}
        </strong>
        <span>当前负载</span>
        <RecoveryNote load={props.group} />
      </div>
      <AvailabilityMeter load={props.group} />
      <UsageMeter label='并发请求' value={props.group.concurrency} />
      <UsageMeter label='每分钟请求' value={props.group.rpm} />
      <QuotaMeter
        label='5 小时额度剩余'
        percent={props.group.five_hour_quota?.remaining_percent ?? null}
      />
    </section>
  )
}

function AccountQuota(props: { quota: StatusQuota; now: number }) {
  const missing = props.quota.remaining_percent === null
  return (
    <QuotaMeter
      label={quotaLabel(props.quota)}
      percent={props.quota.remaining_percent}
      missing='待更新'
      note={
        missing ? '已重置' : formatResetNote(props.quota.resets_at, props.now)
      }
    />
  )
}

function AccountRow(props: {
  account: StatusAccount
  showGroups: boolean
  now: number
}) {
  const state =
    accountStateConfig[props.account.state] ?? accountStateConfig.offline
  const notes = [
    props.showGroups && props.account.groups.join('、'),
    props.account.recovers_in_seconds !== null &&
      props.account.recovers_in_seconds !== undefined &&
      `预计 ${formatDuration(Math.max(1, props.account.recovers_in_seconds))}后恢复`,
    props.account.quota_checked_at !== null &&
      props.account.quota_checked_at !== undefined &&
      props.account.quotas.some((quota) => quota.kind !== 'session') &&
      `周额度查询于 ${formatDuration(
        Math.max(
          1,
          Math.floor((props.now - props.account.quota_checked_at) / 1_000)
        )
      )}前`,
  ].filter((note): note is string => Boolean(note))

  return (
    <li>
      <div className='account-identity'>
        <div>
          <strong>{props.account.name}</strong>
          <StatusBadge label={state.label} tone={state.tone} />
        </div>
        {notes.map((note) => (
          <p key={note}>{note}</p>
        ))}
      </div>
      {props.account.quotas.length > 0 ? (
        <div className='account-quotas'>
          {props.account.quotas.map((quota) => (
            <AccountQuota
              key={`${quota.kind ?? 'quota'}-${quota.group ?? ''}-${getScopeLabel(quota.scope)}`}
              quota={quota}
              now={props.now}
            />
          ))}
        </div>
      ) : (
        <p className='account-empty'>暂无额度数据</p>
      )}
    </li>
  )
}

function AccountList(props: { snapshot: StatusSnapshot }) {
  if (!props.snapshot.accounts?.length) return null
  return (
    <section className='card account-list'>
      <header>
        <h2>账号剩余额度</h2>
        <span>{props.snapshot.accounts.length} 个账号</span>
      </header>
      <ul>
        {props.snapshot.accounts.map((account) => (
          <AccountRow
            key={account.name}
            account={account}
            showGroups={props.snapshot.groups.length > 1}
            now={props.snapshot.updated_at}
          />
        ))}
      </ul>
    </section>
  )
}

function OverallCard(props: { snapshot: StatusSnapshot; stale: boolean }) {
  const state = props.stale
    ? { tone: 'warning' as const, summary: '暂时无法获取最新状态' }
    : getOverallLevel(props.snapshot.groups)
  const metrics = [
    [
      '当前负载',
      props.snapshot.overall.load_percent === null ||
      props.snapshot.overall.load_percent === undefined
        ? '—'
        : `${props.snapshot.overall.load_percent}%`,
    ],
    [
      '可用账号',
      `${props.snapshot.overall.accounts.available} / ${props.snapshot.overall.accounts.total}`,
    ],
    ['并发请求', formatLimit(props.snapshot.overall.concurrency)],
    ['每分钟请求', formatLimit(props.snapshot.overall.rpm)],
  ] as const

  return (
    <section className='card overall' aria-label='整体状态'>
      <div className={`overall-state ${state.tone}`}>
        <Activity size={20} aria-hidden='true' />
        <strong>{state.summary}</strong>
        {!props.stale && <RecoveryNote load={props.snapshot.overall} />}
      </div>
      {props.snapshot.groups.length > 1 && (
        <dl>
          {metrics.map(([label, value]) => (
            <div key={label}>
              <dt>{label}</dt>
              <dd>{value}</dd>
            </div>
          ))}
        </dl>
      )}
    </section>
  )
}

function MessageCard(props: {
  icon: LucideIcon
  title: string
  detail: string
}) {
  const Icon = props.icon
  return (
    <div className='card message' role='status'>
      <Icon size={26} aria-hidden='true' />
      <strong>{props.title}</strong>
      <p>{props.detail}</p>
    </div>
  )
}

function StatusAccessForm(props: { scope: string; onAuthorized: () => void }) {
  const [key, setKey] = useState('')
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!key.trim() || submitting) return

    setSubmitting(true)
    setError('')
    try {
      const response = await fetch('/api/public/status/access', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'same-origin',
        body: JSON.stringify({ scope: props.scope, key }),
      })
      if (!response.ok) {
        setError(
          response.status === 503 ? '服务器尚未配置管理密钥' : '管理密钥不正确'
        )
        return
      }
      setKey('')
      props.onAuthorized()
    } catch {
      setError('暂时无法验证管理密钥')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className='card message status-access-card' role='status'>
      <strong>请输入管理密钥</strong>
      <p>验证通过后才能查看服务状态。</p>
      <form className='status-access-form' onSubmit={submit}>
        <label htmlFor='status-management-key'>管理密钥</label>
        <input
          id='status-management-key'
          type='password'
          value={key}
          onChange={(event) => setKey(event.target.value)}
          autoComplete='current-password'
          disabled={submitting}
        />
        <button type='submit' disabled={!key.trim() || submitting}>
          {submitting ? '验证中…' : '进入状态页'}
        </button>
      </form>
      {error && <p className='status-access-error'>{error}</p>}
    </div>
  )
}

function formatLongDate(timestamp: number) {
  return new Date(timestamp).toLocaleString('zh-CN', {
    hour12: false,
    dateStyle: 'long',
    timeStyle: 'short',
  })
}

function formatTime(timestamp: number) {
  return new Date(timestamp).toLocaleTimeString('zh-CN', {
    hour12: false,
  })
}

function StatusContent(props: {
  view: StatusView
  scope: string
  onAuthorized: () => void
}) {
  const snapshot = props.view.kind === 'ready' ? props.view.snapshot : undefined
  const stale = props.view.kind === 'ready' && props.view.stale

  return (
    <>
      <header className='status-head'>
        <h1>{snapshot?.title || DEFAULT_TITLE}</h1>
        {snapshot && (
          <p className={stale ? 'stale' : ''} role='status'>
            {stale
              ? `更新失败，显示的是 ${formatTime(snapshot.updated_at)} 的数据`
              : `更新于 ${formatTime(snapshot.updated_at)}，每 10 秒刷新`}
          </p>
        )}
      </header>

      {props.view.kind === 'loading' && (
        <div className='card message' role='status'>
          <p>正在读取状态…</p>
        </div>
      )}
      {props.view.kind === 'locked' && (
        <StatusAccessForm
          scope={props.scope}
          onAuthorized={props.onAuthorized}
        />
      )}
      {props.view.kind === 'closed' && (
        <MessageCard
          icon={CircleOff}
          title={props.view.reason}
          detail='请联系分享者获取新的链接。'
        />
      )}
      {props.view.kind === 'failed' && (
        <MessageCard
          icon={CircleAlert}
          title='暂时无法读取状态'
          detail='页面每 10 秒自动重试一次。'
        />
      )}
      {snapshot && snapshot.groups.length === 0 && (
        <MessageCard
          icon={CircleOff}
          title='暂无可查看的分组'
          detail='请联系分享者。'
        />
      )}
      {snapshot && snapshot.groups.length > 0 && (
        <>
          <OverallCard snapshot={snapshot} stale={stale} />
          <div className='group-grid'>
            {snapshot.groups.map((group) => (
              <GroupCard key={group.name} group={group} />
            ))}
          </div>
          <AccountList snapshot={snapshot} />
          <footer>
            <p>
              当前负载取并发和每分钟请求中占用较高的一项，只计算此刻能接收请求的账号。
              5 小时额度为已有读数账号的平均值。
            </p>
            {!!snapshot.accounts?.length && (
              <p>账号的 5 小时额度随请求更新，周额度为最近一次查询的结果。</p>
            )}
            {snapshot.expires_at !== null &&
              snapshot.expires_at !== undefined && (
                <p>此链接有效期至 {formatLongDate(snapshot.expires_at)}。</p>
              )}
          </footer>
        </>
      )}
    </>
  )
}

export function StatusMirrorPage(props: { token: string }) {
  const [accessVersion, setAccessVersion] = useState(0)
  const view = useStatusSnapshot(props.token, accessVersion)
  const theme = useSystemTheme()

  useEffect(() => {
    document.title =
      view.kind === 'ready'
        ? view.snapshot.title || DEFAULT_TITLE
        : DEFAULT_TITLE
  }, [view])

  useEffect(() => {
    const favicon = document.querySelector<HTMLLinkElement>("link[rel='icon']")
    const themeColor = document.querySelector<HTMLMetaElement>(
      "meta[name='theme-color']"
    )
    const previousFavicon = favicon?.getAttribute('href')
    const previousThemeColor = themeColor?.getAttribute('content')

    favicon?.setAttribute('href', STATUS_FAVICON)
    themeColor?.setAttribute(
      'content',
      theme === 'dark' ? '#10121a' : '#f6f7fb'
    )

    return () => {
      if (favicon && previousFavicon !== null) {
        favicon.setAttribute('href', previousFavicon)
      }
      if (themeColor && previousThemeColor !== null) {
        themeColor.setAttribute('content', previousThemeColor)
      }
    }
  }, [theme])

  return (
    <main className='status-mirror-page' data-theme={theme}>
      <StatusContent
        view={view}
        scope={props.token}
        onAuthorized={() => setAccessVersion((current) => current + 1)}
      />
    </main>
  )
}
