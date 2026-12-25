import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { getPerformanceShowcase } from '@/features/performance-showcase/api'
import type { PerformanceShowcaseData } from '@/features/performance-showcase/types'

import { PerformanceShowcase } from '../index'

vi.mock('@/components/layout', () => ({
  PublicLayout: (props: { children: ReactNode }) => props.children,
}))

vi.mock('@/features/performance-showcase/api', () => ({
  getPerformanceShowcase: vi.fn(),
}))

let queryClient: QueryClient

beforeEach(() => {
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  vi.mocked(getPerformanceShowcase).mockReset()
})

afterEach(() => {
  queryClient.clear()
})

function renderShowcase() {
  return render(
    <QueryClientProvider client={queryClient}>
      <PerformanceShowcase />
    </QueryClientProvider>
  )
}

function performanceResponse(
  groups: PerformanceShowcaseData['data']['groups'],
  availableGroups = groups.map((group) => group.group),
  canManageFilters = true
): PerformanceShowcaseData {
  return {
    success: true,
    data: {
      window_start: 1,
      window_end: 2,
      available_groups: availableGroups,
      can_manage_filters: canManageFilters,
      groups,
    },
  }
}

describe('performance showcase', () => {
  it('shows per-group metrics and requests the selected period', async () => {
    const user = userEvent.setup()
    vi.mocked(getPerformanceShowcase).mockResolvedValue(
      performanceResponse([
        {
          group: 'pro',
          request_count: 8,
          success_rate: 87.5,
          avg_ttft_ms: 125,
          cache_request_count: 8,
          cache_hit_count: 6,
          cache_hit_rate: 75,
          cache_token_input_tokens: 8_000,
          cache_token_read_tokens: 6_000,
          cache_token_hit_rate: 75,
        },
      ])
    )

    renderShowcase()

    expect(await screen.findByText('6 / 8 (75.00%)')).toBeVisible()
    expect(screen.getByText('87.50%')).toBeVisible()
    expect(screen.getByText('125ms')).toBeVisible()
    expect(getPerformanceShowcase).toHaveBeenCalledWith(24, undefined)

    await user.click(screen.getByRole('combobox', { name: 'Time range' }))
    await user.click(await screen.findByRole('option', { name: 'Last hour' }))

    await waitFor(() => {
      expect(getPerformanceShowcase).toHaveBeenLastCalledWith(1, undefined)
    })
  })

  it('requests and shows only selected groups', async () => {
    const user = userEvent.setup()
    const allGroups = performanceResponse([
      {
        group: 'pro',
        request_count: 8,
        success_rate: 87.5,
        avg_ttft_ms: 125,
        cache_request_count: 8,
        cache_hit_count: 6,
        cache_hit_rate: 75,
        cache_token_input_tokens: 8_000,
        cache_token_read_tokens: 6_000,
        cache_token_hit_rate: 75,
      },
      {
        group: 'free',
        request_count: 3,
        success_rate: 100,
        avg_ttft_ms: 90,
        cache_request_count: 3,
        cache_hit_count: 2,
        cache_hit_rate: 66.67,
        cache_token_input_tokens: 3_000,
        cache_token_read_tokens: 2_000,
        cache_token_hit_rate: 66.67,
      },
    ])
    const selectedGroup = performanceResponse(
      allGroups.data.groups.slice(0, 1),
      ['pro', 'free']
    )
    vi.mocked(getPerformanceShowcase)
      .mockResolvedValueOnce(allGroups)
      .mockResolvedValueOnce(selectedGroup)

    renderShowcase()

    const initialTable = await screen.findByRole('table')
    await within(initialTable).findByText('free')
    await user.click(screen.getByRole('combobox', { name: 'Select groups' }))
    await user.click(await screen.findByRole('option', { name: 'free' }))

    await waitFor(() => {
      expect(getPerformanceShowcase).toHaveBeenLastCalledWith(24, ['pro'])
    })
  })

  it('hides metrics that are deselected', async () => {
    const user = userEvent.setup()
    vi.mocked(getPerformanceShowcase).mockResolvedValue(
      performanceResponse([
        {
          group: 'pro',
          request_count: 8,
          success_rate: 87.5,
          avg_ttft_ms: 125,
          cache_request_count: 8,
          cache_hit_count: 6,
          cache_hit_rate: 75,
          cache_token_input_tokens: 8_000,
          cache_token_read_tokens: 6_000,
          cache_token_hit_rate: 75,
        },
      ])
    )

    renderShowcase()

    await screen.findByRole('table')
    expect(screen.getByText('Requests', { selector: 'th' })).toBeVisible()
    await user.click(screen.getByRole('combobox', { name: 'Select metrics' }))
    await user.click(await screen.findByRole('option', { name: 'Requests' }))

    await waitFor(() => {
      expect(
        screen.queryByText('Requests', { selector: 'th' })
      ).not.toBeInTheDocument()
    })
    expect(screen.getByText('Success rate', { selector: 'th' })).toBeVisible()
  })

  it('shows an empty state when the selected period has no group metrics', async () => {
    vi.mocked(getPerformanceShowcase).mockResolvedValue(performanceResponse([]))

    renderShowcase()

    expect(
      await screen.findByText('No group performance data for this period')
    ).toBeVisible()
  })

  it('hides group and metric controls for non-admin viewers', async () => {
    vi.mocked(getPerformanceShowcase).mockResolvedValue(
      performanceResponse(
        [
          {
            group: 'pro',
            request_count: 8,
            success_rate: 87.5,
            avg_ttft_ms: 125,
            cache_request_count: 8,
            cache_hit_count: 6,
            cache_hit_rate: 75,
            cache_token_input_tokens: 8_000,
            cache_token_read_tokens: 6_000,
            cache_token_hit_rate: 75,
          },
        ],
        ['pro'],
        false
      )
    )

    renderShowcase()

    await screen.findByRole('table')
    expect(
      screen.queryByRole('combobox', { name: 'Select groups' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('combobox', { name: 'Select metrics' })
    ).not.toBeInTheDocument()
  })

  it('shows an unavailable cache rate when no upstream usage was observed', async () => {
    vi.mocked(getPerformanceShowcase).mockResolvedValue(
      performanceResponse([
        {
          group: 'pro',
          request_count: 8,
          success_rate: 87.5,
          avg_ttft_ms: 125,
          cache_request_count: 0,
          cache_hit_count: 0,
          cache_hit_rate: null,
          cache_token_input_tokens: 0,
          cache_token_read_tokens: 0,
          cache_token_hit_rate: null,
        },
      ])
    )

    renderShowcase()

    expect((await screen.findAllByText('—')).length).toBeGreaterThan(0)
  })

  it('shows a retry action when the performance request fails', async () => {
    vi.mocked(getPerformanceShowcase).mockRejectedValue(new Error('offline'))

    renderShowcase()

    expect(
      await screen.findByText('Unable to load performance data')
    ).toBeVisible()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(getPerformanceShowcase).toHaveBeenCalledTimes(2)
  })
})
