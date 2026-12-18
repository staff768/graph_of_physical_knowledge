import type { CSSProperties, ReactNode } from 'react'
import './ModuleView.css'

interface Props {
  rays: { slug: string; name: string; title: string; caption?: string }[]
  active?: string
  center: string
  caption: string
  home: string
  onSelect: (id?: string) => void
  children?: ReactNode
}

export function RadialMap({ rays, active, onSelect, center, caption, home, children }: Props) {
  const step = 360 / rays.length
  const turn = active ? 90 - rays.findIndex(n => n.slug === active) * step : 0
  return <div className={active ? 'oum-sun expanded' : 'oum-sun'}>
    <div className="oum-orbit" style={{ '--turn': (turn < -180 ? turn + 360 : turn) + 'deg' } as CSSProperties}>
      <svg aria-hidden="true" width="100%" height="100%" viewBox="0 0 100 100" preserveAspectRatio="none">
        <g>{rays.map((node, i) => <line key={node.slug} x1="50" y1="50" x2="50" y2="11"
          transform={`rotate(${i * step} 50 50)`} className={node.slug === active ? 'active' : ''} />)}</g>
      </svg>
      <button className="oum-core" onClick={() => onSelect(undefined)} aria-label={home}>
        <small>{caption}</small><strong>{center}</strong>
      </button>
      {rays.map((node, i) => <button key={node.slug} className="oum-ray" aria-label={node.title}
        aria-expanded={node.slug === active} title={node.title} onClick={() => onSelect(node.slug === active ? undefined : node.slug)}
        style={{ '--angle': i * step + 'deg' } as CSSProperties}>
        <strong>{node.name}</strong>{node.caption && <span>{node.caption}</span>}
      </button>)}
    </div>
    {children}
  </div>
}
