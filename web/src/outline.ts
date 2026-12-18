import type { Graph, GraphNode } from './api'
import { nodeLabel, nodeTypes } from './meta'

export interface Branch {
  id: string
  title: string
  groups: Branch[]
  nodes: GraphNode[]
  count: number
}

function branch(id: string, title: string): Branch {
  return { id, title, groups: [], nodes: [], count: 0 }
}

// Only paths determine ownership. Cross-references never duplicate a concept in the tree.
export function buildOutline(graph: Graph) {
  const root = branch('root', '')
  const titles = new Map(graph.nodes.map(n => [n.slug, n.title]))
  const parents = new Map<string, string>()
  for (const e of graph.edges) {
    if (e.type === 'part_of' && e.origin !== 'inferred' && !parents.has(e.from)) parents.set(e.from, e.to)
  }
  const sections = new Set(graph.nodes.map(n => n.section).filter(Boolean))
  for (const n of graph.nodes) {
    let path = n.outline?.path ?? []
    if (!path.length) {
      const seen = new Set([n.slug])
      let parent = parents.get(n.slug)
      const ancestors: string[] = []
      while (parent && !seen.has(parent) && ancestors.length < 10) {
        seen.add(parent)
        ancestors.unshift(titles.get(parent) ?? parent)
        parent = parents.get(parent)
      }
      const fallback = n.outline?.scope || (sections.size > 1 && n.section) ||
        (n.outline?.kind ? nodeLabel(n) : nodeTypes[n.type].plural)
      path = ancestors.length ? ancestors : [fallback]
    }
    let current = root
    for (const title of path) {
      let next = current.groups.find(item => item.title.toLowerCase() === title.toLowerCase())
      if (!next) {
        next = branch(current.id + '.' + current.groups.length, title)
        current.groups.push(next)
      }
      current = next
      current.count++
    }
    current.nodes.push(n)
  }
  // Replace generic category headings with a preview of the actual subject.
  const generic = /^(поняти[ея]|определени[ея]|закон[ы]?|формул[аы]|величин[аы]|явлени[ея]|процесс[ы]?|обозначени[ея]|единиц[аы] измерения|разделы? [0-9–-]+)$/iu
  for (const group of root.groups) {
    if (!generic.test(group.title) || group.nodes[0]?.outline?.profile !== 'study') continue
    const first = group.nodes[0].title
    const preview = group.count > 1 ? first + ' и ещё ' + (group.count - 1) : first
    if (!root.groups.some(other => other !== group && other.title === preview)) group.title = preview
  }
  // Split dense leaf lists by meaning first, then by document order.
  function divide(item: Branch) {
    for (const child of item.groups) divide(child)
    if (item.nodes.length <= 14) return
    const buckets = new Map<string, GraphNode[]>()
    for (const node of item.nodes) {
      const key = node.outline?.kind ? nodeLabel(node) : nodeTypes[node.type].plural
      const bucket = buckets.get(key) ?? []
      bucket.push(node)
      buckets.set(key, bucket)
    }
    for (const [label, nodes] of buckets) {
      for (let i = 0; i < nodes.length; i += 14) {
        const range = nodes.length > 14 ? ' · ' + (i + 1) + '–' + Math.min(i + 14, nodes.length) : ''
        const section = branch(item.id + '.' + item.groups.length, label + range)
        section.nodes = nodes.slice(i, i + 14)
        section.count = section.nodes.length
        item.groups.push(section)
      }
    }
    item.nodes = []
  }
  divide(root)

  const paths = new Map<string, Branch[]>()
  function index(item: Branch, path: Branch[]) {
    for (const node of item.nodes) paths.set(node.slug, path)
    for (const group of item.groups) index(group, [...path, group])
  }
  index(root, [])
  return { root, paths }
}
