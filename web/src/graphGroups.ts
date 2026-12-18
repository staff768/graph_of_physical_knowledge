import { UndirectedGraph } from 'graphology'
import louvain from 'graphology-communities-louvain'
import type { Graph, GraphEdge, GraphNode, NodeType } from './api'

export interface GraphGroup {
  id: string
  title: string
  nodes: GraphNode[]
}

export interface EdgeBundle {
  id: string
  source: string
  target: string
  forward: boolean
  backward: boolean
  edges: GraphEdge[]
}

export function edgeId(edge: GraphEdge) {
  return `${edge.from}->${edge.to}:${edge.type}`
}

function weight(edge: GraphEdge) {
  return edge.origin === 'inferred' ? 1 : 2
}

type Membership = { center: string; members: string[] }[]

function partitionMembership(graph: Graph): Membership {
  const network = new UndirectedGraph({ allowSelfLoops: false })
  const nodes = [...graph.nodes].sort((a, b) => a.slug.localeCompare(b.slug))
  for (const node of nodes) network.addNode(node.slug)
  for (const edge of [...graph.edges].sort((a, b) => edgeId(a).localeCompare(edgeId(b)))) {
    if (edge.from === edge.to || !network.hasNode(edge.from) || !network.hasNode(edge.to)) continue
    const existing = network.edge(edge.from, edge.to)
    if (existing === undefined) network.addEdge(edge.from, edge.to, { weight: weight(edge) })
    else network.updateEdgeAttribute(existing, 'weight', (value: number) => value + weight(edge))
  }

  const communities = louvain(network, { getEdgeWeight: 'weight', randomWalk: false })
  const byCommunity = new Map<number, GraphNode[]>()
  for (const node of nodes) {
    const community = communities[node.slug]
    const members = byCommunity.get(community) ?? []
    members.push(node)
    byCommunity.set(community, members)
  }
  return Array.from(byCommunity.values(), (members) => {
    // Sorted members break ties consistently when choosing a label.
    let central = members[0]
    let best = -1
    for (const node of members) {
      let degree = 0
      network.forEachNeighbor(node.slug, (neighbor) => {
        if (communities[neighbor] === communities[node.slug]) degree += network.getEdgeAttribute(node.slug, neighbor, 'weight')
      })
      if (degree > best) {
        central = node
        best = degree
      }
    }
    return { center: central.slug, members: members.map((node) => node.slug) }
  })
}

export interface GraphPartition {
  groups: GraphGroup[]
  byNode: Map<string, GraphGroup>
}

const partitionStore = 'partitions'
const algorithmVersion = 1
const partitionRequests = new Map<string, Promise<Membership>>()
let database: Promise<IDBDatabase> | undefined

function openPartitionDatabase() {
  database ??= new Promise<IDBDatabase>((resolve, reject) => {
    const request = indexedDB.open('physgraph-groups', 1)
    request.onupgradeneeded = () => request.result.createObjectStore(partitionStore)
    request.onsuccess = () => {
      const connection = request.result
      connection.onversionchange = () => { connection.close(); database = undefined }
      resolve(connection)
    }
    request.onerror = () => reject(request.error)
  })
  return database
}

async function persistedMembership(graph: Graph, key: string): Promise<Membership> {
  let membership: Membership | undefined
  try {
    const connection = await openPartitionDatabase()
    return await new Promise<Membership>((resolve, reject) => {
      // Read and compute under the same read/write transaction. IndexedDB serializes
      // transactions on this store across tabs, including when both miss at once.
      const transaction = connection.transaction(partitionStore, 'readwrite')
      const store = transaction.objectStore(partitionStore)
      const request = store.get(key)
      request.onsuccess = () => {
        if (request.result) {
          membership = request.result as Membership
          return
        }
        try {
          membership = partitionMembership(graph)
          store.put(membership, key)
        } catch (error) {
          reject(error)
          transaction.abort()
        }
      }
      transaction.oncomplete = () => resolve(membership!)
      transaction.onabort = () => reject(transaction.error)
    })
  } catch {
    // The feature stays usable when a browser blocks storage or runs out of space.
    return membership ?? partitionMembership(graph)
  }
}

export function loadGraphPartition(graph: Graph, id: string, revision: string): Promise<GraphPartition> {
  const key = JSON.stringify([algorithmVersion, id, revision])
  // Share an in-flight calculation and keep a session fallback if storage is unavailable.
  let pending = partitionRequests.get(key)
  if (!pending) {
    pending = persistedMembership(graph, key)
    partitionRequests.set(key, pending)
    pending.catch(() => partitionRequests.delete(key))
  }
  return pending.then((membership) => {
    const nodes = new Map(graph.nodes.map((node) => [node.slug, node]))
    const groups = membership.map(({ center, members }) => ({
      id: `group:${members[0]}`, title: nodes.get(center)!.title, nodes: members.map((id) => nodes.get(id)!),
    }))
    const byNode = new Map<string, GraphGroup>()
    for (const group of groups) for (const node of group.nodes) byNode.set(node.slug, group)
    return { groups, byNode }
  })
}

