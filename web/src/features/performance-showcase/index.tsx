import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Activity, HeartPulse } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  StaticDataTable,
  staticDataTableClassNames as tableStyles,
} from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { GroupBadge } from '@/components/group-badge'
import { PublicLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { PageTransition } from '@/components/page-transition'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  formatLatency,
  formatUptimePct,
} from '@/features/performance-metrics/lib/format'
import {
  getPerformanceShowcase,
  updatePerformanceShowcaseVisibility,
} from '@/features/performance-showcase/api'
import {
  PerformanceHealthIndicator,
  PerformanceHealthLegend,
} from '@/features/performance-showcase/performance-health'
import {
  getPercentageHealthStatus,
  getTtftHealthStatus,
} from '@/features/performance-showcase/performance-health-level'
import type { PerformanceShowcaseGroup } from '@/features/performance-showcase/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import { PerformanceShowcaseFilters } from './showcase-filters'

const PERFORMANCE_METRIC_IDS = [
  'requests',
  'success-rate',
  'ttft',
  'cache-hit-rate',
  'cache-token-hit-rate',
] as const

type PerformanceMetricId = (typeof PERFORMANCE_METRIC_IDS)[number]

const PERFORMANCE_WINDOWS = [
  { hours: 1, label: 'Last hour' },
  { hours: 6, label: 'Last 6 hours' },
  { hours: 24, label: 'Last 24 hours' },
  { hours: 168, label: 'Last 7 days' },
] as const

