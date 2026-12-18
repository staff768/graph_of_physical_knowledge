import { useEffect, useRef, useState } from 'react'
import { getDocument, GlobalWorkerOptions, TextLayer, type PDFDocumentProxy, type RenderTask } from 'pdfjs-dist'
import workerURL from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import 'pdfjs-dist/web/pdf_viewer.css'
import './PdfSourcePage.css'
import { api } from '../api'
import { quoteRects } from './pdfQuote'

GlobalWorkerOptions.workerSrc = workerURL

export function PdfSourcePage({ graphId, file, slug, initialPage }: {
  graphId: string; file: number; slug: string; initialPage: number
}) {
  const original = `/api/graphs/${encodeURIComponent(graphId)}/sources/${file}?original=1`
  const [documentData, setDocumentData] = useState<{ pdf: PDFDocumentProxy; quote: string } | null>(null)
  const [pageNumber, setPageNumber] = useState(initialPage)
  const [error, setError] = useState('')
  const [width, setWidth] = useState(0)
  const [rects, setRects] = useState<ReturnType<typeof quoteRects>>([])
  const [highlight, setHighlight] = useState(0)
  const stage = useRef<HTMLDivElement>(null)
  const sheet = useRef<HTMLDivElement>(null)
  const firstMark = useRef<HTMLSpanElement>(null)

  useEffect(() => {
    const controller = new AbortController()
    const task = getDocument({ url: original })
    Promise.all([task.promise, slug ? api.node(graphId, slug, controller.signal) : null])
      .then(([pdf, details]) => {
        if (controller.signal.aborted) return
        const node = details?.node
        const params = new URLSearchParams(window.location.search)
        const edge = details?.outgoing.find(link => link.slug === params.get('to') && link.edgeType === params.get('relation'))
        const citations = params.has('to') ? edge?.sources : node?.sources
        const citation = citations?.[Number(params.get('cite'))]
        const ref = params.has('cite') ? citation : node?.sourceLocation
        const quote = ref?.file === file && ref.page === initialPage ? (citation?.quote ?? node?.sourceQuote ?? '') : ''
        setPageNumber(Math.min(initialPage, pdf.numPages))
        setDocumentData({ pdf, quote })
      })
      .catch(() => {
        if (!controller.signal.aborted) setError('Не удалось открыть документ.')
      })
    return () => {
      controller.abort()
      void task.destroy().catch(() => {})
    }
  }, [file, graphId, initialPage, original, slug])

  useEffect(() => {
    const element = stage.current
    if (!element) return
    const observer = new ResizeObserver(([entry]) => setWidth(Math.floor(entry.contentRect.width)))
    observer.observe(element)
    return () => observer.disconnect()
  }, [])

  useEffect(() => {
    const container = sheet.current
    if (!documentData || !container || !width) return
    let cancelled = false
    let render: RenderTask | undefined
    let layer: TextLayer | undefined
    setRects([])
    setError('')
    const draw = async () => {
      const page = await documentData.pdf.getPage(pageNumber)
      if (cancelled) return
      const natural = page.getViewport({ scale: 1 })
      const viewport = page.getViewport({ scale: Math.min(850, width) / natural.width })
      const canvas = document.createElement('canvas')
      const selection = document.createElement('div')
      selection.className = 'textLayer'
      const pixelRatio = Math.min(window.devicePixelRatio || 1, 2)
      canvas.width = Math.ceil(viewport.width * pixelRatio)
      canvas.height = Math.ceil(viewport.height * pixelRatio)
      container.style.width = `${viewport.width}px`
      container.style.height = `${viewport.height}px`
      container.style.setProperty('--total-scale-factor', String(viewport.scale * page.userUnit))
      container.replaceChildren(canvas, selection)

      render = page.render({ canvas, viewport, transform: [pixelRatio, 0, 0, pixelRatio, 0, 0] })
      layer = new TextLayer({ textContentSource: page.streamTextContent(), container: selection, viewport })
      await Promise.all([render.promise, layer.render()])
      if (!cancelled && pageNumber === initialPage) {
        const found = quoteRects(container, layer.textContentItemsStr, layer.textDivs, documentData.quote)
        setRects(found)
        setHighlight((value) => value + 1)
      }
    }
    void draw().catch(() => {
      if (!cancelled) setError('Не удалось показать страницу.')
    })
    return () => {
      cancelled = true
      render?.cancel()
      layer?.cancel()
    }
  }, [documentData, initialPage, pageNumber, width])

  useEffect(() => {
    firstMark.current?.scrollIntoView({ block: 'center' })
  }, [highlight])

  const changePage = (number: number) => {
    setPageNumber(number)
    stage.current?.scrollIntoView({ block: 'start' })
  }

  return (
    <main className="pdf-source-page">
      <header className="pdf-source-toolbar">
        <div className="pdf-page-controls" aria-label="Страницы PDF">
          <button className="button" aria-label="Предыдущая страница" disabled={!documentData || pageNumber <= 1} onClick={() => changePage(pageNumber - 1)}>←</button>
          <span>Стр. {pageNumber}{documentData ? ` из ${documentData.pdf.numPages}` : ''}</span>
          <button className="button" aria-label="Следующая страница" disabled={!documentData || pageNumber >= documentData.pdf.numPages} onClick={() => changePage(pageNumber + 1)}>→</button>
        </div>
        {rects.length > 0 && <button className="button" onClick={() => setHighlight((value) => value + 1)}>Подсветить цитату</button>}
        <a className="button" href={`${original}#page=${pageNumber}`}>Открыть оригинал</a>
      </header>
      {error ? <p className="pdf-source-status" role="alert">{error}</p> : !documentData && <p className="pdf-source-status">Загрузка PDF…</p>}
      <div className="pdf-stage" ref={stage}>
        <div className="pdf-paper">
          <div className="pdf-sheet" ref={sheet} />
          <div className="pdf-marks" key={highlight} aria-hidden="true">
            {rects.map((rect, i) => <span className="pdf-citation-highlight" key={i} ref={i === 0 ? firstMark : undefined} style={rect} />)}
          </div>
        </div>
      </div>
    </main>
  )
}
