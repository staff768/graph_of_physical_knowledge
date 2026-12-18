/// <reference lib="dom" />
import { readFile } from 'node:fs/promises'
import { expect, test } from '@playwright/test'
import type { GraphData, GraphEdge, GraphNode } from '../src/api.js'

test('карточка выделяет группу, кнопка раскрывает, масштаб сохраняет раскрытие', async ({ page }) => {
  await page.goto('/g/demo')
  const enable = page.getByRole('button', { name: 'Сгруппировать', exact: true })
  const disable = page.getByRole('button', { name: 'Разгруппировать', exact: true })
  const closed = page.getByRole('button', { name: /^Раскрыть группу/ })
  const opened = page.getByRole('button', { name: /^Свернуть группу/ })
  await expect(closed).toHaveCount(0)
  await enable.click()
  await expect(disable).toHaveAttribute('aria-pressed', 'true')
  await expect(closed.first()).toBeVisible()
  const labels = await closed.evaluateAll((items) => items.map((item) => item.getAttribute('aria-label')))

  const card = page.getByRole('button', { name: /^Выбрать группу/ }).first()
  await card.click()
  await expect(card).toHaveAttribute('aria-pressed', 'true')
  await expect(opened).toHaveCount(0)

  await closed.first().focus()
  await page.keyboard.press('Enter')
  await expect(opened).toBeVisible()
  await expect(opened).toBeFocused()
  await expect(closed).toHaveCount(labels.length - 1)
  await page.getByRole('button', { name: 'Уменьшить', exact: true }).click({ clickCount: 6, delay: 220 })
  const zoom = page.locator('.zoom-value')
  const zoomPercent = async () => parseInt(await zoom.innerText(), 10)
  await expect.poll(zoomPercent).toBeLessThan(40)
  await expect(opened).toHaveCount(1)
  await expect(card).toHaveAttribute('aria-pressed', 'true')
  const zoomedOut = await zoomPercent()
  await page.getByRole('button', { name: 'Увеличить', exact: true }).click()
  await expect.poll(zoomPercent).toBeGreaterThan(zoomedOut)
  await page.getByRole('button', { name: 'Вписать граф в экран' }).click()
  const fittedZoom = await zoomPercent()
  await page.locator('.graph-canvas').hover({ position: { x: 5, y: 5 } })
  for (let step = 0; step < 4; step++) {
    await page.mouse.wheel(0, -180)
  }
  await expect.poll(zoomPercent).toBeGreaterThan(fittedZoom)
  await expect(opened).toHaveCount(1)
  await expect(card).toHaveAttribute('aria-pressed', 'true')
  await expect(disable).toHaveAttribute('aria-pressed', 'true')

  await opened.focus()
  await page.keyboard.press('Space')
  await expect(opened).toHaveCount(0)
  await disable.click()
  await expect(closed).toHaveCount(0)
  await enable.click()
  await expect(closed).toHaveCount(labels.length)
  expect(await closed.evaluateAll((items) => items.map((item) => item.getAttribute('aria-label')))).toEqual(labels)
})

test('счётчик раскрывает исходные связи и поиск открывает нужную группу', async ({ page }) => {
  await page.goto('/g/demo?groups=1')
  const counter = page.getByRole('button', { name: /^Показать связи/ }).first()
  await expect(counter).toBeVisible()
  await page.getByRole('button', { name: 'Вписать граф в экран' }).click()
  const count = Number(await counter.textContent())
  await counter.click()
  const bundleList = page.getByRole('complementary', { name: `Связи на линии (${count})` })
  await expect(bundleList.getByRole('listitem')).toHaveCount(count)
  await bundleList.getByRole('listitem').first().getByRole('button').first().click()
  await expect(page).toHaveURL(/[?&]n=[^&]+.*[?&]groups=1/)
  await expect(page.getByRole('button', { name: /^Свернуть группу/ }).first()).toBeVisible()

  const search = page.getByRole('searchbox', { name: 'Найти понятие в графе' })
  await search.fill('Короткое замыкание')
  await page.getByRole('option', { name: /^Короткое замыкание/ }).click()
  await expect(page.getByRole('heading', { name: 'Короткое замыкание', exact: true })).toBeVisible()
  const response = await page.request.get('/api/graphs/demo')
  const { edges } = await response.json() as { edges: { from: string; to: string }[] }
  const direct = edges.filter(({ from, to }) => from === 'short-circuit' || to === 'short-circuit').length
  await page.getByRole('button', { name: `Прямые связи (${direct})`, exact: true }).click()
  const directList = page.getByRole('complementary', { name: `Прямые связи (${direct})` })
  await expect(directList.getByRole('listitem')).toHaveCount(direct)
  await page.getByRole('button', { name: 'Вписать граф в экран' }).click()
  await expect(directList).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Короткое замыкание', exact: true })).toBeVisible()
  await directList.getByRole('button', { name: 'Закрыть список связей' }).click()
  await page.getByRole('button', { name: 'Только цепочка', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Вернуться к группам', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Вернуться к группам', exact: true }).click()
  await expect(page.locator('.graph-overlay').getByRole('button', { name: 'Короткое замыкание', exact: true })).toBeVisible()
})

