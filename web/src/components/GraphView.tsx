import cytoscape, { type Core, type ElementDefinition, type Position } from 'cytoscape'
import katex from 'katex'
import { useEffect, useRef, useState } from 'react'
import type { Graph, GraphNode, NodeType } from '../api'
import { Evidence } from './ConceptPanel'
import { Icon } from './Icon'
import { icons } from '../icons'
import { edgeTypes, nodeLabel, nodeTypes } from '../meta'
import { onThemeChange } from '../theme'
import { edgeId, type EdgeBundle } from '../graphGroups'

import { CARD_H, CARD_W, GROUPED_CARD_H, GROUPED_CARD_W, layoutOptions } from '../graphLayout'

interface GroupCard {
  id: string
  title: string
  count: number
  expanded: boolean
}

interface GroupedCanvas {
  groups: GroupCard[]
  bundles: EdgeBundle[]
  positions: ReadonlyMap<string, Position>
  regions: { id: string; firstMember: string; x: number; y: number; width: number; height: number }[]
  selectedBundle: string | null
  focusedConnections: ReadonlySet<string>
  minOverviewZoom: number
  onGroup: (id: string) => void
  onToggleGroup: (id: string) => void
  onBundle: (id: string) => void
}

interface Props {
  graph: Graph
  sourceId?: string
  selected: string | null
  // Узлы цепочки выбранного узла; null — ничего не подсвечивать.
  chain: Set<string> | null
  chainOnly: boolean
  hiddenTypes: Set<NodeType>
  focus: { slug: string; seq: number } | null
  onSelect: (slug: string | null) => void
  grouped?: GroupedCanvas
}

// Размер карточки понятия. Cytoscape отвечает за раскладку, рёбра и события,
// а сами карточки — HTML поверх холста: так формулы рендерятся KaTeX.
function cssVar(name: string, fallback: string) {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fallback
}

function buildStyle(grouped: boolean): cytoscape.StylesheetJson {
  const edge = cssVar('--edge', '#c5c8c2')
  const accent = cssVar('--accent', '#2858e8')
  const bg = cssVar('--bg', '#f7f6f2')
  return [
    {
      selector: 'node',
      style: { width: grouped ? GROUPED_CARD_W : CARD_W, height: grouped ? GROUPED_CARD_H : CARD_H, shape: 'round-rectangle', 'background-opacity': 0, 'border-width': 0 },
    },
    {
      selector: 'edge',
      style: {
        width: 1.2,
        'line-color': edge,
        'target-arrow-color': edge,
        'target-arrow-shape': 'triangle',
        'arrow-scale': 0.8,
        'curve-style': 'bezier',
      },
    },
    // Пунктир — связь дополнена моделью, в конспекте её нет.
    { selector: 'edge[?inferred]', style: { 'line-style': 'dashed', 'line-dash-pattern': [5, 4] } },
    { selector: 'edge.bundle', style: { width: 2, 'curve-style': 'straight' } },
    { selector: 'edge.bundle[?backward]', style: { 'source-arrow-shape': 'triangle', 'source-arrow-color': edge } },
    { selector: 'edge.bundle[fwd = 0]', style: { 'target-arrow-shape': 'none' } },
    {
      selector: 'edge.focused-link, edge.active-bundle',
      style: { width: 2.4, 'line-color': accent, 'source-arrow-color': accent, 'target-arrow-color': accent },
    },
    { selector: '.faded', style: { opacity: 0.15 } },
    {
      selector: 'edge.in-chain',
      style: {
        width: 1.6,
        'line-color': accent,
        'target-arrow-color': accent,
        label: 'data(label)',
        'font-family': 'Inter, system-ui, sans-serif',
        'font-size': 10,
        color: accent,
        'text-background-color': bg,
        'text-background-opacity': 1,
        'text-background-padding': '2px',
      },
    },
    { selector: '.hidden', style: { display: 'none' } },
  ]
}

function toElements(graph: Graph, only: Set<string> | null): ElementDefinition[] {
  const nodes = graph.nodes
    .filter((n) => !only || only.has(n.slug))
    .map((n) => ({ data: { id: n.slug, type: n.type } }))
  const edges = graph.edges
    .filter((e) => !only || (only.has(e.from) && only.has(e.to)))
    .map((e) => ({
      data: {
        id: edgeId(e),
        source: e.from,
        target: e.to,
        label: edgeTypes[e.type].label + (e.origin === 'inferred' ? ' · дополнено' : ''),
        inferred: e.origin === 'inferred',
      },
    }))
  return [...nodes, ...edges]
}

