/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { expect, test } from 'vitest'

import { parseChannelRelayTimeoutDrafts } from '../channel-relay-timeouts'
import { ChannelRelayTimeoutsEditor } from '../channel-relay-timeouts-editor'

test('removing another timeout row preserves focus on the channel being edited', () => {
  function TimeoutEditor() {
    const [rows, setRows] = useState(() =>
      parseChannelRelayTimeoutDrafts('{"12":120,"59":600}')
    )
    return <ChannelRelayTimeoutsEditor value={rows} onChange={setRows} />
  }

  render(<TimeoutEditor />)
  const editedChannel = screen.getByDisplayValue('59')
  editedChannel.focus()
  fireEvent.click(
    screen.getAllByRole('button', { name: 'Remove channel timeout' })[0]
  )

  expect(screen.queryByDisplayValue('12')).toBeNull()
  expect(editedChannel).toHaveFocus()
  expect(editedChannel).toHaveValue(59)
})
