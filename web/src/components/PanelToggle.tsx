type Props = {
  side: 'left' | 'right'
  collapsed: boolean
  onToggle: () => void
  controls: string
}

export function PanelToggle({ side, collapsed, onToggle, controls }: Props) {
  const action = collapsed ? 'Развернуть' : 'Свернуть'
  const label = action + (side === 'left' ? ' меню' : ' панель подробностей')
  return (
    <button className="panel-toggle" onClick={onToggle} title={label} aria-label={label}
      aria-controls={controls} aria-expanded={!collapsed}>
      <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor"
        strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        <g transform={side === 'right' ? 'translate(24 0) scale(-1 1)' : undefined}>
          <rect x="2" y="3" width="20" height="18" rx="3" />
          <path d="M8 3v18" />
          <path d={collapsed ? 'm14 9 3 3-3 3' : 'm16 9-3 3 3 3'} />
        </g>
      </svg>
    </button>
  )
}
