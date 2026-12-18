import { useEffect, useMemo, useRef, useState } from 'react'
import type { GraphData, GraphNode } from '../api'
import { plural } from '../graphs'
import { buildOutline, type Branch } from '../outline'
import { edgeTypes, nodeLabel } from '../meta'
import { Evidence } from './ConceptPanel'
import { RadialMap } from './RadialMap'
import './DocumentMap.css'

export type Layout = 'sun' | 'tree' | 'dependencies'
const layouts: [Layout, string][] = [['sun', 'Солнышко'], ['tree', 'Дерево'], ['dependencies', 'Зависимости']]

interface Props {
  graph: GraphData
  selected: string | null
  onSelect: (slug: string | null) => void
  layout: Layout
  onLayout: (layout: Layout) => void
}

export function DocumentMap({ graph, selected, onSelect, layout, onLayout }: Props) {
  const { root, paths } = useMemo(() => buildOutline(graph), [graph])
  const [expanded, setExpanded] = useState<Branch[] | null>(null)
  const [page, setPage] = useState(0)
  const initial = root.groups.length === 1 ? root.groups : []
  const active = selected ? paths.get(selected) ?? [] : expanded ?? initial
  // Only the orbit is paginated. Search, tree and breadcrumbs use the whole outline.
  const pageSize = 9
  const pages = Math.max(1, Math.ceil(root.groups.length / pageSize))
  const currentPage = active[0] ? Math.max(0, Math.floor(root.groups.indexOf(active[0]) / pageSize)) : Math.min(page, pages - 1)
  const start = currentPage * pageSize
  const current = graph.nodes.find(n => n.slug === selected)
  const related = new Set(graph.edges.flatMap(e => e.from === selected ? [e.to] : e.to === selected ? [e.from] : []))
  const container = useRef<HTMLDivElement>(null)
  useEffect(() => {
    container.current?.querySelector('.map-leaf[aria-pressed=true]')?.scrollIntoView({ block: 'nearest' })
  }, [selected, layout])

  useEffect(() => {
    if (!selected && expanded?.length) {
      const panel = container.current
      const firstItems = panel?.querySelectorAll('.map-children > :first-child')
      const target = firstItems?.length ? firstItems[firstItems.length - 1] : panel?.querySelector('.oum-branch > .map-root')
      target?.scrollIntoView({ block: 'nearest' })
    }
  }, [expanded, selected])

  function expand(path: Branch[], nextPage = currentPage) {
    setPage(nextPage)
    setExpanded(path)
    if (selected) onSelect(null)
  }

  function contents(item: Branch, depth: number) {
    return <>
      {item.groups.map(group => {
        const open = active[depth] === group
        const base = active.slice(0, depth)
        return <div key={group.id} className="map-group">
          <button className="map-heading" aria-expanded={open} onClick={() => expand(open ? base : [...base, group])}>
            <span>{open ? '−' : '+'}</span>{group.title}<small>{group.count}</small>
          </button>
          {open && <div className="map-children">{contents(group, depth + 1)}</div>}
        </div>
      })}
      {item.nodes.map(node => <button key={node.slug} className={related.has(node.slug) ? 'map-leaf related' : 'map-leaf'}
        aria-pressed={selected === node.slug} onClick={() => { setExpanded(active); onSelect(selected === node.slug ? null : node.slug) }}>
        <small>{nodeLabel(node)}{related.has(node.slug) && ' · Связано'}</small>
        {node.title}
      </button>)}
    </>
  }

  const profile = graph.nodes[0]?.outline?.profile
  const category = profile === 'regulation' ? 'Регламент' : profile === 'study' ? 'Конспект' : 'Документ'
  const count = root.groups.length
  const rays = root.groups.slice(start, start + pageSize).map((group, i) => ({
    slug: group.id, title: group.title, name: String(start + i + 1).padStart(2, '0'), caption: group.title,
  }))
  return <section className="doc-map oum-canvas" ref={container} aria-label="Структура документа">
    <div className="map-bar">
      <div className="segmented" role="group" aria-label="Вид карты">
        {layouts.map(([key, title]) => <button key={key} aria-pressed={layout === key} onClick={() => onLayout(key)}>{title}</button>)}
      </div>
      {layout === 'sun' && pages > 1 && <nav className="map-pager" aria-label="Страницы тем">
        <button aria-label="Предыдущие темы" disabled={!currentPage} onClick={() => expand([], currentPage - 1)}>←</button>
        <span>{start + 1}–{start + rays.length} из {count}</span>
        <button aria-label="Следующие темы" disabled={currentPage + 1 >= pages} onClick={() => expand([], currentPage + 1)}>→</button>
      </nav>}
      {active.length > 0 && <button className="map-reset" onClick={() => expand([])}>Свернуть всё</button>}
    </div>
    {!!active.length && layout !== 'dependencies' && <nav className="map-path" aria-label="Путь по разделам">
      {active.map((item, i) => <button key={item.id} onClick={() => expand(active.slice(0, i + 1))}>{item.title}</button>)}
    </nav>}
    {layout === 'sun' && <RadialMap rays={rays} active={active[0]?.id} center={count + ' ' + plural(count, 'тема', 'темы', 'тем')}
      caption={category} home="Обзор документа" onSelect={id => {
        const group = root.groups.find(item => item.id === id)
        expand(group ? [group] : [])
      }}>
      {active[0] && <div className="oum-branch map-tree" key={active[0].id}>
        <strong className="map-root">{active[0].title}</strong>
        {contents(active[0], 1)}
      </div>}
    </RadialMap>}
    {layout === 'tree' && <div className="map-tree">
      <strong className="map-root">{graph.meta.title}</strong>
      {contents(root, 0)}
    </div>}
    {layout === 'dependencies' && <Connections graph={graph} node={current} onSelect={onSelect} />}
  </section>
}

