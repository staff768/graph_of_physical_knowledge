import { useEffect, useMemo, useRef, useState } from 'react'
import type { Position } from 'cytoscape'
import type { Graph, GraphData, GraphEdge, NodeType } from '../api'
import { edgeId, loadGraphPartition, projectGroups, type GraphGroup, type GraphPartition } from '../graphGroups'
import { Evidence } from './ConceptPanel'
import { edgeTypes } from '../meta'
import { useMediaQuery } from '../hooks'
import { GROUPED_CARD_H, GROUPED_CARD_W, layoutPositions } from '../graphLayout'
import { GraphView } from './GraphView'

interface Props {
  graph: GraphData
  visibleGraph: Graph
  selected: string | null
  hiddenTypes: Set<NodeType>
  chain: Set<string> | null
  chainOnly: boolean
  focus: { slug: string; seq: number } | null
  onSelect: (slug: string | null) => void
}

interface Box {
  x: number
  y: number
  width: number
  height: number
}

const noHiddenTypes = new Set<NodeType>()

function overviewLayout(graph: Graph, partition: GraphPartition, mobile: boolean) {
  const overview = projectGroups(graph, partition, new Set(), null, noHiddenTypes, { allConnections: true })
  const ids = [...overview.groups.map((group) => group.id), ...overview.graph.nodes.map((node) => node.slug)]
  const edges = [
    ...overview.graph.edges.map((edge) => ({ source: edge.from, target: edge.to })),
    ...overview.bundles.map((bundle) => bundle.forward
      ? { source: bundle.source, target: bundle.target }
      : { source: bundle.target, target: bundle.source }),
  ]
  const ranks = layoutPositions(ids, edges, true)
  const ordered = [...ids].sort((a, b) => ranks.get(a)!.x - ranks.get(b)!.x || ranks.get(a)!.y - ranks.get(b)!.y)
  const columns = Math.max(1, Math.min(mobile ? 2 : 4, Math.ceil(Math.sqrt(ids.length))))
  const step = mobile ? { x: 410, y: 210 } : { x: 490, y: 240 }
  return new Map(ordered.map((id, index) => {
    const row = Math.floor(index / columns)
    const col = index % columns
    // Alternate row directions so adjacent ranks stay close at each turn.
    return [id, { x: (row % 2 ? columns - 1 - col : col) * step.x, y: row * step.y }]
  }))
}

function memberOrder(graph: Graph, partition: GraphPartition) {
  const edgesByGroup = new Map<string, { source: string; target: string }[]>()
  for (const edge of graph.edges) {
    const group = partition.byNode.get(edge.from)
    if (!group || group !== partition.byNode.get(edge.to)) continue
    const edges = edgesByGroup.get(group.id) ?? []
    edges.push({ source: edge.from, target: edge.to })
    edgesByGroup.set(group.id, edges)
  }
  const ordered = new Map<string, GraphGroup>()
  for (const group of partition.groups) {
    const ids = group.nodes.map((node) => node.slug)
    if (ids.length === 1) {
      ordered.set(ids[0], group)
      continue
    }
    const ranks = layoutPositions(ids, edgesByGroup.get(group.id) ?? [], true)
    ordered.set(group.id, { ...group, nodes: [...group.nodes].sort((a, b) => {
      const first = ranks.get(a.slug)!
      const second = ranks.get(b.slug)!
      return first.x - second.x || first.y - second.y || a.slug.localeCompare(b.slug)
    }) })
  }
  return ordered
}

function compactLayout(
  anchors: ReadonlyMap<string, Position>, ordered: ReadonlyMap<string, GraphGroup>,
  expanded: ReadonlySet<string>, hiddenTypes: ReadonlySet<NodeType>, mobile: boolean,
) {
  const positions = new Map<string, Position>()
  const regions: (Box & { id: string; firstMember: string })[] = []
  const occupied = new Map<string, Box>()
  const halfWidth = GROUPED_CARD_W / 2
  const halfHeight = GROUPED_CARD_H / 2
  const clearance = 32
  const padding = 12
  const columnStep = GROUPED_CARD_W + 64
  const rowStep = GROUPED_CARD_H + 56
  const entries = [...anchors].sort(([, a], [, b]) => a.y - b.y || a.x - b.x)
  const lastColumn = Math.max(0, ...entries.map(([, anchor]) => anchor.x))
  for (const [id, anchor] of entries) {
    const group = ordered.get(id)!
    const members = group.nodes.filter((node) => !hiddenTypes.has(node.type))
    if (members.length === 0) continue
    const open = expanded.has(id)
    const columns = mobile ? 1 : Math.min(2, members.length)
    const rowCount = Math.ceil(members.length / columns)
    // Keep the first card aligned with the header, and keep the last column within the grid.
    const offsetX = open && columns === 2 ? columnStep : 0
    const direction = anchor.x === lastColumn && lastColumn > 0 ? -1 : 1
    const left = anchor.x - halfWidth - (open ? padding : 0) + Math.min(0, direction * offsetX)
    const width = GROUPED_CARD_W + offsetX + (open ? 2 * padding : 0)
    let top = anchor.y - halfHeight
    for (const box of occupied.values()) {
      if (left < box.x + box.width && left + width > box.x) {
        top = Math.max(top, box.y + box.height + clearance)
      }
    }
    positions.set(id, { x: anchor.x, y: top + halfHeight })
    let bottom = top + GROUPED_CARD_H
    if (open) {
      const memberTop = bottom + clearance
      const height = GROUPED_CARD_H + (rowCount - 1) * rowStep + 2 * padding
      regions.push({ id, firstMember: members[0].slug, x: left, y: memberTop - padding, width, height })
      members.forEach((node, index) => {
        positions.set(node.slug, {
          x: anchor.x + (index % columns) * columnStep * direction,
          y: memberTop + halfHeight + Math.floor(index / columns) * rowStep,
        })
      })
      bottom = memberTop - padding + height
    }
    // Later blocks with the same horizontal footprint start below this one.
    occupied.set(`${left}:${width}`, { x: left, y: top, width, height: bottom - top })
  }
  return { positions, regions }
}

