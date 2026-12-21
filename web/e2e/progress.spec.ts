import { expect, test } from '@playwright/test'

test('прогресс считает завершённые фрагменты и группы связей по отдельности', async ({ page }) => {
  let linking = false
  await page.route('**/api/graphs/batches-test', (route) => route.fulfill({
    json: {
      meta: {
        id: 'batches-test', title: 'Устав', source: 'charter-ocr.pdf', status: 'processing',
        stage: linking ? 'linking' : 'extracting',
        batches: linking ? { done: 3, total: 12, running: 4 } : { done: 6, total: 8, running: 2 },
      },
      nodes: [], edges: [],
    },
  }))
  await page.goto('/g/batches-test')
  await expect(page.getByRole('progressbar', { name: 'Фрагменты документа' })).toHaveAttribute('aria-valuenow', '75')
  await expect(page.getByText('В работе · 2')).toBeVisible()
  linking = true
  await expect(page.getByRole('progressbar', { name: 'Группы связей' })).toHaveAttribute('aria-valuenow', '25')
  await expect(page.getByText('Группы связей · 3 из 12')).toBeVisible()
  await expect(page.getByText('В работе · 4')).toBeVisible()
})
