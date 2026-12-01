import { expect, test } from '@playwright/test'

test('демо копируется, а владелец может менять понятия и связи', async ({ page, request }) => {
  await page.goto('/g/demo?n=short-circuit')
  await page.getByRole('button', { name: 'Редактировать копию' }).click()
  const editor = page.getByRole('dialog')
  await expect(editor.getByRole('textbox', { name: 'Название', exact: true })).toHaveValue('Короткое замыкание')

  await editor.getByRole('button', { name: 'Добавить понятие', exact: true }).click()
  await editor.getByRole('combobox', { name: 'Тип понятия', exact: true }).selectOption('phenomenon')
  await editor.getByRole('textbox', { name: 'Название', exact: true }).fill('Срабатывание защиты')
  await editor.getByRole('button', { name: 'Связи', exact: true }).click()
  await editor.getByRole('button', { name: 'Добавить связь', exact: true }).click()
  await editor.getByRole('combobox', { name: 'Основание', exact: true }).selectOption('short-circuit')
  await editor.getByRole('combobox', { name: 'Следствие', exact: true }).selectOption({ label: 'Срабатывание защиты' })
  await editor.getByRole('combobox', { name: 'Тип связи', exact: true }).selectOption('causes')
  await editor.getByRole('button', { name: 'Сохранить копию' }).click()

  await expect(page.getByRole('heading', { name: 'Электричество (копия)', exact: true })).toBeVisible()
  const graphAPI = new URL(page.url()).pathname.replace('/g/', '/api/graphs/')
  try {
    const saved = await (await page.request.get(graphAPI)).json()
    const node = saved.nodes.find((item: { title: string }) => item.title === 'Срабатывание защиты')
    expect(saved.edges).toContainEqual({ from: 'short-circuit', to: node.slug, type: 'causes' })
    expect((await request.put(`${graphAPI}/content`, { data: saved })).status()).toBe(403)

    const cycle = { ...saved, edges: [...saved.edges, { from: node.slug, to: 'short-circuit', type: 'causes' }] }
    expect((await page.request.put(`${graphAPI}/content`, { data: cycle })).status()).toBe(422)

    await page.getByRole('button', { name: 'Редактировать граф', exact: true }).click()
    await editor.getByRole('combobox', { name: 'Понятие', exact: true }).selectOption(node.slug)
    await editor.getByRole('button', { name: 'Удалить понятие и его связи' }).click()
    await editor.getByRole('button', { name: 'Сохранить', exact: true }).click()
    await expect(editor).toHaveCount(0)

    const updated = await (await page.request.get(graphAPI)).json()
    expect(updated.nodes).toHaveLength(saved.nodes.length - 1)
    expect(updated.edges).toHaveLength(saved.edges.length - 1)
    expect((await page.request.put(`${graphAPI}/content`, { data: saved })).status()).toBe(409)
    const demo = await (await page.request.get('/api/graphs/demo')).json()
    expect(demo.nodes).toHaveLength(updated.nodes.length)
    expect(demo.edges).toHaveLength(updated.edges.length)
  } finally {
    await page.request.delete(graphAPI)
  }
})
