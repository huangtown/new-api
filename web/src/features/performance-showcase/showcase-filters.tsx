import { useTranslation } from 'react-i18next'

import { MultiSelect, type Option } from '@/components/multi-select'

type Props = {
  availableGroups: string[]
  selectedGroups: string[]
  onGroupsChange: (groups: string[]) => void
  selectedMetrics: string[]
  onMetricsChange: (metrics: string[]) => void
}

const METRIC_OPTIONS: Option[] = [
  { value: 'requests', label: 'Requests' },
  { value: 'success-rate', label: 'Success rate' },
  { value: 'ttft', label: 'Average TTFT' },
  { value: 'cache-hit-rate', label: 'Request cache hit rate' },
  { value: 'cache-token-hit-rate', label: 'Token cache hit rate' },
]

export function PerformanceShowcaseFilters(props: Props) {
  const { t } = useTranslation()

  return (
    <>
      <div className='grid min-w-0 gap-1.5'>
        <label
          htmlFor='performance-showcase-groups'
          className='text-muted-foreground text-xs font-medium'
        >
          {t('Groups')}
        </label>
        <MultiSelect
          id='performance-showcase-groups'
          options={props.availableGroups.map((group) => ({
            value: group,
            label: group,
          }))}
          selected={props.selectedGroups}
          onChange={props.onGroupsChange}
          placeholder={t('Select groups')}
          emptyText={t('No matching items')}
          maxVisibleChips={2}
        />
      </div>
      <div className='grid min-w-0 gap-1.5'>
        <label
          htmlFor='performance-showcase-metrics'
          className='text-muted-foreground text-xs font-medium'
        >
          {t('Metrics')}
        </label>
        <MultiSelect
          id='performance-showcase-metrics'
          options={METRIC_OPTIONS.map((option) => ({
            ...option,
            label: t(option.label),
          }))}
          selected={props.selectedMetrics}
          onChange={props.onMetricsChange}
          placeholder={t('Select metrics')}
          emptyText={t('No matching items')}
          maxVisibleChips={2}
        />
      </div>
    </>
  )
}
