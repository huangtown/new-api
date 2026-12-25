import { useTranslation } from 'react-i18next'

import { StatusBadge, type StatusVariant } from '@/components/status-badge'

import type { PerformanceHealthStatus } from './performance-health-level'

const STATUS_LABELS = {
  healthy: 'Healthy',
  good: 'Good',
  alert: 'Alert',
} as const

const STATUS_VARIANTS: Record<
  Exclude<PerformanceHealthStatus, 'unknown'>,
  StatusVariant
> = {
  healthy: 'success',
  good: 'warning',
  alert: 'danger',
}

export function PerformanceHealthIndicator(props: {
  status: PerformanceHealthStatus
  value: string
}) {
  const { t } = useTranslation()
  if (props.status === 'unknown') {
    return <span className='text-muted-foreground'>{props.value}</span>
  }

  const label = t(STATUS_LABELS[props.status])
  return (
    <StatusBadge
      aria-label={`${label}: ${props.value}`}
      copyable={false}
      showDot
      title={label}
      type='text'
      variant={STATUS_VARIANTS[props.status]}
    >
      {props.value}
    </StatusBadge>
  )
}

export function PerformanceHealthLegend() {
  const { t } = useTranslation()

  return (
    <div
      aria-label={t('Performance health levels')}
      className='flex flex-wrap items-center gap-x-3 gap-y-1.5 text-xs'
      role='group'
    >
      {(['healthy', 'good', 'alert'] as const).map((status) => (
        <StatusBadge
          key={status}
          copyable={false}
          label={t(STATUS_LABELS[status])}
          showDot
          type='text'
          variant={STATUS_VARIANTS[status]}
        />
      ))}
    </div>
  )
}
