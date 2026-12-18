import type { EdgeType, NodeType } from './api'

export const nodeTypes: Record<NodeType, { label: string; plural: string; color: string; shape: string }> = {
  concept: { label: 'Понятие', plural: 'Понятия', color: '#6852a3', shape: 'round-rectangle' },
  law: { label: 'Закон', plural: 'Законы', color: '#2858e8', shape: 'round-rectangle' },
  quantity: { label: 'Величина', plural: 'Величины', color: '#4d7668', shape: 'round-rectangle' },
  formula: { label: 'Формула', plural: 'Формулы', color: '#b07d2b', shape: 'round-rectangle' },
  phenomenon: { label: 'Явление', plural: 'Явления', color: '#c0573e', shape: 'round-rectangle' },
}

export const nodeTypeOrder: NodeType[] = ['concept', 'law', 'quantity', 'formula', 'phenomenon']

// Подписи рёбер с точки зрения основания («что делает основание со следствием»).
export const edgeTypes: Record<EdgeType, { label: string }> = {
  responsible_for: { label: 'отвечает за' },
  approves: { label: 'утверждает' },
  reports_to: { label: 'подчиняется' },
  deadline: { label: 'имеет срок' },
  condition: { label: 'при условии' },
  regulates: { label: 'регулирует' },
  related: { label: 'связано с' },
  requires: { label: 'необходимо для' },
  part_of: { label: 'входит в состав' },
  formulates: { label: 'записывается как' },
  used_in: { label: 'входит в' },
  derives: { label: 'выводится в' },
  explains: { label: 'объясняет' },
  causes: { label: 'вызывает' },
  defines: { label: 'вводит величину' },
}

// Явления, с которых удобно начать знакомство.
export const featured = ['short-circuit', 'insulation-fire', 'lightning', 'induction-heating', 'incandescent-lamp']

const kinds: Record<string, string> = {
  organization: 'Организация', department: 'Подразделение', person: 'Человек', role: 'Должность',
  rule: 'Правило', process: 'Процесс', deadline: 'Срок', contact: 'Контакт', resource: 'Ресурс',
  example: 'Пример', definition: 'Определение', obligation: 'Обязанность', condition: 'Условие',
}
export function nodeLabel(node: import('./api').GraphNode) {
  const kind = node.outline?.kind
  return kind && Object.hasOwn(kinds, kind) ? kinds[kind] : nodeTypes[node.type].label
}
