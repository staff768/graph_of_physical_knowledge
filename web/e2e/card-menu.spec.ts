import { expect, test } from '@playwright/test'

test('меню графа не обрезает «Удалить» в плитке и списке', async ({ page }) => {
  await page.route('**/api/graphs', (route) => route.fulfill({
    json: Array.from({ length: 6 }, (_, id) => ({
      id: String(id), title: 'Кинематика', section: 'Физика', status: 'ready',
      createdAt: '2026-12-18T12:00:00Z', nodeCount: 59, edgeCount: 71, mine: true, canRename: true,
    })),
  }))
  await page.goto('/graphs')
  for (const [width, height, layout] of [
    [1440, 900, 'Плитка'], [800, 640, 'Список'], [375, 667, 'Плитка'],
  ] as const) {
    await page.setViewportSize({ width, height })
    await page.getByRole('button', { name: layout, exact: true }).click()
    const actions = page.getByRole('button', { name: 'Действия' }).first()
    for (const block of ['center', 'end'] as const) {
      await actions.evaluate((el, block) => el.scrollIntoView({ block }), block)
      await actions.click()
      await expect(page.getByRole('menu')).toBeInViewport({ ratio: 1 })
      await page.getByRole('menuitem', { name: 'Удалить' }).click()
      await page.getByRole('alertdialog').getByRole('button', { name: 'Отмена' }).click()
    }
  }
})