function strongestConnections(connections: { id: string; from: string; to: string; weight: number }[]) {
  // A maximum-weight spanning forest keeps a visible connection path in each component.
  const parents = new Map<string, string>()
  function root(slug: string): string {
    let current = slug
    while (parents.has(current)) current = parents.get(current)!
    while (slug !== current) {
      const next = parents.get(slug)!
      parents.set(slug, current)
      slug = next
    }
    return current
  }
  const result = new Set<string>()
  for (const { id, from, to } of connections.sort((a, b) => b.weight - a.weight || a.id.localeCompare(b.id))) {
    const start = root(from)
    const end = root(to)
    if (start === end) continue
    parents.set(start, end)
    result.add(id)
  }
  return result
}

export function projectGroups(
  graph: Graph,
  partition: GraphPartition,
  expanded: ReadonlySet<string>,
  selected: string | null,
  hiddenTypes: ReadonlySet<NodeType>,
  { selectedGroup = null, allConnections = false }: { selectedGroup?: string | null; allConnections?: boolean } = {},
) {
  const visible = new Set<string>()
  const endpoint = new Map<string, string>()
  const groups: (GraphGroup & { count: number; expanded: boolean })[] = []
  const nodes: GraphNode[] = []
  for (const group of partition.groups) {
    const members = group.nodes.filter((node) => !hiddenTypes.has(node.type))
    if (members.length === 0) continue
    const open = expanded.has(group.id)
    if (group.nodes.length > 1) groups.push({ ...group, count: members.length, expanded: open })
    for (const node of members) {
      visible.add(node.slug)
      const id = open || group.nodes.length === 1 ? node.slug : group.id
      endpoint.set(node.slug, id)
      if (id === node.slug) nodes.push(node)
    }
  }

  const bundles = new Map<string, EdgeBundle>()
  const internal: GraphEdge[] = []
  const direct: GraphEdge[] = []
  const focus: GraphEdge[] = []
  const focusedConnections = new Set<string>()
  for (const edge of graph.edges) {
    if (!visible.has(edge.from) || !visible.has(edge.to)) continue
    const source = endpoint.get(edge.from)!
    const target = endpoint.get(edge.to)!
    const fromGroup = partition.byNode.get(edge.from)!.id
    const toGroup = partition.byNode.get(edge.to)!.id
    const touchesSelection = edge.from === selected || edge.to === selected ||
      (fromGroup !== toGroup && (fromGroup === selectedGroup || toGroup === selectedGroup))
    if (touchesSelection) focus.push(edge)
    if (source === target) continue
    if (source === edge.from && target === edge.to) {
      if (fromGroup === toGroup) internal.push(edge)
      else direct.push(edge)
      if (touchesSelection) focusedConnections.add(edgeId(edge))
      continue
    }
    const [first, second] = source < target ? [source, target] : [target, source]
    const id = `bundle:${first}|${second}`
    const bundle = bundles.get(id) ?? { id, source: first, target: second, forward: false, backward: false, edges: [] }
    if (source === first) bundle.forward = true
    else bundle.backward = true
    bundle.edges.push(edge)
    bundles.set(id, bundle)
    if (touchesSelection) focusedConnections.add(id)
  }
  const internalForest = strongestConnections(internal.map((edge) => ({ ...edge, id: edgeId(edge), weight: weight(edge) })))
  const overviewForest = allConnections ? null : strongestConnections([
    ...direct.map((edge) => ({ ...edge, id: edgeId(edge), weight: weight(edge) })),
    ...Array.from(bundles.values(), (bundle) => ({
      id: bundle.id, from: bundle.source, to: bundle.target,
      weight: bundle.edges.reduce((total, edge) => total + weight(edge), 0),
    })),
  ])
  const showConnection = (id: string, from: string, to: string) => !overviewForest || overviewForest.has(id) ||
    focusedConnections.has(id) || expanded.has(partition.byNode.get(from)?.id ?? '') ||
    expanded.has(partition.byNode.get(to)?.id ?? '')
  const edges = [
    ...direct.filter((edge) => showConnection(edgeId(edge), edge.from, edge.to)),
    ...internal.filter((edge) => internalForest.has(edgeId(edge)) || focusedConnections.has(edgeId(edge))),
  ]
  return {
    graph: { nodes, edges }, groups, focus, focusedConnections,
    bundles: [...bundles.values()].filter((bundle) => showConnection(bundle.id, bundle.source, bundle.target)),
  }
}
