import { expect, test } from '@playwright/test'

test('в демо-графе можно найти понятие и открыть его причины и следствия', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('link', { name: 'Посмотреть пример', exact: true }).click()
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

test('загруженный конспект превращается в граф и появляется в библиотеке владельца', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('link', { name: 'Построить граф по конспекту', exact: true }).click()

  const chooser = page.waitForEvent('filechooser')
  await page.getByRole('button', { name: 'Выбрать конспект' }).click()
  await (await chooser).setFiles({
    name: 'ohm-law.txt',
    mimeType: 'text/plain',
    buffer: Buffer.from('1. Закон Ома\nI = U / R\n'),
  })

  await expect(page).toHaveURL(/\/g\/[^/?]+$/)
  const graphPath = new URL(page.url()).pathname
  const search = page.getByRole('searchbox', { name: 'Найти понятие в графе' })
  await expect(search).toBeVisible({ timeout: 15_000 })
  await search.fill('Закон Ома')
  await page.getByRole('option', { name: /^Закон Ома/ }).click()
  await expect(page.getByRole('heading', { name: 'Закон Ома', exact: true })).toBeVisible()
  await expect(page.getByText('В ВАШЕМ КОНСПЕКТЕ', { exact: true })).toBeVisible()
  await expect(page.getByRole('blockquote')).toContainText('Закон Ома')

  await page.getByRole('navigation', { name: 'Основная навигация' }).getByRole('link', { name: /^Мои графы/ }).click()
  const card = page.getByRole('article').filter({
    has: page.getByRole('link', { name: 'Открыть граф «Конспект»', exact: true }),
  })
  await expect(card.getByRole('link', { name: 'Открыть граф «Конспект»', exact: true })).toHaveAttribute('href', graphPath)
  await card.getByRole('button', { name: 'Действия' }).click()
  await page.getByRole('menuitem', { name: 'Удалить', exact: true }).click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Удалить', exact: true }).click()
  await expect(card).toHaveCount(0)
})
