import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'

export interface SelectOption {
  value: string
  label: string
}

interface SelectProps {
  value: string
  options: readonly SelectOption[]
  onChange: (value: string) => void
  ariaLabel: string
}

// Select is a listbox built from a button and a popup list: a native <select>
// popup is drawn by the OS and cannot follow the dark theme.
export function Select({ value, options, onChange, ariaLabel }: SelectProps) {
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(0)
  const rootRef = useRef<HTMLDivElement>(null)
  const listID = useId()

  const selectedIndex = Math.max(
    0,
    options.findIndex((option) => option.value === value),
  )
  const selected = options[selectedIndex]
  // The widest option is rendered invisibly so the button keeps one width while
  // the selection changes.
  const widest = options.reduce<string>(
    (label, option) => (option.label.length > label.length ? option.label : label),
    '',
  )

  useEffect(() => {
    if (!open) {
      return
    }
    const onPointerDown = (event: MouseEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) {
        setOpen(false)
      }
    }
    document.addEventListener('mousedown', onPointerDown)
    return () => document.removeEventListener('mousedown', onPointerDown)
  }, [open])

  const openMenu = () => {
    setActive(selectedIndex)
    setOpen(true)
  }

  const commit = (index: number) => {
    const option = options[index]
    if (!option) {
      return
    }
    onChange(option.value)
    setOpen(false)
  }

  const onKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
    if (!open) {
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp' || event.key === 'Enter' || event.key === ' ') {
        event.preventDefault()
        openMenu()
      }
      return
    }
    switch (event.key) {
      case 'ArrowDown':
        event.preventDefault()
        setActive((current) => (current + 1) % options.length)
        break
      case 'ArrowUp':
        event.preventDefault()
        setActive((current) => (current - 1 + options.length) % options.length)
        break
      case 'Home':
        event.preventDefault()
        setActive(0)
        break
      case 'End':
        event.preventDefault()
        setActive(options.length - 1)
        break
      case 'Enter':
      case ' ':
        event.preventDefault()
        commit(active)
        break
      case 'Escape':
        event.preventDefault()
        setOpen(false)
        break
      case 'Tab':
        setOpen(false)
        break
    }
  }

  return (
    <div className="select" ref={rootRef}>
      <button
        type="button"
        className="select-button"
        role="combobox"
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listID : undefined}
        aria-activedescendant={open ? `${listID}-${active}` : undefined}
        onClick={() => (open ? setOpen(false) : openMenu())}
        onKeyDown={onKeyDown}
      >
        <span className="select-labels">
          <span className="select-value">{selected?.label ?? ''}</span>
          <span className="select-sizer" aria-hidden="true">
            {widest}
          </span>
        </span>
        <span className="select-arrow" aria-hidden="true">
          ▾
        </span>
      </button>

      {open ? (
        <ul className="select-menu" role="listbox" id={listID} aria-label={ariaLabel}>
          {options.map((option, index) => {
            const classes = ['select-option']
            if (index === active) {
              classes.push('active')
            }
            if (index === selectedIndex) {
              classes.push('selected')
            }
            return (
              <li
                key={option.value}
                id={`${listID}-${index}`}
                role="option"
                aria-selected={index === selectedIndex}
                className={classes.join(' ')}
                onMouseDown={(event) => event.preventDefault()}
                onMouseEnter={() => setActive(index)}
                onClick={() => commit(index)}
              >
                <span className="select-check" aria-hidden="true">
                  {index === selectedIndex ? '✓' : ''}
                </span>
                {option.label}
              </li>
            )
          })}
        </ul>
      ) : null}
    </div>
  )
}
