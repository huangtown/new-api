export type PerformanceShowcaseGroup = {
  group: string
  request_count?: number
  success_rate?: number
  avg_ttft_ms?: number
  cache_request_count?: number
  cache_hit_count?: number
  cache_hit_rate?: number | null
  cache_token_input_tokens?: number
  cache_token_read_tokens?: number
  cache_token_hit_rate?: number | null
}

export type PerformanceShowcaseData = {
  success: boolean
  message?: string
  data: {
    window_start: number
    window_end: number
    available_groups: string[]
    visible_groups: string[]
    available_metrics: string[]
    visible_metrics: string[]
    can_manage_filters: boolean
    groups: PerformanceShowcaseGroup[]
  }
}