test('сгруппированный граф доступен на мобильном экране и учитывает фильтры', async ({ page }) => {
  await page.setViewportSize({ width: 430, height: 900 })
  await page.goto('/g/demo?groups=1')
  const group = page.getByRole('button', { name: /^Раскрыть группу/ }).first()
  await expect(group).toBeVisible()
  await group.focus()
  await page.keyboard.press('Space')
  const opened = page.getByRole('button', { name: /^Свернуть группу/ })
  await expect(opened).toBeVisible()
  await page.getByRole('button', { name: 'Вписать граф в экран' }).click()
  await expect(opened).toHaveCount(1)
  await opened.focus()
  await page.keyboard.press('Space')
  await expect(opened).toHaveCount(0)

  await page.setViewportSize({ width: 1440, height: 900 })
  await page.getByRole('button', { name: 'Вписать граф в экран' }).click()
  const counts = page.locator('.graph-group-card .graph-group-caption')
  const previous = await counts.allTextContents()
  await page.getByRole('button', { name: 'Формулы', exact: true }).click()
  expect(await counts.allTextContents()).not.toEqual(previous)
  await page.getByRole('button', { name: 'Формулы', exact: true }).click()
  expect(await counts.allTextContents()).toEqual(previous)
})

test('в режиме групп открывается исходная страница PDF', async ({ page }) => {
  const pdf = await readFile(new URL('../../internal/document/testdata/notes.pdf', import.meta.url))
  const upload = await page.request.post('/api/graphs', {
    multipart: { file: { name: 'notes.pdf', mimeType: 'application/pdf', buffer: pdf } },
  })
  expect(upload.status()).toBe(202)
  const { id } = await upload.json() as { id: string }
  let graph: GraphData | undefined
  await expect.poll(async () => {
    graph = await (await page.request.get(`/api/graphs/${id}`)).json() as GraphData
    return graph.meta.status
  }, { timeout: 15_000 }).toBe('ready')
  const node = graph?.nodes.find((item) => item.sourceLocation?.page && item.sourceLocation.line)
  expect(node).toBeDefined()
  await page.goto(`/g/${id}?n=${node!.slug}&groups=1`)
  await expect(page.getByRole('button', { name: 'Разгруппировать', exact: true })).toBeVisible()
  const original = page.getByRole('link', { name: 'Открыть PDF отдельно', exact: true })
  await expect(original).toBeVisible()
  const href = await original.getAttribute('href')
  expect(href).toContain(`#page=${node!.sourceLocation!.page}`)
  const response = await page.request.get(href!)
  expect(response.headers()['content-type']).toContain('application/pdf')
  expect(await response.body()).toEqual(pdf)
  const opened = page.waitForEvent('popup')
  await page.getByRole('link', { name: /Открыть источник · стр/ }).first().click()
  const reader = await opened
  await expect(reader.locator('.pdf-citation-highlight').first()).toBeVisible()
  await reader.close()
})

function denseGraph(meta: GraphData['meta'], revision: string): GraphData {
  const size = 12
  const titles = ['Внеочередное общее собрание акционеров', 'Совет директоров', 'Общество']
  const nodes: GraphNode[] = []
  const edges: GraphEdge[] = []
  for (let group = 0; group < size; group++) {
    for (let n = 0; n < 8; n++) {
      const slug = `section-${group}-node-${n}`
      nodes.push({ slug, title: n === 0 ? titles[group] ?? `Раздел ${group + 1}` : `Пункт ${group + 1}.${n}`, type: 'concept', section: '', summary: '' })
      for (let j = 0; j < n; j++) edges.push({ from: `section-${group}-node-${j}`, to: slug, type: 'part_of', origin: 'explicit' })
    }
    for (let j = 0; j < group; j++) edges.push({
      from: `section-${j}-node-1`, to: `section-${group}-node-1`, type: 'requires', origin: 'inferred',
    })
  }
  return { meta, revision, nodes, edges }
}

