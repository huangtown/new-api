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

import {
  getPerformanceShowcase,
  updatePerformanceShowcaseVisibility,
} from '@/features/performance-showcase/api'
import type { PerformanceShowcaseData } from '@/features/performance-showcase/types'

import { PerformanceShowcase } from '../index'

vi.mock('@/components/layout', () => ({
  PublicLayout: (props: { children: ReactNode }) => props.children,
}))

vi.mock('@/features/performance-showcase/api', () => ({
  getPerformanceShowcase: vi.fn(),
  updatePerformanceShowcaseVisibility: vi.fn(),
}))

let queryClient: QueryClient

beforeEach(() => {
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  vi.mocked(getPerformanceShowcase).mockReset()
  vi.mocked(updatePerformanceShowcaseVisibility).mockReset()
  vi.mocked(updatePerformanceShowcaseVisibility).mockResolvedValue({
    success: true,
    message: 'Performance display settings saved',
  })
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
      visible_groups: availableGroups,
      available_metrics: [
        'requests',
        'success-rate',
        'ttft',
        'cache-hit-rate',
        'cache-token-hit-rate',
      ],
      visible_metrics: [
        'requests',
        'success-rate',
        'ttft',
        'cache-hit-rate',
        'cache-token-hit-rate',
      ],
      can_manage_filters: canManageFilters,
      groups,
    },
  }
}

