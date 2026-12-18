import { type ReactNode, useEffect, useMemo, useState } from 'react'
import type { GraphData, GraphNode } from '../api'
import { graphPath, plural } from '../graphs'
import { useMediaQuery, usePanelCollapsed } from '../hooks'
import { icons } from '../icons'
import { linkClick, navigate, useLocation } from '../router'
import { Icon } from './Icon'
import { ModuleDetails } from './ModuleDetails'
import { PanelToggle } from './PanelToggle'
import { RadialMap } from './RadialMap'

const labels: Record<string, [string, string]> = {
  'Физический факультет': ['ФФ', 'Физический факультет'],
  'Физико-технический мегафакультет': ['ФТМФ', 'Физико-технический мегафакультет'],
  'Факультет информационных технологий и программирования': ['ФИТиП', 'ИТ и программирование'],
  'Факультет программной инженерии и компьютерной техники': ['ФПИиКТ', 'Программная инженерия и КТ'],
  'Факультет безопасности информационных технологий': ['ФБИТ', 'Информационная безопасность'],
  'Факультет систем управления и робототехники': ['ФСУиР', 'Управление и робототехника'],
  'Факультет прикладной информатики': ['ФПИ', 'Прикладная информатика'],
  'Факультет энергетики и экотехнологий': ['ФЭиЭТ', 'Энергетика и экотехнологии'],
  'Мегафакультет наук о жизни': ['МФНЖ', 'Науки о жизни'],
  'Центр химической инженерии': ['ЦХИ', 'Химическая инженерия'],
  'Факультет технологического менеджмента и инноваций': ['ФТМИ', 'Технологический менеджмент'],
}
const shortName = (node: GraphNode) => labels[node.title]?.[0] ?? node.title
const courseCode = (node: GraphNode) => node.slug.replace('course-', 'Ф')
const normalize = (text: string) => text.toLowerCase().replaceAll('ё', 'е').replace(/([a-zа-я])(?=\d)/g, ch =>
  ({ м: 'm', н: 'h', к: 'k', в: 'b', р: 'p' })[ch] ?? ch)

type Mode = 'map' | 'courses' | 'streams'

function Sun({ faculties, faculty, onSelect, list, children }: {
  faculties: GraphNode[]
  faculty?: GraphNode
  onSelect: (faculty?: GraphNode) => void
  list: boolean
  children: ReactNode
}) {
  const toggle = (node: GraphNode) => onSelect(node === faculty ? undefined : node)
  if (list || faculties.length > 11) return <div className="oum-results">{faculties.map(node =>
    <div key={node.slug}>
      <button aria-expanded={node === faculty} onClick={() => toggle(node)}>
        <span><strong>{shortName(node)}</strong>{node.title}</span><Icon src={icons.chevronRight} size={16} />
      </button>
      {node === faculty && children}
    </div>
  )}</div>

  const rays = faculties.map(node => ({
    slug: node.slug, name: shortName(node), title: node.title, caption: labels[node.title]?.[1] ?? node.title,
  }))
  return <RadialMap rays={rays} active={faculty?.slug} caption="ОУМ" center="Физика" home="Обзор модуля"
    onSelect={id => onSelect(faculties.find(node => node.slug === id))}>{children}</RadialMap>
}

function FacultyBranch({ courses, streams, term, selected, onSelect }: {
  courses: GraphNode[]
  streams: GraphNode[]
  term: string | null
  selected?: GraphNode
  onSelect: (term?: string, node?: GraphNode) => void
}) {
  const semesters = [...new Set(courses.map(c => c.summary))].sort((a, b) => a.localeCompare(b, 'ru', { numeric: true }))
  const sections = semesters.map(name => ({ name, items: courses.filter(c => c.summary === name) }))
  if (streams.length) sections.push({ name: 'Потоки ИСУ', items: streams })

  useEffect(() => {
    if (!term) return
    const target = selected ? '.oum-leaves [aria-pressed=true]' : '.oum-leaves button'
    document.querySelector(target)?.scrollIntoView({ block: 'nearest' })
  }, [term, selected])

  return <div className="oum-branch">
    {!sections.length && <p className="oum-note">В подборке нет курсов и потоков.</p>}
    {sections.map(({ name, items }) => <div key={name} className="oum-twig">
      <button className="oum-term" aria-expanded={name === term}
        aria-label={name + ' · ' + items.length + (items === streams ? '' : ' ' + plural(items.length, 'курс', 'курса', 'курсов'))}
        onClick={() => onSelect(name === term ? undefined : name)}>
        <span>{name}</span><small>{items.length}</small><Icon src={icons.chevronRight} size={15} />
      </button>
      {term === name && <div className="oum-leaves">
        {items.map(node => <button key={node.slug} aria-pressed={node === selected}
          onClick={() => onSelect(name, node === selected ? undefined : node)}>
          <small>{node.section === 'Курс' ? courseCode(node) : node.summary}</small>
          {node.title}
        </button>)}
      </div>}
    </div>)}
  </div>
}

