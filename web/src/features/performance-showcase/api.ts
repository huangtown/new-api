import { api } from '@/lib/api'

import type { PerformanceShowcaseData } from './types'

export async function getPerformanceShowcase(
  hours: number,
  groups?: string[],
  metrics?: string[]
): Promise<PerformanceShowcaseData> {
  const response = await api.get<PerformanceShowcaseData>(
    '/api/performance-showcase',
    {
      params: { hours, group: groups, metric: metrics },
      paramsSerializer: { indexes: null },
    }
  )
  return response.data
}

export async function updatePerformanceShowcaseVisibility(
  groups: string[],
  metrics: string[]
) {
  const response = await api.put<{ success: boolean; message: string }>(
    '/api/performance-showcase/visibility',
    { visible_groups: groups, visible_metrics: metrics }
  )
  return response.data
}
