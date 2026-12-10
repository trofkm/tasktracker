import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Select } from './Select'

const OPTIONS = [
  { value: '', label: 'Any type' },
  { value: 'task', label: 'task' },
  { value: 'bug', label: 'bug' },
]

function setup(value = '') {
  const onChange = vi.fn()
  render(<Select value={value} options={OPTIONS} ariaLabel="Type" onChange={onChange} />)
  return { onChange, button: screen.getByRole('combobox', { name: 'Type' }) }
}

describe('Select', () => {
  afterEach(cleanup)

  it('shows the selected option label', () => {
    setup('bug')
    expect(screen.getByRole('combobox', { name: 'Type' })).toHaveTextContent('bug')
  })

  it('opens the list on click and closes it after a pick', async () => {
    const user = userEvent.setup()
    const { onChange } = setup()

    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
    await user.click(screen.getByRole('combobox', { name: 'Type' }))
    expect(screen.getByRole('listbox')).toBeInTheDocument()

    await user.click(screen.getByRole('option', { name: /bug/ }))
    expect(onChange).toHaveBeenCalledWith('bug')
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
  })

  it('marks the current option as selected', async () => {
    const user = userEvent.setup()
    setup('task')

    await user.click(screen.getByRole('combobox', { name: 'Type' }))
    expect(screen.getByRole('option', { name: /task/ })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('option', { name: /bug/ })).toHaveAttribute('aria-selected', 'false')
  })

  it('picks an option with the keyboard', async () => {
    const user = userEvent.setup()
    const { onChange } = setup()

    await user.tab()
    await user.keyboard('{ArrowDown}{ArrowDown}{Enter}')

    expect(onChange).toHaveBeenCalledWith('task')
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
  })

  it('closes on Escape without picking', async () => {
    const user = userEvent.setup()
    const { onChange } = setup()

    await user.click(screen.getByRole('combobox', { name: 'Type' }))
    await user.keyboard('{Escape}')

    expect(onChange).not.toHaveBeenCalled()
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
  })

  it('keeps the width stable across selections', () => {
    const options = [
      { value: '', label: 'Any' },
      { value: 'low', label: 'low' },
      { value: 'critical', label: 'critical' },
    ]
    render(<Select value="low" options={options} ariaLabel="Priority" onChange={() => {}} />)

    const sizer = screen.getByRole('combobox', { name: 'Priority' }).querySelector('.select-sizer')
    expect(sizer).toHaveTextContent('critical')
  })

  it('closes when the click lands outside', async () => {
    const user = userEvent.setup()
    setup()

    await user.click(screen.getByRole('combobox', { name: 'Type' }))
    await user.click(document.body)

    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
  })
})