function indexModule(graph: GraphData) {
  const nodes = new Map(graph.nodes.map(n => [n.slug, n]))
  const faculties = graph.nodes.filter(n => n.section === 'Подразделение')
  const facultyByChild = new Map<string, GraphNode>()
  const people = new Map<string, GraphNode[]>()
  for (const edge of graph.edges) {
    const child = nodes.get(edge.from)
    const parent = nodes.get(edge.to)
    if (!child || !parent || edge.type !== 'part_of') continue
    if (parent.section === 'Подразделение') facultyByChild.set(child.slug, parent)
    if (child.section === 'Контакт') people.set(parent.slug, [...(people.get(parent.slug) ?? []), child])
  }
  const courses = graph.nodes.filter(n => n.section === 'Курс')
  const streams = graph.nodes.filter(n => n.section === 'Поток')
  const variants = graph.nodes.filter(n => n.section === 'Вариант')
  const searchable = [...faculties, ...graph.nodes.filter(n => n.section === 'Контакт' || n.section === 'Модуль'), ...variants, ...courses, ...streams]
    .map(node => {
      const parent = facultyByChild.get(node.slug)
      const fields = [node.title, shortName(node), node.summary, node.body, courseCode(node), parent && shortName(parent)]
      return { node, text: normalize(fields.join(' ')) }
    })
  return { nodes, faculties, facultyByChild, people, courses, streams, variants, searchable }
}

interface Props {
  graph: GraphData
  root: GraphNode
  share: () => void
  copied: boolean
}