// В карточке формула пишется в строку, как в макете: \frac{a}{b} → a/b.
function linearize(tex: string): string {
  const wrap = (x: string) => (/[+-]/.test(x.trim()) ? `(${x})` : x)
  // Аргумент может содержать один уровень вложенных скобок, например \mathcal{E}.
  const arg = '((?:[^{}]|\\{[^{}]*\\})*)'
  const re = new RegExp(`\\\\d?frac\\{${arg}\\}\\{${arg}\\}`, 'g')
  // Фигурные скобки не дают аргументу слипнуться с командой: \rho{l}/{S}, а не \rhol/S.
  return tex.replace(re, (_, a: string, b: string) => `{${wrap(a)}}/{${wrap(b)}}`)
}

// Вторая строка карточки: формула, обозначение величины или тип понятия.
function subtitleHTML(n: GraphNode): string {
  const tex =
    n.type === 'quantity' && n.formula ? `${n.formula}${n.unit ? `,\\ ${n.unit}` : ''}` : n.type !== 'phenomenon' ? n.formula : ''
  if (!tex) return `<span class="gcard-kind">${nodeLabel(n).toLowerCase()}</span>`
  return katex.renderToString(linearize(tex), { throwOnError: false })
}

function createCard(n: GraphNode, onSelect?: () => void): HTMLElement {
  const el = document.createElement(onSelect ? 'button' : 'div')
  el.className = n.origin === 'inferred' ? 'gcard inferred' : 'gcard'
  el.style.setProperty('--type-color', nodeTypes[n.type].color)
  const warning = n.warning ? '<span class="gcard-warning" title="Возможна ошибка в конспекте">!</span>' : ''
  el.innerHTML = `${warning}<span class="gcard-dot"></span><span class="gcard-title"></span><span class="gcard-sub">${subtitleHTML(n)}</span>`
  el.querySelector('.gcard-title')!.textContent = n.title
  if (onSelect) {
    el.setAttribute('type', 'button')
    el.setAttribute('aria-label', n.title)
    el.addEventListener('click', onSelect)
  }
  return el
}

function createGroupCard(group: GroupCard, onSelect: () => void, onToggle: () => void) {
  const card = document.createElement('div')
  card.className = 'gcard graph-group-card'
  card.dataset.expanded = String(group.expanded)
  const body = document.createElement('button')
  body.type = 'button'
  body.className = 'graph-group-select'
  body.dataset.graphId = group.id
  body.setAttribute('aria-label', `Выбрать группу «${group.title}»`)
  body.setAttribute('aria-pressed', 'false')
  const title = document.createElement('span')
  title.className = 'gcard-title'
  title.textContent = group.title
  body.append(title)
  const caption = document.createElement('div')
  caption.className = 'graph-group-caption'
  const count = document.createElement('span')
  count.textContent = String(group.count)
  count.setAttribute('aria-label', `Вершин в группе: ${group.count}`)
  const toggle = document.createElement('button')
  toggle.type = 'button'
  toggle.className = 'graph-group-expand'
  toggle.dataset.graphId = `${group.id}:toggle`
  toggle.textContent = group.expanded ? 'Свернуть' : 'Раскрыть'
  toggle.setAttribute('aria-expanded', String(group.expanded))
  toggle.setAttribute('aria-label', `${toggle.textContent} группу «${group.title}»`)
  toggle.addEventListener('click', (event) => {
    event.stopPropagation()
    onToggle()
  })
  caption.append(count, toggle)
  card.append(body, caption)
  card.addEventListener('click', onSelect)
  return card
}

function showFullTitle(card: HTMLElement, title: string) {
  const label = card.querySelector<HTMLElement>('.gcard-title')!
  if (label.scrollHeight <= label.clientHeight + 1) return
  const tooltip = document.createElement('span')
  tooltip.className = 'gcard-full-title'
  tooltip.textContent = title
  tooltip.setAttribute('aria-hidden', 'true') // Buttons already have the full accessible name.
  card.append(tooltip)
  card.classList.add('has-full-title')
}

