import { readFile } from 'node:fs/promises'
import { expect, test, type Page } from '@playwright/test'
import type { GraphData } from '../src/api.js'

async function upload(page: Page, text: string) {
  const response = await page.request.post('/api/graphs', {
    multipart: { file: { name: 'document.txt', mimeType: 'text/plain', buffer: Buffer.from(text) } },
  })
  expect(response.ok()).toBeTruthy()
  const { id } = await response.json()
  let graph: GraphData
  await expect.poll(async () => {
    graph = await (await page.request.get('/api/graphs/' + id)).json()
    return graph.meta.status
  }, { timeout: 15_000 }).toBe('ready')
  await page.goto('/g/' + id)
  return graph!
}

test('регламент раскрывает ответственного и строку, подтверждающую его полномочия', async ({ page }) => {
  const graph = await upload(page, await readFile(new URL('../../testdata/notes/regulation.txt', import.meta.url), 'utf8'))
  expect(graph.nodes[0].outline?.profile).toBe('regulation')
  const map = page.getByRole('region', { name: 'Структура документа' })
  await expect(map.getByRole('button', { name: 'Дерево' })).toHaveAttribute('aria-pressed', 'true')
  await map.getByRole('button', { name: /Учебный процесс/ }).click()
  await map.getByRole('button', { name: /Декан/ }).click()
  await expect(page.getByRole('heading', { name: 'Декан' })).toBeVisible()
  await map.getByRole('button', { name: 'Зависимости' }).click()
  await map.getByText('Источник связи', { exact: false }).click()
  await expect(map.getByRole('blockquote')).toContainText('Декан утверждает учебный план')
  const popup = page.waitForEvent('popup')
  await map.getByRole('link', { name: /строка 3/ }).click()
  const original = await popup
  await expect(original.locator('li:target')).toHaveText('Декан утверждает учебный план.')
  await original.close()
  await map.getByRole('button', { name: 'Солнышко' }).click()
  await expect(map.getByRole('button', { name: /Декан/ })).toHaveAttribute('aria-pressed', 'true')
  await page.getByRole('tab', { name: 'Полный граф' }).click()
  await expect(page.locator('.graph-canvas')).toBeVisible()
})

test('конспект сохраняет повторные цитаты, формулы и путь из поиска', async ({ page }) => {
  const graph = await upload(page, 'Конспект\n1. Закон Ома\nI = U / R\n\n2. Мощность\nP = U I\n\n3. Закон Ома\nI = U / R')
  const law = graph.nodes.find(n => n.title === 'Закон Ома')
  expect(law?.sources?.map(s => s.line)).toEqual([2, 8])
  expect(graph.edges.find(e => e.type === 'formulates')?.sources?.map(s => s.line)).toEqual([3, 9])
  const map = page.getByRole('region', { name: 'Структура документа' })
  await page.getByRole('searchbox').fill('Закон Ома')
  await page.getByRole('option', { name: /^Закон Ома/ }).click()
  await expect(map.locator('.map-leaf[aria-pressed=true]')).toContainText('Закон Ома')
  await page.getByText('Другие упоминания', { exact: false }).click()
  await expect(page.getByRole('link', { name: /строка 8/ })).toBeVisible()
  await map.getByRole('button', { name: /Формула/ }).click()
  await expect(page.locator('.formula-main .katex').first()).toBeVisible()
  await page.reload()
  await expect(map.locator('.map-leaf[aria-pressed=true]')).toContainText('I = U / R')
})

test('единственная тема открывается сразу и её можно свернуть', async ({ page }) => {
  await upload(page, 'Конспект\n1. Законы движения\nV = a t\nS = V t')
  const map = page.locator('.doc-map')
  await expect(map.locator('.oum-ray')).toHaveCount(1)
  await expect(map.locator('.oum-ray')).toHaveAttribute('aria-expanded', 'true')
  await expect(map.locator('.map-leaf').first()).toBeVisible()
  await map.getByRole('button', { name: 'Свернуть всё' }).click()
  await expect(map.locator('.oum-ray')).toHaveAttribute('aria-expanded', 'false')
})

test('на страницах солнышка видны названия, поиск раскрывает нужную страницу', async ({ page }) => {
  const chapters = ['Скорость', 'Ускорение', 'Сила', 'Масса', 'Импульс', 'Работа', 'Энергия', 'Мощность', 'Трение', 'Инерция', 'Давление']
  await upload(page, 'Конспект\n' + chapters.map((t,i) => (i+1) + '. ' + t + '\nТекст темы.').join('\n'))
  const map = page.locator('.doc-map')
  await expect(map.locator('.oum-ray')).toHaveCount(9)
  await expect(map.locator('.oum-ray').first()).toContainText('Скорость')
  await map.getByRole('button', { name: 'Следующие темы' }).click()
  await expect(map.locator('.oum-ray')).toHaveCount(2)
  await expect(map.locator('.oum-ray').first()).toContainText('Инерция')
  await page.getByRole('searchbox').fill('Скорость')
  await page.getByRole('option', { name: /^Скорость/ }).first().click()
  await expect(map.locator('.oum-ray[aria-expanded=true]')).toContainText('Скорость')
})