function Connections({ graph, node, onSelect }: {
  graph: GraphData; node?: GraphNode; onSelect: Props['onSelect']
}) {
  const bySlug = new Map(graph.nodes.map(n => [n.slug, n]))
  const degree = new Map<string, number>()
  for (const edge of graph.edges) {
    for (const id of [edge.from, edge.to]) degree.set(id, (degree.get(id) ?? 0) + 1)
  }
  if (!node) return <div className="map-tree">
    <p>Выберите понятие или найдите его через поиск.</p>
    {graph.nodes.slice().sort((a, b) => (degree.get(b.slug) ?? 0) - (degree.get(a.slug) ?? 0)).slice(0, 9)
      .map(n => <button key={n.slug} className="map-leaf" onClick={() => onSelect(n.slug)}>{n.title}</button>)}
  </div>
  const adjacent = graph.edges.filter(e => e.to === node.slug || e.from === node.slug)
  return <div className="map-tree" key={node.slug}>
    <strong className="map-root">{node.title}</strong>
    {!adjacent.length && <p>Прямых связей нет.</p>}
    {adjacent.map(e => {
      const other = e.from === node.slug ? e.to : e.from
      return <div key={[e.from,e.to,e.type].join(':')} className="map-connection">
        <button onClick={() => onSelect(other)}>{bySlug.get(e.from)?.title} <span>→ {edgeTypes[e.type].label} →</span> {bySlug.get(e.to)?.title}</button>
        {e.origin === 'inferred' && <small>Предположение ИИ</small>}
        {e.description && <p>{e.description}</p>}
        {!!e.sources?.length && <details className="citations">
          <summary>Источник связи · {e.sources.length}</summary>
          <Evidence sources={e.sources} graphId={graph.meta.canRename ? graph.meta.id : undefined} slug={e.from} edge={e} />
        </details>}
      </div>
    })}
  </div>
}
