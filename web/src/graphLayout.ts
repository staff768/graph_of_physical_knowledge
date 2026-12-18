import cytoscape from 'cytoscape'
import dagre from 'cytoscape-dagre'

cytoscape.use(dagre)

export const CARD_W = 216
export const CARD_H = 64
export const GROUPED_CARD_W = 320
export const GROUPED_CARD_H = 112

const dagreOptions = {
  name: 'dagre',
  rankDir: 'LR',
  nodeSep: 22,
  rankSep: 110,
  edgeSep: 10,
  animate: false,
}

export const layoutOptions = dagreOptions as cytoscape.LayoutOptions
const groupedLayoutOptions = { ...dagreOptions, nodeSep: 86, rankSep: 170 } as cytoscape.LayoutOptions

export function layoutPositions(ids: string[], edges: { source: string; target: string }[], grouped = false) {
  const cy = cytoscape({
    headless: true,
    styleEnabled: true,
    style: [{ selector: 'node', style: { width: grouped ? GROUPED_CARD_W : CARD_W, height: grouped ? GROUPED_CARD_H : CARD_H } }],
    elements: [
      ...ids.map((id) => ({ data: { id } })),
      ...edges.map((edge, index) => ({ data: { ...edge, id: `layout:${index}` } })),
    ],
  })
  try {
    cy.layout(grouped ? groupedLayoutOptions : layoutOptions).run()
    return new Map(cy.nodes().map((node) => [node.id(), { ...node.position() }]))
  } finally {
    cy.destroy()
  }
}