test('раскрытые вершины размещаются под группой и сдвигают соседние карточки', async ({ context, page, request }) => {
  const { meta } = await (await request.get('/api/graphs/demo')).json() as GraphData
  const fixture = denseGraph(meta, 'compact-group-layout')
  const title = 'Приобретение акций'
  fixture.nodes[0].title = title
  await context.route('**/api/graphs/demo', (route) => route.fulfill({ json: fixture }))
  const toggle = (action: 'Раскрыть' | 'Свернуть', label: string) =>
    page.getByRole('button', { name: `${action} группу «${label}»`, exact: true })
  const card = page.getByRole('button', { name: `Выбрать группу «${title}»`, exact: true }).locator('..')
  const fit = page.getByRole('button', { name: 'Вписать граф в экран' })
  const zoom = page.locator('.zoom-value')
  const snapshot = () => page.locator('.graph-overlay .gcard').evaluateAll((cards) => {
    const header = cards.find((item) => item.querySelector('[data-graph-id="group:section-0-node-0"]'))!
    const anchor = header.getBoundingClientRect()
    const scale = anchor.width / 320
    return cards.map((item) => {
      const card = item as HTMLElement
      const bounds = card.getBoundingClientRect()
      return {
        id: card.dataset.graphId ?? card.querySelector<HTMLElement>('.graph-group-select')!.dataset.graphId,
        x: Math.round((bounds.left - anchor.left) / scale),
        y: Math.round((bounds.top - anchor.top) / scale),
        width: Math.round(bounds.width / scale),
        height: Math.round(bounds.height / scale),
      }
    })
  })
  const open = async (label: string) => {
    const button = toggle('Раскрыть', label)
    await button.focus()
    await page.keyboard.press('Enter')
    await expect(toggle('Свернуть', label)).toBeFocused()
  }

  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/g/demo?groups=1')
  await expect(card).toBeVisible()
  const before = await snapshot()
  const initialZoom = await zoom.innerText()
  await open(title)
  await expect(zoom).toHaveText(initialZoom)
  const expanded = await snapshot()
  const firstGroup = expanded.filter(({ id }) => id?.startsWith('section-0-'))
  expect(firstGroup).toHaveLength(8)
  expect(firstGroup.some(({ x, y }) => x === 0 && y === 144)).toBe(true)
  expect(new Set(firstGroup.map(({ x }) => x)).size).toBe(2)
  expect(before.some(({ id, y }) => expanded.find((item) => item.id === id)!.y > y)).toBe(true)

  await fit.click()
  await open('Совет директоров')
  const both = await snapshot()
  for (const [index, a] of both.entries()) {
    for (const b of both.slice(index + 1)) {
      expect(a.x + a.width <= b.x || b.x + b.width <= a.x || a.y + a.height <= b.y || b.y + b.height <= a.y,
        `${a.id} overlaps ${b.id}`).toBe(true)
    }
  }
  await toggle('Свернуть', 'Совет директоров').focus()
  await page.keyboard.press('Enter')
  await expect(toggle('Раскрыть', 'Совет директоров')).toBeFocused()
  expect(await snapshot()).toEqual(expanded)

  await page.setViewportSize({ width: 430, height: 900 })
  await page.reload()
  await expect(card).toBeVisible()
  await open(title)
  const mobile = (await snapshot()).filter(({ id }) => id?.startsWith('section-0-'))
  expect(mobile.map(({ x }) => x)).toEqual(Array(8).fill(0))
  expect(Math.min(...mobile.map(({ y }) => y))).toBe(144)
})

