import { api } from '@/lib/api'

import type { PerformanceShowcaseData } from './types'

export async function getPerformanceShowcase(
  hours: number,
  groups?: string[]
): Promise<PerformanceShowcaseData> {
  const response = await api.get<PerformanceShowcaseData>(
    '/api/performance-showcase',
    {
      params: { hours, group: groups },
      paramsSerializer: { indexes: null },
    }
  )
  return response.data
}
