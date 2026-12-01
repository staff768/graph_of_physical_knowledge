import { useEffect, useId, useRef, useState, type SubmitEvent } from 'react'
import { api, ApiError, type EdgeType, type Graph, type GraphData, type GraphEdge, type GraphNode, type NodeType } from '../api'
import { edgeTypes, nodeTypeOrder, nodeTypes } from '../meta'

const nodeFields = [
  ['title', 'Название'],
  ['section', 'Раздел'],
  ['summary', 'Краткое описание'],
  ['formula', 'Формула (LaTeX)'],
  ['unit', 'Единица измерения'],
  ['body', 'Подробное описание'],
  ['example', 'Пример'],
] as const

export function GraphEditor({ graph, selected, onClose, onSaved }: {
  graph: GraphData
  selected: string | null
  onClose: (refresh: boolean) => void
  onSaved: (id: string, draft: Graph) => void
}) {
  const dialogRef = useRef<HTMLDialogElement>(null)
  const headingId = useId()
  const [draft, setDraft] = useState<Graph>({ nodes: graph.nodes ?? [], edges: graph.edges ?? [] })
  const [section, setSection] = useState<'nodes' | 'edges'>('nodes')
  const [slug, setSlug] = useState(draft.nodes.find((item) => item.slug === selected)?.slug ?? draft.nodes[0]?.slug ?? '')
  const [edgeIndex, setEdgeIndex] = useState(0)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [conflict, setConflict] = useState(false)
  const node = draft.nodes.find((item) => item.slug === slug)
  const edge = draft.edges[edgeIndex]
  const copy = !graph.meta.canRename
  const titles = new Map(draft.nodes.map((item) => [item.slug, item.title || 'Без названия']))

  useEffect(() => {
    const dialog = dialogRef.current
    dialog?.showModal()
    return () => dialog?.close()
  }, [])

  const addNode = () => {
    const suffix = crypto.getRandomValues(new Uint32Array(2)).join('-')
    const newNode: GraphNode = { slug: `node-${suffix}`, type: 'quantity', title: '', section: graph.meta.section, summary: '' }
    setDraft({ ...draft, nodes: [...draft.nodes, newNode] })
    setSlug(newNode.slug)
  }

  const updateNode = (change: Partial<GraphNode>) => {
    setDraft({ ...draft, nodes: draft.nodes.map((item) => item.slug === slug ? { ...item, ...change } : item) })
  }

  const removeNode = () => {
    const nodes = draft.nodes.filter((item) => item.slug !== slug)
    const edges = draft.edges.filter((item) => item.from !== slug && item.to !== slug)
    setDraft({ nodes, edges })
    setSlug(nodes[0]?.slug ?? '')
    setEdgeIndex(0)
  }

  const addEdge = () => {
    setEdgeIndex(draft.edges.length)
    setDraft({ ...draft, edges: [...draft.edges, { from: '', to: '', type: 'explains' }] })
  }

  const updateEdge = (change: Partial<GraphEdge>) => {
    setDraft({ ...draft, edges: draft.edges.map((item, index) => index === edgeIndex ? { ...item, ...change } : item) })
  }

  const removeEdge = () => {
    setDraft({ ...draft, edges: draft.edges.filter((_, index) => index !== edgeIndex) })
    setEdgeIndex(Math.max(0, edgeIndex - 1))
  }

  const save = async (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (busy || conflict) return
    const unnamed = draft.nodes.find((item) => !item.title.trim())
    if (unnamed) {
      setSection('nodes')
      setSlug(unnamed.slug)
      setError('Введите название понятия.')
      return
    }
    const incomplete = draft.edges.findIndex((item) => !item.from || !item.to)
    if (incomplete >= 0) {
      setSection('edges')
      setEdgeIndex(incomplete)
      setError('Выберите основание и следствие для связи.')
      return
    }
    setBusy(true)
    setError('')
    try {
      onSaved(await api.saveGraphEdit(graph.meta.id, draft, graph.revision, copy), draft)
    } catch (err) {
      setConflict(err instanceof ApiError && err.status === 409)
      setError(err instanceof Error ? err.message : 'Не удалось сохранить граф.')
      setBusy(false)
    }
  }

  return (
    <dialog
      ref={dialogRef}
      className="modal rename-dialog graph-editor"
      aria-labelledby={headingId}
      onCancel={(event) => {
        event.preventDefault()
        if (!busy) onClose(conflict)
      }}
    >
      <h2 id={headingId} className="modal-title">{copy ? 'Редактировать копию' : 'Редактировать граф'}</h2>
      {copy && <p className="modal-text">После сохранения копия появится в «Моих графах».</p>}
      <form className="rename-form" onSubmit={save}>
        <fieldset className="graph-editor-fields" disabled={busy}>
          <div className="view-tabs">
            <button type="button" aria-pressed={section === 'nodes'} className={section === 'nodes' ? 'active' : ''} onClick={() => setSection('nodes')}>Понятия</button>
            <button type="button" aria-pressed={section === 'edges'} className={section === 'edges' ? 'active' : ''} onClick={() => setSection('edges')}>Связи</button>
          </div>
          {section === 'nodes' ? (
            <>
              <div className="graph-editor-picker">
                <label className="rename-field">Понятие
                  <select value={slug} onChange={(event) => setSlug(event.target.value)} disabled={!draft.nodes.length}>
                    {!draft.nodes.length && <option value="">Нет понятий</option>}
                    {draft.nodes.map((item) => <option key={item.slug} value={item.slug}>{titles.get(item.slug)}</option>)}
                  </select>
                </label>
                <button className="button" type="button" onClick={addNode}>Добавить понятие</button>
              </div>
              {node && (
                <>
                  <label className="rename-field">Тип понятия
                    <select value={node.type} onChange={(event) => updateNode({ type: event.target.value as NodeType })}>
                      {nodeTypeOrder.map((type) => <option key={type} value={type}>{nodeTypes[type].label}</option>)}
                    </select>
                  </label>
                  {nodeFields.map(([field, label]) => (
                    <label className="rename-field" key={field}>{label}
                      {field === 'body' || field === 'example' || field === 'summary'
                        ? <textarea value={node[field] ?? ''} onChange={(event) => updateNode({ [field]: event.target.value })} />
                        : <input value={node[field] ?? ''} onChange={(event) => updateNode({ [field]: event.target.value })} />}
                    </label>
                  ))}
                  <button className="button" type="button" onClick={removeNode}>Удалить понятие и его связи</button>
                </>
              )}
            </>
          ) : (
            <>
              <div className="graph-editor-picker">
                <label className="rename-field">Связь
                  <select value={edge ? edgeIndex : ''} onChange={(event) => setEdgeIndex(Number(event.target.value))} disabled={!draft.edges.length}>
                    {!draft.edges.length && <option value="">Нет связей</option>}
                    {draft.edges.map((item, index) => (
                      <option key={index} value={index}>
                        {titles.get(item.from) ?? '…'} → {titles.get(item.to) ?? '…'} ({edgeTypes[item.type].label})
                      </option>
                    ))}
                  </select>
                </label>
                <button className="button" type="button" onClick={addEdge} disabled={draft.nodes.length < 2}>Добавить связь</button>
              </div>
              {edge && (
                <>
                  {(['from', 'to'] as const).map((field) => (
                    <label className="rename-field" key={field}>{field === 'from' ? 'Основание' : 'Следствие'}
                      <select value={edge[field]} onChange={(event) => updateEdge({ [field]: event.target.value })}>
                        <option value="">Выберите понятие</option>
                        {draft.nodes.map((item) => <option key={item.slug} value={item.slug}>{titles.get(item.slug)}</option>)}
                      </select>
                    </label>
                  ))}
                  <label className="rename-field">Тип связи
                    <select value={edge.type} onChange={(event) => updateEdge({ type: event.target.value as EdgeType })}>
                      {Object.entries(edgeTypes).map(([type, { label }]) => <option key={type} value={type}>{label}</option>)}
                    </select>
                  </label>
                  <label className="rename-field">Описание связи
                    <textarea value={edge.description ?? ''} onChange={(event) => updateEdge({ description: event.target.value })} />
                  </label>
                  <button className="button" type="button" onClick={removeEdge}>Удалить связь</button>
                </>
              )}
            </>
          )}
        </fieldset>
        {error && <p className="modal-error" role="alert">{error}</p>}
        <div className="modal-actions">
          <button type="button" className="button" disabled={busy} onClick={() => onClose(conflict)}>Отмена</button>
          <button type="submit" className="button primary" disabled={busy || conflict}>
            {busy ? 'Сохраняем…' : copy ? 'Сохранить копию' : 'Сохранить'}
          </button>
        </div>
      </form>
    </dialog>
  )
}