test('большие карточки показывают заголовки целиком, а переключатель фильтрует связи ИИ', async ({ context, page, request }) => {
  const { meta } = await (await request.get('/api/graphs/demo')).json() as GraphData
  const fixture = denseGraph(meta, 'dense-group-focus')
  const inferred = fixture.edges.filter((edge) => edge.origin === 'inferred')
  inferred[0].origin = 'explicit'
  delete inferred[1].origin
  fixture.edges.push({ ...inferred[0], type: 'causes', origin: 'inferred' })
  await context.route('**/api/graphs/demo', (route) => route.fulfill({ json: fixture }))
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/g/demo?groups=1')
  const title = 'Внеочередное общее собрание акционеров'
  const card = page.getByRole('button', { name: `Выбрать группу «${title}»`, exact: true })
  await expect(card).toBeVisible()
  expect(await card.locator('.gcard-title').evaluate((label) => ({
    wraps: getComputedStyle(label).whiteSpace === 'normal',
    fits: label.scrollHeight <= label.clientHeight + 1,
    width: label.closest('.gcard')!.clientWidth,
  }))).toEqual({ wraps: true, fits: true, width: 318 })

  const counters = page.locator('.graph-edge-count')
  const ai = page.getByRole('button', { name: 'Связи ИИ', exact: true })
  await expect(ai).toHaveAttribute('aria-pressed', 'false')
  await expect(counters).toHaveCount(2)
  const all = page.getByRole('button', { name: 'Все связи', exact: true })
  await all.click()
  await expect(counters).toHaveCount(2)
  await card.click()
  await expect(page.locator('.graph-edge-count.is-related')).toHaveCount(2)
  await page.getByRole('button', { name: 'Связи группы (2)', exact: true }).click()
  await expect(page.getByRole('complementary', { name: 'Связи группы (2)' }).getByRole('listitem')).toHaveCount(2)
  await ai.click()
  await expect(ai).toHaveAttribute('aria-pressed', 'true')
  await expect(counters).toHaveCount(66)
  await expect(page.getByRole('complementary', { name: 'Связи группы (12)' }).getByRole('listitem')).toHaveCount(12)
  await page.getByRole('button', { name: 'Только основные', exact: true }).click()
  await page.getByRole('button', { name: 'Вписать граф в экран' }).click()
  await card.click()
  await expect(counters).toHaveCount(11)
  await card.click()
  await expect(card).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('.graph-edge-count.is-related')).toHaveCount(11)
  await expect(page.getByRole('button', { name: /^Свернуть группу/ })).toHaveCount(0)
  await page.getByRole('button', { name: 'Связи группы (12)', exact: true }).click()
  const relations = page.getByRole('complementary', { name: 'Связи группы (12)' })
  await expect(relations.getByRole('listitem')).toHaveCount(12)
  await relations.getByRole('button', { name: 'Закрыть список связей' }).click()
  await page.getByRole('button', { name: `Раскрыть группу «${title}»`, exact: true }).click()
  await expect(page.getByRole('button', { name: /^Свернуть группу/ })).toHaveCount(1)
  await ai.click()
  await expect(counters).toHaveCount(2)
  await expect(page.getByRole('button', { name: /^Свернуть группу/ })).toHaveCount(1)

  await page.setViewportSize({ width: 430, height: 900 })
  await page.reload()
  await expect(ai).toHaveAttribute('aria-pressed', 'false')
  await expect(card).toBeVisible()
  expect(await card.locator('.gcard-title').evaluate((label) => label.scrollHeight <= label.clientHeight + 1)).toBe(true)
})

test('результат группировки хранится по ревизии и переиспользуется между вкладками', async ({ context, page, request }) => {
  const { meta } = await (await request.get('/api/graphs/demo')).json() as GraphData
  let revision = 'cache-group-v1'
  let writes = 0
  await context.exposeFunction('countPartitionWrite', () => { writes++ })
  await context.addInitScript(() => {
    const put = IDBObjectStore.prototype.put
    IDBObjectStore.prototype.put = function (value, key) {
      if (this.name === 'partitions') void (window as Window & { countPartitionWrite?: () => Promise<void> }).countPartitionWrite?.()
      return put.call(this, value, key)
    }
  })
  await context.route('**/api/graphs/demo', (route) => route.fulfill({ json: denseGraph(meta, revision) }))
  const second = await context.newPage()
  const groupButtons = (tab: typeof page) => tab.getByRole('button', { name: /^Выбрать группу/ })
  await Promise.all([page.goto('/g/demo?groups=1'), second.goto('/g/demo?groups=1')])
  await expect(groupButtons(page)).toHaveCount(12)
  await expect(groupButtons(second)).toHaveCount(12)
  expect(writes).toBe(1)
  await page.getByRole('button', { name: 'Связи ИИ', exact: true }).click()
  await expect(page.locator('.graph-edge-count')).toHaveCount(11)
  expect(writes).toBe(1)
  await page.getByRole('button', { name: 'Разгруппировать', exact: true }).click()
  await page.getByRole('button', { name: 'Сгруппировать', exact: true }).click()
  await page.reload()
  await expect(groupButtons(page)).toHaveCount(12)
  expect(writes).toBe(1)
  revision = 'cache-group-v2'
  await page.reload()
  await expect(groupButtons(page)).toHaveCount(12)
  expect(writes).toBe(2)
})
