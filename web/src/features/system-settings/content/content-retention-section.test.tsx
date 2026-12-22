import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../components/settings-page-context'
import { ContentRetentionSection } from './content-retention-section'

vi.mock('@/components/json-code-editor', () => ({
  JsonCodeEditor: (props: {
    value: string
    ariaLabel: string
    disabled: boolean
    onChange: (value: string) => void
  }) => (
    <textarea
      aria-label={props.ariaLabel}
      disabled={props.disabled}
      value={props.value}
      onChange={(event) => props.onChange(event.target.value)}
    />
  ),
}))

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it('keeps one rules draft after switching editors, refreshing, and a rejected save', async () => {
  const initial = {
    enabled: true,
    rules: [{ user_id: 7, groups: ['default'] }],
    max_response_mb: 32,
    retention_days: 30,
  }
  const path = '/api/option/content_retention'
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: initial } })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValueOnce({
      data: { success: false, message: 'Save rejected' },
    })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const actions = document.createElement('div')
  document.body.append(actions)
  try {
    render(
      <QueryClientProvider client={client}>
        <SettingsPageProvider actionsContainer={actions}>
          <ContentRetentionSection />
        </SettingsPageProvider>
      </QueryClientProvider>
    )
    const user = userEvent.setup()
    await screen.findByText('default')
    await user.click(screen.getByRole('tab', { name: 'JSON editor' }))
    const json = await screen.findByRole('textbox', {
      name: 'Content retention rules JSON',
    })
    fireEvent.change(json, { target: { value: '{' } })
    expect(screen.getByText('Enter valid retention rules JSON')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Save Changes' })).toBeDisabled()
    const rules = [{ user_id: 8, groups: ['vip'] }]
    fireEvent.change(json, { target: { value: JSON.stringify(rules) } })
    await user.click(screen.getByRole('tab', { name: 'Visual editor' }))
    expect(screen.getByText('vip')).toBeVisible()
    get.mockResolvedValue({
      data: { success: true, data: { ...initial, retention_days: 99 } },
    })
    await act(() =>
      client.invalidateQueries({ queryKey: ['content-retention-config'] })
    )
    expect(screen.getByText('vip')).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    const expected = { ...initial, rules }
    await waitFor(() =>
      expect(put).toHaveBeenCalledExactlyOnceWith(path, expected)
    )
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Save Changes' })).toBeEnabled()
    )
    put.mockResolvedValueOnce({ data: { success: true, data: expected } })
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Save Changes' })
      ).toBeDisabled()
    )
    expect(put).toHaveBeenCalledTimes(2)
    expect(screen.getByText('vip')).toBeVisible()
  } finally {
    actions.remove()
    client.clear()
  }
})