export function PerformanceShowcase() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [hours, setHours] = useState<number>(24)
  const [selectedGroups, setSelectedGroups] = useState<string[] | null>(null)
  const [selectedMetrics, setSelectedMetrics] = useState<
    PerformanceMetricId[] | null
  >(null)
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const metricsQuery = useQuery({
    queryKey: ['performance-showcase', hours, selectedGroups, selectedMetrics],
    queryFn: async () =>
      requireServerSuccess(
        await getPerformanceShowcase(
          hours,
          selectedGroups ?? undefined,
          selectedMetrics ?? undefined
        )
      ),
    enabled: selectedGroups === null || selectedGroups.length > 0,
    placeholderData: (previousData) => previousData,
    staleTime: 60 * 1000,
    retry: false,
  })

  const groups = useMemo(
    () => metricsQuery.data?.data.groups ?? [],
    [metricsQuery.data]
  )
  const responseAvailableGroups = useMemo(
    () =>
      metricsQuery.data?.data.available_groups ??
      metricsQuery.data?.data.groups.map((group) => group.group) ??
      [],
    [metricsQuery.data]
  )
  const canManageFilters = metricsQuery.data?.data.can_manage_filters === true
  const configuredMetrics = useMemo(() => {
    const values = metricsQuery.data?.data.visible_metrics ?? []
    return values.filter((value): value is PerformanceMetricId =>
      PERFORMANCE_METRIC_IDS.includes(value as PerformanceMetricId)
    )
  }, [metricsQuery.data])

  const effectiveSelectedMetrics = selectedMetrics ?? configuredMetrics

  const saveVisibility = useMutation({
    mutationFn: async () =>
      requireServerSuccess(
        await updatePerformanceShowcaseVisibility(
          selectedGroups ?? metricsQuery.data?.data.visible_groups ?? [],
          effectiveSelectedMetrics
        )
      ),
    onSuccess: async () => {
      setSelectedGroups(null)
      setSelectedMetrics(null)
      await queryClient.invalidateQueries({
        queryKey: ['performance-showcase'],
      })
      toast.success(t('Performance display settings saved'))
    },
  })

  const visibleGroups = useMemo(() => {
    if (selectedGroups === null) return groups
    const selected = new Set(selectedGroups)
    return groups.filter((group) => selected.has(group.group))
  }, [groups, selectedGroups])
  const isLoading =
    metricsQuery.isPending &&
    !(selectedGroups !== null && selectedGroups.length === 0)

  const columns = useMemo(() => {
    const allColumns = [
      {
        id: 'group',
        header: t('Group'),
        className: tableStyles.compactHeaderCell,
        cellClassName: tableStyles.compactCell,
        cell: (group: PerformanceShowcaseGroup) => (
          <GroupBadge group={group.group} size='sm' />
        ),
      },
      {
        id: 'requests',
        header: t('Requests'),
        className: tableStyles.compactHeaderCellRight,
        cellClassName: tableStyles.compactNumericCell,
        cell: (group: PerformanceShowcaseGroup) =>
          formatNumber(group.request_count, locale),
      },
      {
        id: 'success-rate',
        header: t('Success rate'),
        className: tableStyles.compactHeaderCellRight,
        cellClassName: tableStyles.compactNumericCell,
        cell: (group: PerformanceShowcaseGroup) => (
          <PerformanceHealthIndicator
            status={getPercentageHealthStatus(group.success_rate)}
            value={formatUptimePct(group.success_rate ?? Number.NaN)}
          />
        ),
      },
      {
        id: 'ttft',
        header: t('Average TTFT'),
        className: tableStyles.compactHeaderCellRight,
        cellClassName: tableStyles.compactNumericCell,
        cell: (group: PerformanceShowcaseGroup) => (
          <PerformanceHealthIndicator
            status={getTtftHealthStatus(group.avg_ttft_ms)}
            value={formatLatency(group.avg_ttft_ms ?? 0)}
          />
        ),
      },
      {
        id: 'cache-hit-rate',
        header: t('Request cache hit rate'),
        className: tableStyles.compactHeaderCellRight,
        cellClassName: tableStyles.compactNumericCell,
        cell: (group: PerformanceShowcaseGroup) => (
          <PerformanceHealthIndicator
            status={getPercentageHealthStatus(group.cache_hit_rate)}
            value={formatCacheHitRate(group, locale)}
          />
        ),
      },
      {
        id: 'cache-token-hit-rate',
        header: t('Token cache hit rate'),
        className: tableStyles.compactHeaderCellRight,
        cellClassName: tableStyles.compactNumericCell,
        cell: (group: PerformanceShowcaseGroup) => (
          <PerformanceHealthIndicator
            status={getPercentageHealthStatus(group.cache_token_hit_rate)}
            value={formatCacheTokenHitRate(group, locale)}
          />
        ),
      },
    ]
    const selected = new Set(effectiveSelectedMetrics)
    return allColumns.filter(
      (column) =>
        column.id === 'group' || selected.has(column.id as PerformanceMetricId)
    )
  }, [effectiveSelectedMetrics, locale, t])

  return (
    <PublicLayout showMainContainer={false}>
      <PageTransition className='mx-auto w-full max-w-6xl px-4 pt-20 pb-10 sm:px-6'>
        <header className='mb-6 space-y-4'>
          <div>
            <h1 className='text-3xl font-semibold tracking-tight'>
              {t('Performance Showcase')}
            </h1>
            <p className='text-muted-foreground mt-2 text-sm'>
              {t('Performance metrics by group over the selected period.')}
            </p>
            <p className='text-muted-foreground mt-1 text-sm'>
              {t(
                'Non-stream requests below their model minimum cacheable input length are excluded from these metrics.'
              )}
            </p>
          </div>
          <div
            className={
              canManageFilters ? 'grid gap-3 sm:grid-cols-3' : 'grid gap-3'
            }
          >
            <div className='grid gap-1.5'>
              <label
                htmlFor='performance-showcase-range'
                className='text-muted-foreground text-xs font-medium'
              >
                {t('Time range')}
              </label>
              <Select
                value={String(hours)}
                onValueChange={(value) => {
                  if (value) setHours(Number(value))
                }}
              >
                <SelectTrigger
                  id='performance-showcase-range'
                  className='w-full'
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {PERFORMANCE_WINDOWS.map((option) => (
                    <SelectItem key={option.hours} value={String(option.hours)}>
                      {t(option.label)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            {canManageFilters && (
              <PerformanceShowcaseFilters
                availableGroups={responseAvailableGroups}
                selectedGroups={
                  selectedGroups ?? metricsQuery.data?.data.visible_groups ?? []
                }
                onGroupsChange={setSelectedGroups}
                selectedMetrics={effectiveSelectedMetrics}
                onMetricsChange={(values) =>
                  setSelectedMetrics(
                    values.filter((value): value is PerformanceMetricId =>
                      PERFORMANCE_METRIC_IDS.includes(
                        value as PerformanceMetricId
                      )
                    )
                  )
                }
              />
            )}
          </div>
          {canManageFilters && (
            <div className='flex justify-end'>
              <Button
                type='button'
                disabled={saveVisibility.isPending}
                onClick={() => saveVisibility.mutate()}
              >
                {t('Save display settings')}
              </Button>
            </div>
          )}
        </header>

        {isLoading && <LoadingState />}
        {metricsQuery.isError && (
          <ErrorState
            title={t('Unable to load performance data')}
            onRetry={() => void metricsQuery.refetch()}
          />
        )}
        {!isLoading &&
          !metricsQuery.isError &&
          (visibleGroups.length === 0 ? (
            <EmptyState
              title={t('No group performance data for this period')}
              className='min-h-[240px] rounded-xl border'
            />
          ) : (
            <section aria-label={t('Performance by group')}>
              <div className='mb-3 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
                <div className='flex items-center gap-2'>
                  <Activity
                    className='text-primary size-4'
                    aria-hidden='true'
                  />
                  <h2 className='text-sm font-semibold'>
                    {t('Performance by group')}
                  </h2>
                </div>
                <PerformanceHealthLegend />
              </div>
              <StaticDataTable
                className='rounded-xl'
                tableClassName='text-sm'
                headerRowClassName={tableStyles.compactHeaderRow}
                data={visibleGroups}
                getRowKey={(group) => group.group}
                columns={columns}
              />
              <p className='text-muted-foreground mt-3 flex items-center gap-1.5 text-xs'>
                <HeartPulse className='size-3.5' aria-hidden='true' />
                {t(
                  'Hit criteria: If cached tokens exist in usage, it counts as a hit.'
                )}
              </p>
              <p className='text-muted-foreground mt-1 text-xs'>
                {t(
                  'Token hit rate denominator: OpenAI uses input tokens. Claude uses input plus cache reads and cache writes.'
                )}
              </p>
            </section>
          ))}
      </PageTransition>
    </PublicLayout>
  )
}

function formatCacheHitRate(
  group: PerformanceShowcaseGroup,
  locale?: string
): string {
  if (
    group.cache_hit_rate == null ||
    group.cache_request_count == null ||
    group.cache_hit_count == null ||
    group.cache_request_count <= 0
  ) {
    return '—'
  }
  return `${formatNumber(group.cache_hit_count, locale)} / ${formatNumber(group.cache_request_count, locale)} (${formatUptimePct(group.cache_hit_rate)})`
}

function formatCacheTokenHitRate(
  group: PerformanceShowcaseGroup,
  locale?: string
): string {
  if (
    group.cache_token_hit_rate == null ||
    group.cache_token_input_tokens == null ||
    group.cache_token_read_tokens == null ||
    group.cache_token_input_tokens <= 0
  ) {
    return '—'
  }
  return `${formatNumber(group.cache_token_read_tokens, locale)} / ${formatNumber(group.cache_token_input_tokens, locale)} (${formatUptimePct(group.cache_token_hit_rate)})`
}
