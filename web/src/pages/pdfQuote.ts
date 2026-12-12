const normalize = (text: string) => text.normalize('NFKD').toLowerCase().replace(/[^\p{L}\p{N}]/gu, '')

type Position = { item: number; start: number; end: number }

// PDF text items can split words or interleave table cells. Search the quote first,
// then use a unique, contiguous fragment when the extraction order differs.
export function quoteRects(layer: HTMLElement, items: string[], spans: HTMLElement[], quote: string) {
  const positions: Position[] = []
  const parts: string[] = []
  for (const [item, value] of items.entries()) {
    let offset = 0
    for (const char of value) {
      const end = offset + char.length
      const normalized = normalize(char)
      parts.push(normalized)
      for (let i = 0; i < normalized.length; i++) positions.push({ item, start: offset, end })
      offset = end
    }
  }
  const text = parts.join('')
  let match = normalize(quote)
  if (match.length < 3) return []
  let index = text.indexOf(match)
  if (index < 0) {
    const words = quote.match(/[\p{L}\p{N}]+/gu) ?? []
    match = ''
    for (let start = 0; start < words.length; start++) {
      let candidate = ''
      for (let end = start; end < words.length; end++) {
        candidate += normalize(words[end])
        const found = text.indexOf(candidate)
        if (found < 0) break
        if (end > start && candidate.length >= 12 && candidate.length > match.length &&
            found === text.lastIndexOf(candidate)) {
          match = candidate
          index = found
        }
      }
    }
  }
  if (index < 0) return []

  const box = layer.getBoundingClientRect()
  const rects: { left: number; top: number; width: number; height: number }[] = []
  const end = index + match.length
  for (let cursor = index; cursor < end;) {
    const first = positions[cursor]
    let last = first
    cursor++
    while (cursor < end && positions[cursor].item === first.item) last = positions[cursor++]
    const node = spans[first.item]?.firstChild
    if (!(node instanceof Text)) continue
    const range = document.createRange()
    range.setStart(node, first.start)
    range.setEnd(node, last.end)
    for (const rect of range.getClientRects()) {
      if (rect.width && rect.height) rects.push({
        left: rect.left - box.left, top: rect.top - box.top, width: rect.width, height: rect.height,
      })
    }
  }
  return rects
}
