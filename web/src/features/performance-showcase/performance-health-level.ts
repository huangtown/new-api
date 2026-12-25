export type PerformanceHealthStatus = 'healthy' | 'good' | 'alert' | 'unknown'

export function getPercentageHealthStatus(
  value: number | null | undefined
): PerformanceHealthStatus {
  if (value == null || !Number.isFinite(value)) return 'unknown'
  if (value >= 90) return 'healthy'
  if (value >= 60) return 'good'
  return 'alert'
}

export function getTtftHealthStatus(
  value: number | null | undefined
): PerformanceHealthStatus {
  if (value == null || !Number.isFinite(value) || value <= 0) return 'unknown'
  if (value <= 5_000) return 'healthy'
  if (value <= 15_000) return 'good'
  return 'alert'
}
