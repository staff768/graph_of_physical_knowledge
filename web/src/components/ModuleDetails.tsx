import { useState } from 'react'
import type { GraphNode } from '../api'
import { Icon } from './Icon'
import { SourceLinks } from './ConceptPanel'
import { icons } from '../icons'

const email = /[\w.+-]+@[\w.-]+\.[a-z]+/i
const url = /https?:\/\/[^\s|]+/g
const phone = /\+7 \(\d+\) [\d-]+/
const lines = (node: GraphNode) => node.body?.split('\n').filter(Boolean) ?? []

function External({ href, label }: { href: string; label: string }) {
  return <a className="oum-link" href={href} target="_blank" rel="noreferrer">{label}<Icon src={icons.moveUpRight} size={14} /></a>
}

function Contacts({ node, people }: { node: GraphNode; people: GraphNode[] }) {
  const hasProgram = people.some(p => p.summary.startsWith('РОП'))
  return <>
    {people.map(person => {
      const mail = person.body?.match(email)?.[0]
      const source = person.body?.match(url)?.[0]
      return <div key={person.slug} className="oum-person">
        <span className="oum-label">{person.summary}</span>
        <strong>{person.title}</strong>
        {mail && <a href={'mailto:' + mail}>{mail}</a>}
        {source && <External href={source} label="Источник о программе" />}
      </div>
    })}
    {lines(node).filter(line => email.test(line)).map(line => {
      const address = line.match(email)![0]
      const number = line.match(phone)?.[0]
      return <div className="oum-person" key={line}>
        <span className="oum-label">{line.split(' — ')[0]}</span>
        <a href={'mailto:' + address}>{address}</a>
        {number && <>
          <a href={'tel:' + number.replace(/[^\d+]/g, '')}>{number}</a>
          <span>{line.split(number + ', ')[1]}</span>
        </>}
      </div>
    })}
    {node.section === 'Подразделение' && <>
      {!hasProgram && <p className="oum-note">РОП в подборке не указан.</p>}
      {!people.some(p => p.summary.startsWith('Ответственный')) && <p className="oum-note">Ответственный за ОУМ в подразделении не указан.</p>}
    </>}
  </>
}

function Resources({ node }: { node: GraphNode }) {
  const resources = new Map<string, string>()
  for (const line of lines(node)) {
    for (const part of line.split(' | ')) {
      for (const href of part.match(url) ?? []) {
        const label = part.split(' — ')[0].replace(' ОУМ «Физика»', '')
        if (!URL.canParse(href)) continue
        let title = label.length < 42 && !label.startsWith('http') ? label : new URL(href).hostname
        if (href.includes('/personality/')) title = 'Профиль на сайте ИТМО'
        if (href.includes('news.itmo.ru/')) title = 'Новости о модуле'
        if (href.includes('edu.itmo.ru/ru/core_modules/')) title = 'Описание модуля'
        if (href.includes('study-bachelors/')) title = 'Учебный план'
        if (href.includes('edu.itmo.ru/ru/schedule/')) title = 'Расписание ИТМО'
        if (href.includes('/dekanat_')) title = 'Деканат на сайте ИТМО'
        resources.set(href, title)
      }
    }
  }
  if (!resources.size) return null
  return <div className="oum-links">
    {[...resources].map(([href, label]) => <External key={href} href={href} label={label} />)}
  </div>
}

function ProgrammeNotes({ node }: { node: GraphNode }) {
  const notes = lines(node)
    .filter(line => !email.test(line) && !/^(Каталог Moodle|Страница ИТМО)/.test(line))
    .map(line => line.split('http')[0].trim()).filter(Boolean)
  if (!notes.length) return null
  return <details>
    <summary>Направления подготовки</summary>
    {notes.map(note => <p key={note}>{note}</p>)}
  </details>
}

function Lessons({ node }: { node: GraphNode }) {
  return <>
    <p className="oum-note">{node.summary}. Выборка ИСУ неполная. Связи с подразделениями установлены предварительно по сокращениям.</p>
    {lines(node).map((line, i) => {
      const [description, schedule] = line.split('». ').slice(-2)
      if (!schedule) return <p className="oum-note" key={i}>{line}</p>
      const [person, kind] = description.split(' — ')
      const [time, weeks] = schedule.split(' Недели ИСУ — ')
      return <div key={i} className="oum-person">
        <span className="oum-label">{kind?.split(' по дисциплине')[0]}</span>
        <strong>{person}</strong>
        <span>{time}</span>
        {weeks && <details><summary>Недели и даты</summary><p>{weeks.replaceAll(',', ', ').replaceAll('  ', ' ')}</p></details>}
      </div>
    })}
    <External href="https://isu.ifmo.ru/" label="Расписание в ИСУ" />
  </>
}

function Course({ node }: { node: GraphNode }) {
  return <>
    {lines(node).filter(line => !line.includes('http')).map((line, i) => {
      const [key, ...rest] = line.split(' — ')
      if (!rest.length || /^Ф\d+$/.test(key)) return <p className="oum-note" key={i}>{line}</p>
      return <div className="oum-person" key={i}>
        <span className="oum-label">{key.replace(/ для курса Ф\d+/, '')}</span>
        <span>{rest.join(' — ')}</span>
      </div>
    })}
    <Resources node={node} />
  </>
}

interface Props {
  hidden: boolean
  sourceId?: string
  node: GraphNode
  people: GraphNode[]
  variants: GraphNode[]
  back?: string
  onBack: () => void
}

export function ModuleDetails({ node, people, variants, back, onBack, sourceId, hidden }: Props) {
  const faculty = node.section === 'Подразделение'
  const root = node.section === 'Модуль'
  const [tab, setTab] = useState('Контакты')
  return <aside id="oum-details" className="oum-details" aria-label="Подробности" hidden={hidden}>
    {back && <button className="oum-back" onClick={onBack}>← {back}</button>}
    <h2>{root ? 'О модуле' : node.title}</h2>
    {(root || faculty) && <>
      <div className="view-tabs oum-info-tabs">
        {['Контакты', 'Сайты', ...(root && variants.length ? ['Варианты'] : [])].map(label =>
          <button key={label} aria-pressed={tab === label} className={tab === label ? 'active' : ''} onClick={() => setTab(label)}>{label}</button>
        )}
      </div>
      {tab === 'Контакты' && <>
        {faculty && lines(node).filter(line => line.includes('Преемственность')).map(line => <p className="oum-note" key={line}>{line}</p>)}
        <Contacts node={node} people={people} />
      </>}
      {tab === 'Сайты' && <>
        <Resources node={node} />
        {faculty && <ProgrammeNotes node={node} />}
      </>}
      {tab === 'Варианты' && variants.map(variant =>
        <details key={variant.slug}>
          <summary>{variant.title}</summary>
          <p>{variant.summary}</p>
          {lines(variant).map(line => <p key={line}>{line.replace(/^Вариант «.+?», /, '').replace(' включает раздел ', ' · ')}</p>)}
        </details>
      )}
    </>}
    {node.section === 'Курс' && <Course node={node} />}
    {node.section === 'Поток' && <Lessons node={node} />}
    {node.section === 'Вариант' && <>
      <p>{node.summary}</p>
      {lines(node).map(line => <p key={line}>{line}</p>)}
    </>}
    {sourceId && node.sourceLocation && <p><SourceLinks graphId={sourceId} slug={node.slug} location={node.sourceLocation} /></p>}
  </aside>
}