export function GraphView({ graph, sourceId, selected, chain, chainOnly, hiddenTypes, focus, onSelect, grouped }: Props) {
  const containerRef = useRef<HTMLDivElement>(null)
  const overlayRef = useRef<HTMLDivElement>(null)
  const cyRef = useRef<Core | null>(null)
  const cardsRef = useRef(new Map<string, HTMLElement>())
  const badgesRef = useRef(new Map<string, HTMLButtonElement>())
  const regionsRef = useRef(new Map<string, HTMLElement>())
  const syncRef = useRef<() => void>(() => {})
  const groupedRef = useRef(grouped)
  const groupedLayoutReady = useRef(false)
  const groupAnchor = useRef<{ id: string; position: Position } | null>(null)
  const onSelectRef = useRef(onSelect)
  const [activeEdge, setActiveEdge] = useState<string | null>(null)
  const edge = activeEdge ? graph.edges.find(item => edgeId(item) === activeEdge) : undefined
  const [zoom, setZoom] = useState(1)
  useEffect(() => {
    onSelectRef.current = onSelect
    groupedRef.current = grouped
  }, [onSelect, grouped])

  useEffect(() => {
    const container = containerRef.current!
    const cy = cytoscape({ container, style: buildStyle(!!groupedRef.current), minZoom: 0.15, maxZoom: 2.5, wheelSensitivity: 0.3 })
    cy.on('tap', 'node', (evt) => {
      const id = evt.target.id()
      if (evt.target.data('group')) groupedRef.current?.onGroup(id)
      else onSelectRef.current(id)
    })
    cy.on('tap', 'edge.bundle', (evt) => groupedRef.current?.onBundle(evt.target.id()))
    cy.on('tap', 'edge', (evt) => {
      if (!evt.target.hasClass('bundle')) setActiveEdge(evt.target.id())
    })
    cy.on('tap', (evt) => {
      if (evt.target === cy || !evt.target.isEdge() || evt.target.hasClass('bundle')) setActiveEdge(null)
      if (evt.target === cy) onSelectRef.current(null)
    })
    cy.on('mouseover', 'node', () => (container.style.cursor = 'pointer'))
    cy.on('mouseout', 'node', () => (container.style.cursor = ''))
    cy.on('zoom', () => setZoom(cy.zoom()))

    // Синхронизация HTML-карточек с положением узлов — не чаще раза за кадр.
    let frame = 0
    const sync = () => {
      const z = cy.zoom()
      const pan = cy.pan()
      for (const region of groupedRef.current?.regions ?? []) {
        const element = regionsRef.current.get(region.id)
        if (element) element.style.transform = `translate(${region.x * z + pan.x}px, ${region.y * z + pan.y}px) scale(${z})`
      }
      const large = !!groupedRef.current
      const nodeWidth = (large ? GROUPED_CARD_W : CARD_W) * z / 2
      const nodeHeight = (large ? GROUPED_CARD_H : CARD_H) * z / 2
      const centers: Position[] = []
      const badges: Position[] = []
      const width = cy.width()
      const height = cy.height()
      cy.nodes().forEach((node) => {
        const card = cardsRef.current.get(node.id())
        if (!card) return
        const p = node.renderedPosition()
        card.style.transform = `translate(${p.x - nodeWidth}px, ${p.y - nodeHeight}px) scale(${z})`
        if (p.x + nodeWidth > 0 && p.x - nodeWidth < width && p.y + nodeHeight > 0 && p.y - nodeHeight < height) centers.push(p)
      })
      cy.edges('.bundle').forEach((edge) => {
        const badge = badgesRef.current.get(edge.id())
        if (!badge) return
        const from = edge.renderedSourceEndpoint()
        const to = edge.renderedTargetEndpoint()
        const midpoint = edge.renderedMidpoint()
        const reachable = (point: Position) => (
          point.x > 12 && point.x < width - 12 && point.y > 12 && point.y < height - 12 &&
          centers.every((center) => Math.abs(center.x - point.x) > nodeWidth + 13 || Math.abs(center.y - point.y) > nodeHeight + 13) &&
          badges.every((center) => Math.hypot(center.x - point.x, center.y - point.y) > 25)
        )
        // Keep counters on their lines and away from clickable cards and other counters.
        const place = [0.5, 0.4, 0.6, 0.3, 0.7, 0.2, 0.8, 0.1, 0.9]
          .map((t) => ({ x: from.x + (to.x - from.x) * t, y: from.y + (to.y - from.y) * t }))
          .find(reachable)
        const point = place ?? midpoint
        badges.push(point)
        badge.style.transform = `translate(${point.x}px, ${point.y}px) translate(-50%, -50%)`
        badge.classList.toggle('graph-edge-count-overlap', !place)
      })
    }
    syncRef.current = sync
    cy.on('render', () => {
      if (!frame) frame = requestAnimationFrame(() => {
        frame = 0
        sync()
      })
    })
    cyRef.current = cy
    // Цвета рёбер берутся из CSS-переменных — при смене темы стили пересчитываются.
    const offTheme = onThemeChange(() => cy.style(buildStyle(!!groupedRef.current)))
    return () => {
      offTheme()
      cancelAnimationFrame(frame)
      cy.destroy()
      groupedLayoutReady.current = false
      syncRef.current = () => {}
      cyRef.current = null
    }
  }, [])

  // Grouped scenes supply their own coordinates.
  const only = chainOnly ? chain : null
  const groupCards = grouped?.groups
  const bundles = grouped?.bundles
  const positions = grouped?.positions
  const regions = grouped?.regions
  const isGrouped = positions !== undefined
  useEffect(() => {
    const cy = cyRef.current
    const overlay = overlayRef.current
    if (!cy || !overlay) return
    const focused = overlay.contains(document.activeElement)
      ? (document.activeElement as HTMLElement).dataset.graphId
      : undefined
    const elements = toElements(graph, only)
    for (const group of groupCards ?? []) elements.push({ data: { id: group.id, group: true } })
    for (const bundle of bundles ?? []) {
      elements.push({ classes: 'bundle', data: {
        id: bundle.id, source: bundle.source, target: bundle.target,
        backward: bundle.backward, fwd: Number(bundle.forward),
      } })
    }
    cy.batch(() => {
      cy.elements().remove()
      cy.add(elements)
      if (positions) cy.nodes().positions((node) => positions.get(node.id()) ?? node.position())
    })
    const anchor = groupAnchor.current
    groupAnchor.current = null
    if (anchor) {
      const header = cy.getElementById(anchor.id)
      if (header.isNode()) {
        const now = header.renderedPosition()
        const pan = cy.pan()
        const dx = anchor.position.x - now.x
        const dy = anchor.position.y - now.y
        const region = regions?.find(({ id }) => id === anchor.id)
        const firstCard = region ? cy.getElementById(region.firstMember) : null
        const overflow = firstCard?.isNode()
          ? Math.max(0, firstCard.renderedPosition().y + GROUPED_CARD_H * cy.zoom() / 2 + dy + 12 - cy.height())
          : 0
        cy.pan({ x: pan.x + dx, y: pan.y + dy - overflow })
      }
    }
    overlay.replaceChildren()
    cardsRef.current.clear()
    badgesRef.current.clear()
    regionsRef.current.clear()
    for (const region of regions ?? []) {
      const area = document.createElement('div')
      area.className = 'graph-group-region'
      area.setAttribute('aria-hidden', 'true')
      area.style.width = `${region.width}px`
      area.style.height = `${region.height}px`
      overlay.appendChild(area)
      regionsRef.current.set(region.id, area)
    }
    const labels = new Map([
      ...graph.nodes.map((node) => [node.slug, node.title] as const),
      ...(groupCards ?? []).map((group) => [group.id, group.title] as const),
    ])
    for (const n of graph.nodes) {
      if (only && !only.has(n.slug)) continue
      const card = createCard(n, isGrouped ? () => onSelectRef.current(n.slug) : undefined)
      card.dataset.graphId = n.slug
      overlay.appendChild(card)
      if (isGrouped) showFullTitle(card, n.title)
      cardsRef.current.set(n.slug, card)
    }
    for (const group of groupCards ?? []) {
      const card = createGroupCard(group, () => groupedRef.current?.onGroup(group.id), () => {
        cy.stop(true, false)
        groupAnchor.current = { id: group.id, position: cy.getElementById(group.id).renderedPosition() }
        groupedRef.current?.onToggleGroup(group.id)
      })
      overlay.appendChild(card)
      showFullTitle(card, group.title)
      cardsRef.current.set(group.id, card)
    }
    for (const bundle of bundles ?? []) {
      const badge = document.createElement('button')
      badge.type = 'button'
      badge.className = 'graph-edge-count'
      badge.dataset.graphId = bundle.id
      badge.textContent = String(bundle.edges.length)
      badge.setAttribute('aria-label', `Показать связи: ${labels.get(bundle.source)} ↔ ${labels.get(bundle.target)} (${bundle.edges.length})`)
      badge.addEventListener('click', () => groupedRef.current?.onBundle(bundle.id))
      badge.addEventListener('focus', () => {
        const bounds = overlay.getBoundingClientRect()
        const rect = badge.getBoundingClientRect()
        if (rect.left >= bounds.left && rect.top >= bounds.top && rect.right <= bounds.right && rect.bottom <= bounds.bottom) return
        const edge = cy.getElementById(bundle.id)
        if (!edge.isEdge()) return
        const point = edge.renderedMidpoint()
        const pan = cy.pan()
        cy.pan({ x: pan.x + cy.width() / 2 - point.x, y: pan.y + cy.height() / 2 - point.y })
        syncRef.current()
      })
      overlay.appendChild(badge)
      badgesRef.current.set(bundle.id, badge)
    }
    let restoringFocus = false
    if (isGrouped) {
      for (const [id, card] of cardsRef.current) card.addEventListener('focusin', (event) => {
        // A pointer click must finish before the card can move away from the pointer.
        if (restoringFocus || !(event.target instanceof HTMLElement) || !event.target.matches(':focus-visible')) return
        const bounds = overlay.getBoundingClientRect()
        const rect = card.getBoundingClientRect()
        if (rect.left < bounds.left || rect.top < bounds.top || rect.right > bounds.right || rect.bottom > bounds.bottom) {
          cy.center(cy.getElementById(id))
          syncRef.current()
        }
      })
    }
    if (!isGrouped || !groupedLayoutReady.current) {
      cy.stop(true, false)
      if (!isGrouped) cy.layout(layoutOptions).run()
      cy.fit(undefined, 40)
      const minimum = groupedRef.current?.minOverviewZoom
      if (minimum && cy.zoom() < minimum && cy.nodes().nonempty()) {
        const { x1, y1 } = cy.nodes().boundingBox({ includeLabels: false })
        cy.viewport({ zoom: minimum, pan: { x: 32 - x1 * minimum, y: 58 - y1 * minimum } })
      }
    }
    groupedLayoutReady.current = isGrouped
    syncRef.current()
    if (focused) {
      restoringFocus = true
      Array.from(overlay.querySelectorAll<HTMLButtonElement>('button[data-graph-id]'))
        .find((button) => button.dataset.graphId === focused)?.focus({ preventScroll: true })
      restoringFocus = false
    }
  }, [graph, only, groupCards, bundles, positions, regions, isGrouped])

  // Подсветка цепочки, выделение и фильтр по типам.
  useEffect(() => {
    const cy = cyRef.current
    if (!cy || isGrouped) return
    cy.batch(() => {
      cy.elements().removeClass('faded in-chain hidden')
      cy.nodes().forEach((n) => {
        const hidden = hiddenTypes.has(n.data('type'))
        const faded = !!chain && !chain.has(n.id())
        if (hidden) n.addClass('hidden')
        if (faded) n.addClass('faded')
        else if (chain) n.addClass('in-chain')
        const card = cardsRef.current.get(n.id())
        card?.classList.toggle('hidden', hidden)
        card?.classList.toggle('faded', faded)
        card?.classList.toggle('selected', n.id() === selected)
      })
      if (chain) {
        cy.edges().forEach((e) => {
          e.addClass(chain.has(e.data('source')) && chain.has(e.data('target')) ? 'in-chain' : 'faded')
        })
      }
    })
    // Без анимации: анимации Cytoscape встают в очередь, и вид «доезжал» бы до цели с задержкой.
    const target = chain ? cy.nodes('.in-chain') : cy.nodes(':visible')
    cy.stop(true, false)
    if (target.nonempty()) {
      cy.fit(target, 48)
      // Маленькую цепочку не раздуваем: крупнее 100% карточки выглядят неестественно.
      if (cy.zoom() > 1) cy.zoom({ level: 1, renderedPosition: { x: cy.width() / 2, y: cy.height() / 2 } })
      if (cy.zoom() === 1) cy.center(target)
    }
  }, [chain, selected, hiddenTypes, graph, only, isGrouped])

  const selectedBundle = grouped?.selectedBundle
  const focusedConnections = grouped?.focusedConnections
  useEffect(() => {
    const cy = cyRef.current
    if (!cy || !isGrouped) return
    cy.batch(() => {
      cy.edges().forEach((edge) => {
        const incident = focusedConnections?.has(edge.id()) ?? false
        edge.toggleClass('focused-link', incident && !edge.hasClass('bundle'))
        edge.toggleClass('active-bundle', edge.id() === selectedBundle || incident && edge.hasClass('bundle'))
        edge.toggleClass('faded', !!selected && !incident && edge.id() !== selectedBundle)
      })
      for (const [id, card] of cardsRef.current) {
        card.classList.toggle('selected', id === selected)
        card.querySelector('.graph-group-select')?.setAttribute('aria-pressed', String(id === selected))
      }
      for (const [id, badge] of badgesRef.current) {
        badge.setAttribute('aria-pressed', String(id === selectedBundle))
        badge.classList.toggle('is-related', focusedConnections?.has(id) ?? false)
        badge.classList.toggle('faded', !!selected && id !== selectedBundle && !focusedConnections?.has(id))
      }
    })
  }, [graph, isGrouped, selected, selectedBundle, focusedConnections, groupCards, bundles])

  // Центрирование на узле по запросу из панели разбора.
  useEffect(() => {
    const cy = cyRef.current
    if (!cy || !focus) return
    const node = cy.getElementById(focus.slug)
    const card = cardsRef.current.get(focus.slug)
    if (node.empty()) return
    cy.stop(true, false)
    cy.animate({ center: { eles: node }, zoom: Math.max(cy.zoom(), isGrouped ? 0.8 : 1) }, { duration: 300 })
    card?.classList.add('flash')
    const t = setTimeout(() => card?.classList.remove('flash'), 1200)
    return () => clearTimeout(t)
  }, [focus, isGrouped])

  const zoomBy = (factor: number) => {
    const cy = cyRef.current
    if (!cy) return
    cy.stop(true, false)
    cy.animate(
      { zoom: { level: cy.zoom() * factor, renderedPosition: { x: cy.width() / 2, y: cy.height() / 2 } } },
      { duration: 200 },
    )
  }

  return (
    <div className="graph">
      <div className="graph-canvas" ref={containerRef} />
      <div className={isGrouped ? 'graph-overlay graph-overlay-interactive' : 'graph-overlay'} ref={overlayRef} aria-hidden={!isGrouped} />
      {edge && <aside className="map-edge" aria-label="Подробности связи">
        <button className="icon-button" aria-label="Закрыть связь" onClick={() => setActiveEdge(null)}>×</button>
        <strong>{graph.nodes.find(n => n.slug === edge.from)?.title} → {edgeTypes[edge.type].label} → {graph.nodes.find(n => n.slug === edge.to)?.title}</strong>
        {edge.origin === 'inferred' && <p>Предположение ИИ</p>}
        {edge.description && <p>{edge.description}</p>}
        {!!edge.sources?.length && <Evidence sources={edge.sources} graphId={sourceId} slug={edge.from} edge={edge} />}
      </aside>}
      <div className="zoom-control">
        <button onClick={() => zoomBy(1 / 1.25)} aria-label="Уменьшить">
          <Icon src={icons.minus} size={15} />
        </button>
        <span className="zoom-value">{Math.round(zoom * 100)}%</span>
        <button onClick={() => zoomBy(1.25)} aria-label="Увеличить">
          <Icon src={icons.plus} size={15} />
        </button>
        <span className="zoom-divider" />
        <button onClick={() => {
          const cy = cyRef.current
          if (!cy) return
          const nodes = cy.nodes(':visible')
          if (grouped) {
            cy.stop(true, false)
            cy.fit(nodes, 40)
          } else {
            cy.animate({ fit: { eles: nodes, padding: 40 } }, { duration: 300 })
          }
        }} aria-label={grouped ? 'Вписать граф в экран' : 'Показать весь граф'}>
          <Icon src={icons.maximize} size={15} />
        </button>
      </div>
    </div>
  )
}
