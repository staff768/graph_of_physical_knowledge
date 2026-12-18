import { expect, test } from '@playwright/test'

test('в демо-графе можно найти понятие и открыть его причины и следствия', async ({ page }) => {
  await page.goto('/g/demo?n=lightning')
  await expect(page.getByRole('heading', { name: 'Электричество', exact: true })).toBeVisible()

  await page.getByRole('searchbox', { name: 'Найти понятие в графе' }).fill('Короткое замыкание')
  await page.getByRole('option', { name: /^Короткое замыкание/ }).click()
  await expect(page).toHaveURL(/\?n=short-circuit$/)
  await expect(page.getByRole('heading', { name: 'Короткое замыкание', exact: true })).toBeVisible()
  await expect(page.getByRole('tab', { name: 'Разбор цепочки' })).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByText('ЧИСЛОВОЙ ПРИМЕР', { exact: true })).toBeVisible()

  await page.getByRole('tab', { name: /^Что следует/ }).click()
  await expect(page.getByRole('button', { name: /Аварийный перегрев проводки/ })).toBeVisible()
})

test('владелец может загрузить, переименовать и удалить граф', async ({ page, request }) => {
  await page.goto('/')
  await page.getByRole('link', { name: 'Построить граф', exact: true }).click()

  const chooser = page.waitForEvent('filechooser')
  await page.getByRole('button', { name: 'Выбрать файлы' }).click()
  await (await chooser).setFiles([{
    name: 'ohm-law.txt',
    mimeType: 'text/plain',
    buffer: Buffer.from('1. Закон Ома\nI = U / R\n'),
  }, {
    name: 'catalog.txt',
    mimeType: 'text/plain',
    buffer: Buffer.from('Справочник\n\n1. Архивный каталог\n'),
  }])

  await expect(page).toHaveURL(/\/g\/[^/?]+$/)
  const graphPath = new URL(page.url()).pathname
  const search = page.getByRole('searchbox', { name: 'Найти понятие в графе' })
  await expect(search).toBeVisible({ timeout: 15_000 })
  await search.fill('Закон Ома')
  await page.getByRole('option', { name: /^Закон Ома/ }).click()
  await expect(page.getByRole('heading', { name: 'Закон Ома', exact: true })).toBeVisible()
  await expect(page.getByText('В ИСТОЧНИКЕ', { exact: true })).toBeVisible()
  await expect(page.getByRole('blockquote')).toContainText('Закон Ома')

  // Отдельные документы могут не иметь общей связи.
  await page.getByRole('tab', { name: 'Список понятий' }).click()
  await page.getByRole('button', { name: /^Архивный каталог/ }).click()
  const source = page.getByRole('link', { name: 'Открыть источник · строка 3' })
  const popupPromise = page.waitForEvent('popup')
  await source.click()
  const popup = await popupPromise
  await expect(popup.getByRole('heading', { name: 'catalog.txt' })).toBeVisible()
  await expect(popup.locator('li:target')).toHaveText('1. Архивный каталог')
  expect((await request.get(popup.url())).status()).toBe(404)
  await popup.close()

  const graphAPI = graphPath.replace('/g/', '/api/graphs/')
  const guestRename = await request.patch(graphAPI, { data: { title: 'Чужое название' } })
  expect(guestRename.status()).toBe(403)
  const demoRename = await page.request.patch('/api/graphs/demo', { data: { title: 'Новое демо' } })
  expect(demoRename.status()).toBe(403)
  const emptyRename = await page.request.patch(graphAPI, { data: { title: ' ' } })
  expect(emptyRename.status()).toBe(400)

  const library = page.getByRole('navigation', { name: 'Основная навигация' }).getByRole('link', { name: /^Мои графы/ })
  await library.click()
  const originalCard = page.getByRole('article').filter({
    has: page.getByRole('link', { name: 'Открыть граф «Конспект»', exact: true }),
  })
  await originalCard.getByRole('button', { name: 'Действия' }).click()
  await page.getByRole('menuitem', { name: 'Переименовать', exact: true }).click()
  const rename = page.getByRole('dialog', { name: 'Переименовать граф' })
  await expect(rename.getByRole('textbox', { name: 'Название графа' })).toHaveValue('Конспект')
  await rename.getByRole('textbox', { name: 'Название графа' }).fill('  Закон Ома — практика  ')
  await rename.getByRole('button', { name: 'Сохранить' }).click()

  const renamedLink = page.getByRole('link', { name: 'Открыть граф «Закон Ома — практика»', exact: true })
  await expect(renamedLink).toHaveAttribute('href', graphPath)
  await renamedLink.click()
  const renamedHeading = page.getByRole('heading', { name: 'Закон Ома — практика', exact: true })
  await expect(renamedHeading).toBeVisible()
  await page.reload()
  await expect(renamedHeading).toBeVisible()

  await library.click()
  const renamedCard = page.getByRole('article').filter({ has: renamedLink })
  await renamedCard.getByRole('button', { name: 'Действия' }).click()
  await page.getByRole('menuitem', { name: 'Удалить', exact: true }).click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Удалить', exact: true }).click()
  await expect(renamedCard).toHaveCount(0)
})