type RelationList = { kind: 'bundle' | 'node' | 'group'; id: string }

export function GroupedGraphView(props: Props) {
  const { graph } = props
  const [loaded, setLoaded] = useState<{ graph: GraphData; partition: GraphPartition | null } | null>(null)
  useEffect(() => {
    let current = true
    loadGraphPartition(graph, graph.meta.id, graph.revision).then(
      (partition) => { if (current) setLoaded({ graph, partition }) },
      () => { if (current) setLoaded({ graph, partition: null }) },
    )
    return () => { current = false }
  }, [graph])
  if (loaded?.graph !== graph) return <div className="placeholder" role="status">Группирую вершины…</div>
  if (!loaded.partition) return <div className="placeholder" role="alert">Не удалось сгруппировать вершины.</div>
  return <GroupedScene key={graph.revision} {...props} partition={loaded.partition} />
}

function GroupedScene({ graph, visibleGraph, selected, hiddenTypes, chain, chainOnly, focus, onSelect, partition }: Props & { partition: GraphPartition }) {
  const mobile = useMediaQuery('(max-width: 680px)')
  const anchors = useMemo(() => overviewLayout(graph, partition, mobile), [graph, partition, mobile])
  const ordered = useMemo(() => memberOrder(graph, partition), [graph, partition])
  const bySlug = useMemo(() => new Map(graph.nodes.map((node) => [node.slug, node])), [graph])
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  const { positions, regions } = useMemo(
    () => compactLayout(anchors, ordered, expanded, hiddenTypes, mobile),
    [anchors, ordered, expanded, hiddenTypes, mobile],
  )
  const [selectedGroupId, setSelectedGroupId] = useState<string | null>(null)
  const [allConnections, setAllConnections] = useState(false)
  const [focusRequest, setFocusRequest] = useState<Props['focus']>(null)
  const [relationList, setRelationList] = useState<RelationList | null>(null)
  const listHeading = useRef<HTMLHeadingElement>(null)
  const relationTrigger = useRef<HTMLElement | null>(null)
  const directTrigger = useRef<HTMLButtonElement>(null)
  const selectedGroup = selected ? partition.byNode.get(selected) : undefined

  // Direct links, search and navigation from the concept panel all select a real node.
  useEffect(() => {
    if (!selected || !selectedGroup) return
    const frame = requestAnimationFrame(() => {
      setSelectedGroupId(null)
      if (selectedGroup.nodes.length > 1) setExpanded((current) => new Set(current).add(selectedGroup.id))
      setFocusRequest((previous) => ({ slug: selected, seq: (previous?.seq ?? 0) + 1 }))
      setRelationList((current) => current?.kind === 'node' ? { kind: 'node', id: selected } : null)
    })
    return () => cancelAnimationFrame(frame)
  }, [selected, selectedGroup])

  useEffect(() => {
    if (!focus) return
    const group = partition.byNode.get(focus.slug)
    const frame = requestAnimationFrame(() => {
      if (group && group.nodes.length > 1) setExpanded((current) => new Set(current).add(group.id))
      setFocusRequest((previous) => ({ slug: focus.slug, seq: (previous?.seq ?? 0) + 1 }))
    })
    return () => cancelAnimationFrame(frame)
  }, [focus, partition])

  const selectedNode = selected ? bySlug.get(selected) : undefined
  const realSelection = selectedNode && !hiddenTypes.has(selectedNode.type) ? selectedNode.slug : null
  const visibleGroupId = selectedGroupId && !realSelection &&
    partition.groups.find((group) => group.id === selectedGroupId)?.nodes.some((node) => !hiddenTypes.has(node.type))
    ? selectedGroupId : null
  const scene = useMemo(() => projectGroups(visibleGraph, partition, expanded, realSelection, hiddenTypes, {
    selectedGroup: visibleGroupId, allConnections,
  }), [visibleGraph, partition, expanded, realSelection, hiddenTypes, visibleGroupId, allConnections])

  const toggleGroup = (id: string) => {
    const next = new Set(expanded)
    if (next.delete(id)) {
      if (selectedGroup?.id === id) onSelect(null)
    } else {
      next.add(id)
    }
    setRelationList(null)
    setExpanded(next)
  }

  const selectGroup = (id: string) => {
    setSelectedGroupId((previous) => previous === id ? null : id)
    setRelationList(null)
    onSelect(null)
  }

  const selectNode = (slug: string | null) => {
    setSelectedGroupId(null)
    if (!slug) setRelationList(null)
    onSelect(slug)
  }

  const openRelationList = (next: RelationList) => {
    relationTrigger.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    setRelationList(next)
  }

  const closeRelationList = () => {
    setRelationList(null)
    requestAnimationFrame(() => {
      const trigger = relationTrigger.current
      const target = trigger?.isConnected ? trigger : directTrigger.current
      target?.focus({ preventScroll: true })
    })
  }

  const bundle = relationList?.kind === 'bundle' ? scene.bundles.find((item) => item.id === relationList.id) : undefined
  const focusedId = realSelection ?? visibleGroupId
  const relationships = bundle?.edges ?? (
    relationList?.kind !== 'bundle' && relationList?.id === focusedId && scene.focus.length ? scene.focus : null
  )
  const panelOpen = !!relationships
  useEffect(() => {
    if (panelOpen) listHeading.current?.focus({ preventScroll: true })
  }, [panelOpen, relationList])

  if (chainOnly) {
    return <GraphView sourceId={graph.meta.canRename ? graph.meta.id : undefined} key="chain" graph={visibleGraph} selected={selected} chain={chain} chainOnly hiddenTypes={hiddenTypes} focus={focus} onSelect={selectNode} />
  }

  return (
    <>
      <GraphView
        sourceId={graph.meta.canRename ? graph.meta.id : undefined}
        key="groups"
        graph={scene.graph}
        chain={null}
        chainOnly={false}
        selected={focusedId}
        hiddenTypes={hiddenTypes}
        focus={focusRequest}
        onSelect={selectNode}
        grouped={{
          groups: scene.groups,
          bundles: scene.bundles,
          positions,
          regions,
          selectedBundle: bundle?.id ?? null,
          focusedConnections: scene.focusedConnections,
          minOverviewZoom: mobile ? 0.72 : 0.85,
          onGroup: selectGroup,
          onToggleGroup: toggleGroup,
          onBundle: (id) => openRelationList({ kind: 'bundle', id }),
        }}
      />
      <button type="button" className="graph-connections-toggle" aria-pressed={allConnections} onClick={() => {
        setAllConnections((previous) => !previous)
        setRelationList(null)
      }}>
        {allConnections ? 'Только основные' : 'Все связи'}
      </button>
      {focusedId && !relationships && scene.focus.length > 0 && (
        <button type="button" ref={directTrigger} className="graph-relation-trigger" onClick={() => openRelationList({
          kind: visibleGroupId ? 'group' : 'node', id: focusedId,
        })}>
          {visibleGroupId ? 'Связи группы' : 'Прямые связи'} ({scene.focus.length})
        </button>
      )}
      {relationships && (
        <aside className="graph-relations" aria-labelledby="graph-relations-title" onKeyDown={(event) => {
          if (event.key === 'Escape') closeRelationList()
        }}>
          <div className="graph-relations-header">
            <h3 id="graph-relations-title" ref={listHeading} tabIndex={-1}>
              {bundle ? 'Связи на линии' : visibleGroupId ? 'Связи группы' : 'Прямые связи'} ({relationships.length})
            </h3>
            <button type="button" onClick={closeRelationList} aria-label="Закрыть список связей">×</button>
          </div>
          <ul>
            {relationships.map((edge) => <RelationRow key={edgeId(edge)} edge={edge} graphId={graph.meta.canRename ? graph.meta.id : undefined} nodes={bySlug} onSelect={selectNode} />)}
          </ul>
        </aside>
      )}
    </>
  )
}

function RelationRow({ edge, nodes, onSelect, graphId }: {
  graphId?: string
  edge: GraphEdge
  nodes: Map<string, Graph['nodes'][number]>
  onSelect: (slug: string) => void
}) {
  return (
    <li>
      <button type="button" onClick={() => onSelect(edge.from)}>{nodes.get(edge.from)?.title ?? edge.from}</button>
      <span className="relation-direction"> → {edgeTypes[edge.type].label} → </span>
      <button type="button" onClick={() => onSelect(edge.to)}>{nodes.get(edge.to)?.title ?? edge.to}</button>
      {edge.description && <p>{edge.description}</p>}
      {!!edge.sources?.length && <details className="citations"><summary>Источник связи · {edge.sources.length}</summary>
        <Evidence sources={edge.sources} graphId={graphId} slug={edge.from} edge={edge} />
      </details>}
    </li>
  )
}