export function ModuleView({ graph, root, share, copied }: Props) {
  const { query } = useLocation()
  const [search, setSearch] = useState('')
  const [list, setList] = useState(false)
  const [collapsed, toggleDetails] = usePanelCollapsed('oum-details-collapsed')
  const stacked = useMediaQuery('(max-width: 880px)')
  const { nodes, faculties, facultyByChild, people, courses, streams, variants, searchable } = useMemo(() => indexModule(graph), [graph])
  const selected = nodes.get(query.get('n') ?? '')
  const view = query.get('view')
  const mode = view === 'courses' || view === 'streams' ? view : 'map'
  const term = query.get('term')
  const faculty = faculties.find(f => f.slug === query.get('faculty'))
  const scope = faculty ?? root
  const details = selected && ['Курс', 'Поток', 'Вариант'].includes(selected.section) ? selected : scope
  const path = graphPath(graph.meta.id)
  const words = normalize(search.trim()).split(/\s+/)
  const searching = !!search.trim()
  const map = !searching && mode === 'map'
  const inFaculty = (node: GraphNode) => !faculty || facultyByChild.get(node.slug) === faculty
  const catalogue = courses.filter(inFaculty)
  const groups = streams.filter(inFaculty)

  function open(view: Mode = 'map', department?: GraphNode, semester?: string, node?: GraphNode) {
    setSearch('')
    const params = new URLSearchParams()
    if (view !== 'map') params.set('view', view)
    if (department) params.set('faculty', department.slug)
    if (semester) params.set('term', semester)
    if (node) params.set('n', node.slug)
    navigate(path + (params.size ? '?' + params : ''))
  }

  function choose(node: GraphNode) {
    const parent = facultyByChild.get(node.slug)
    if (node.section === 'Модуль') open()
    else if (node.section === 'Подразделение') open('map', node)
    else if (node.section === 'Контакт') open('map', parent)
    else if (node.section === 'Вариант') open('map', undefined, undefined, node)
    else if (node.section === 'Поток') open('streams', searching ? parent : faculty, undefined, node)
    else open('courses', searching ? parent : faculty, searching ? node.summary : term ?? undefined, node)
  }

  useEffect(() => {
    if (selected) document.querySelector('.oum-results .current')?.scrollIntoView({ block: 'nearest' })
  }, [selected])

  let results = mode === 'streams' ? groups : catalogue.filter(c => !term || term === c.summary)
  if (searching) results = searchable.filter(item => words.every(w => item.text.includes(w))).map(item => item.node)
  const tabs: [Mode, string][] = [['map', 'Структура'], ['courses', 'Курсы'], ['streams', 'Потоки ИСУ']]
  const date = root.summary.split('|')[1]?.trim()

  return <div className="oum">
    <header className="oum-header">
      <div>
        <nav className="breadcrumbs" aria-label="Путь">
          <a href="/graphs" onClick={linkClick('/graphs')}>Мои графы</a>
          <Icon src={icons.chevronRight} size={14} className="muted" />
          <span>Университет ИТМО</span>
        </nav>
        <h1 className="graph-title">{graph.meta.title}</h1>
        <p>Общеуниверситетский модуль {date && ' · ' + date}</p>
      </div>
      <div className="graph-actions">
        <a className="button" href={path + '?view=graph'} onClick={linkClick(path + '?view=graph')}>Полный граф</a>
        <button className="button primary" onClick={share}><Icon src={icons.shareWhite} size={16} />{copied ? 'Скопировано' : 'Поделиться'}</button>
      </div>
    </header>

    <div className="oum-tools">
      <div className="view-tabs">
        {tabs.map(([key, label]) => <button key={key} aria-pressed={!searching && mode === key} className={!searching && mode === key ? 'active' : ''}
          onClick={() => open(key, faculty)}>{label}</button>)}
      </div>
      <label className="oum-search">
        <Icon src={icons.search} size={16} />
        <input type="search" aria-label="Поиск по всему модулю" placeholder="Факультет, фамилия, курс или группа" value={search}
          onChange={event => setSearch(event.target.value)} onKeyDown={event => { if (event.key === 'Escape') setSearch('') }} />
      </label>
      {!stacked && <PanelToggle side="right" collapsed={collapsed} onToggle={toggleDetails} controls="oum-details" />}
    </div>

    <div className="oum-workspace">
      <section className="oum-canvas" aria-label="Структура модуля">
        <div className="oum-path">
          {searching ? <button onClick={() => setSearch('')}>← Найдено по всему модулю · {results.length}</button> :
            <div>
              {faculty || !map ? <button onClick={() => open()}>← ОУМ «Физика»</button> : <span>Подразделения · {faculties.length}</span>}
              {faculty && <><span>/</span><button onClick={() => open('map', faculty)}>{shortName(faculty)}</button></>}
              {!map && <><span>/</span><span>{mode === 'streams' ? 'Потоки' : term ?? 'Курсы'} · {results.length}</span></>}
            </div>}
          {map && <div className="segmented" role="group" aria-label="Вид структуры">
            <button aria-pressed={!list} className={!list ? 'active' : ''} onClick={() => setList(false)} aria-label="Солнышко" title="Солнышко"><Icon src={icons.networkTab} size={17} /></button>
            <button aria-pressed={list} className={list ? 'active' : ''} onClick={() => setList(true)} aria-label="Список" title="Список"><Icon src={icons.list} size={17} /></button>
          </div>}
        </div>

        {map ? <Sun faculties={faculties} faculty={faculty} list={list} onSelect={node => open('map', node)}>
          {faculty && <FacultyBranch key={faculty.slug} courses={catalogue} streams={groups} term={term} selected={selected}
            onSelect={(section, node) => open('map', faculty, section, node)} />}
        </Sun> :
          <div className="oum-results" key={mode + scope.slug + term + search}>
            {!!results.length && !searching && <p className="oum-note">{mode === 'streams'
              ? 'Выборка ИСУ за весну и осень 2026 года. Факультеты определены предварительно, по обозначениям потоков.'
              : 'Каталог разных лет включает и профильные дисциплины. Участие в ОУМ уточняйте в учебном плане.'}</p>}
            {results.map(node => {
              const department = facultyByChild.get(node.slug)
              const meta = [node.section === 'Курс' ? courseCode(node) : node.section, department && shortName(department), node.summary].filter(Boolean)
              return <button key={node.slug} className={node === selected ? 'current' : ''} onClick={() => choose(node)}>
                <span><small>{meta.join(' · ')}</small><strong>{node.title}</strong></span>
                <Icon src={icons.chevronRight} size={16} />
              </button>
            })}
            {!results.length && <p>{searching ? 'Совпадений нет. Попробуйте фамилию или номер группы.' : 'Для этого подразделения в подборке нет записей.'}</p>}
          </div>}
      </section>

      <ModuleDetails key={details.slug + searching} node={details} people={people.get(scope.slug) ?? []} variants={variants}
        hidden={collapsed && !stacked}
        sourceId={graph.meta.canRename ? graph.meta.id : undefined}
        back={details !== scope ? 'К контактам' : faculty ? 'К модулю' : undefined}
        onBack={() => details !== scope ? open(mode, faculty, term ?? undefined) : open()} />
    </div>
  </div>
}