describe('performance showcase', () => {
  it('starts with no groups or metrics selected when the administrator has not configured visibility', async () => {
    const response = performanceResponse([], ['pro'])
    response.data.visible_groups = []
    response.data.visible_metrics = []
    vi.mocked(getPerformanceShowcase).mockResolvedValue(response)

    renderShowcase()

    expect(
      await screen.findByText('No group performance data for this period')
    ).toBeVisible()
    expect(
      screen.getByText(
        'Non-stream requests below their model minimum cacheable input length are excluded from these metrics.'
      )
    ).toBeVisible()
    expect(
      screen.getByRole('combobox', { name: 'Select groups' })
    ).toBeVisible()
    expect(
      screen.getByRole('combobox', { name: 'Select metrics' })
    ).toBeVisible()
    expect(
      screen.queryByText('Requests', { selector: 'th' })
    ).not.toBeInTheDocument()

    await userEvent
      .setup()
      .click(screen.getByRole('button', { name: 'Save display settings' }))

    await waitFor(() => {
      expect(updatePerformanceShowcaseVisibility).toHaveBeenCalledWith([], [])
    })
  })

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
    expect(getPerformanceShowcase).toHaveBeenCalledWith(
      24,
      undefined,
      undefined
    )

    await user.click(screen.getByRole('combobox', { name: 'Time range' }))
    await user.click(await screen.findByRole('option', { name: 'Last hour' }))

    await waitFor(() => {
      expect(getPerformanceShowcase).toHaveBeenLastCalledWith(
        1,
        undefined,
        undefined
      )
    })
  })

  it('colors each performance metric by its health band and leaves request counts neutral', async () => {
    vi.mocked(getPerformanceShowcase).mockResolvedValue(
      performanceResponse([
        {
          group: 'healthy',
          request_count: 120,
          success_rate: 90,
          avg_ttft_ms: 5_000,
          cache_request_count: 10,
          cache_hit_count: 9,
          cache_hit_rate: 90,
          cache_token_input_tokens: 100,
          cache_token_read_tokens: 90,
          cache_token_hit_rate: 90,
        },
        {
          group: 'good',
          request_count: 60,
          success_rate: 60,
          avg_ttft_ms: 15_000,
          cache_request_count: 10,
          cache_hit_count: 6,
          cache_hit_rate: 60,
          cache_token_input_tokens: 100,
          cache_token_read_tokens: 60,
          cache_token_hit_rate: 60,
        },
        {
          group: 'alert',
          request_count: 59,
          success_rate: 59.99,
          avg_ttft_ms: 16_000,
          cache_request_count: 100,
          cache_hit_count: 59,
          cache_hit_rate: 59,
          cache_token_input_tokens: 100,
          cache_token_read_tokens: 58,
          cache_token_hit_rate: 58,
        },
      ])
    )

    renderShowcase()

    await screen.findByRole('table')
    expect(
      screen.getByRole('group', { name: 'Performance health levels' })
    ).toBeVisible()
    const rows = (await screen.findAllByRole('row')).slice(1)
    expect(within(rows[0]).getByLabelText('Healthy: 90.00%')).toHaveClass(
      'text-success'
    )
    expect(within(rows[0]).getByLabelText('Healthy: 5.00s')).toHaveClass(
      'text-success'
    )
    expect(
      within(rows[0]).getByLabelText('Healthy: 9 / 10 (90.00%)')
    ).toHaveClass('text-success')
    expect(
      within(rows[0]).getByLabelText('Healthy: 90 / 100 (90.00%)')
    ).toHaveClass('text-success')

    expect(within(rows[1]).getByLabelText('Good: 60.00%')).toHaveClass(
      'text-warning'
    )
    expect(within(rows[1]).getByLabelText('Good: 15.00s')).toHaveClass(
      'text-warning'
    )
    expect(within(rows[1]).getByLabelText('Good: 6 / 10 (60.00%)')).toHaveClass(
      'text-warning'
    )
    expect(
      within(rows[1]).getByLabelText('Good: 60 / 100 (60.00%)')
    ).toHaveClass('text-warning')

    expect(within(rows[2]).getByLabelText('Alert: 59.99%')).toHaveClass(
      'text-destructive'
    )
    expect(within(rows[2]).getByLabelText('Alert: 16.00s')).toHaveClass(
      'text-destructive'
    )
    expect(
      within(rows[2]).getByLabelText('Alert: 58 / 100 (58.00%)')
    ).toHaveClass('text-destructive')

    const requestCountCell = within(rows[0]).getAllByRole('cell')[1]
    expect(requestCountCell).toHaveTextContent('120')
    expect(
      requestCountCell.querySelector('[data-slot="status-badge"]')
    ).toBeNull()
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
      expect(getPerformanceShowcase).toHaveBeenLastCalledWith(
        24,
        ['pro'],
        undefined
      )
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

  it('renders only the metrics allowed by the saved administrator configuration', async () => {
    const response = performanceResponse([
      {
        group: 'pro',
        request_count: 8,
        success_rate: 87.5,
      },
    ])
    response.data.visible_metrics = ['success-rate']
    vi.mocked(getPerformanceShowcase).mockResolvedValue(response)

    renderShowcase()

    await screen.findByRole('table')
    expect(screen.getByText('Success rate', { selector: 'th' })).toBeVisible()
    expect(
      screen.queryByText('Requests', { selector: 'th' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByText('Average TTFT', { selector: 'th' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByText('Request cache hit rate', { selector: 'th' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByText('Token cache hit rate', { selector: 'th' })
    ).not.toBeInTheDocument()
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
    expect(
      screen.queryByRole('button', { name: 'Save display settings' })
    ).not.toBeInTheDocument()
  })

  it('lets admins save selected groups and metrics as the shared display configuration', async () => {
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
    await user.click(
      screen.getByRole('button', { name: 'Save display settings' })
    )

    await waitFor(() => {
      expect(updatePerformanceShowcaseVisibility).toHaveBeenCalledWith(
        ['pro'],
        [
          'requests',
          'success-rate',
          'ttft',
          'cache-hit-rate',
          'cache-token-hit-rate',
        ]
      )
    })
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

    const row = (await screen.findAllByRole('row'))[1]
    const cells = within(row).getAllByRole('cell')
    expect(within(cells[4]).getByText('—')).toHaveClass('text-muted-foreground')
    expect(within(cells[5]).getByText('—')).toHaveClass('text-muted-foreground')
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
