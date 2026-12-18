import { graphPath, useGraphs } from '../graphs'
import { Icon } from '../components/Icon'
import { icons } from '../icons'
import { linkClick } from '../router'

const demoLink = graphPath('oum-physics')

const steps = [
  { icon: icons.fileUp, title: 'Документы', text: 'PDF, DOCX, TXT или фото страниц' },
  { icon: icons.sparkles, title: 'ИИ читает', text: 'Находит понятия и цитаты из документов' },
  { icon: icons.network, title: 'Граф', text: 'Соединяет сведения из разных документов' },
  { icon: icons.fileText, title: 'Разбор', text: 'Цепочка причин и рассказ простыми словами' },
]

const reasons = [
  { title: 'Видно, откуда что следует', text: 'Выберите понятие, чтобы увидеть его предпосылки и следствия.' },
  { title: 'Переход к источнику', text: 'Ссылка в карточке открывает нужную страницу и подсвечивает строку цитаты.' },
  { title: 'Дополнения модели', text: 'Пунктир отмечает связи, которые предложила модель.' },
]

export function LandingPage() {
  const { graphs } = useGraphs()
  const ownGraphs = graphs?.filter((g) => !g.demo).length ?? 0
  return (
    <div className="landing">
      <header className="landing-bar">
        <a className="landing-brand" href="/" onClick={linkClick('/')}>
          <img src={icons.brand} width={24} height={26} alt="" aria-hidden />
          Граф знаний
        </a>
        <nav className="landing-links" aria-label="Разделы">
          <a href={demoLink} onClick={linkClick(demoLink)}>
            ОУМ «Физика»
          </a>
          <a href="/graphs" onClick={linkClick('/graphs')}>
            Мои графы{ownGraphs > 0 && <span className="landing-count">{ownGraphs}</span>}
          </a>
          <a className="button primary small-button" href="/new" onClick={linkClick('/new')}>
            Начать
          </a>
        </nav>
      </header>

      <section className="landing-hero">
        <div className="landing-hero-text">
          <p className="landing-eyebrow">Граф знаний</p>
          <h1 className="landing-title">Общий граф знаний из ваших документов</h1>
          <p className="landing-lead">
            Загрузите документы по одной теме. Граф объединит понятия и покажет связи между ними. Из карточки понятия можно перейти к месту в источнике.
          </p>
          <div className="landing-actions">
            <a className="button primary landing-cta" href="/new" onClick={linkClick('/new')}>
              Построить граф
              <Icon src={icons.arrowRight} size={16} />
            </a>
            <a className="button landing-cta" href={demoLink} onClick={linkClick(demoLink)}>
              Открыть ОУМ «Физика»
            </a>
          </div>
        </div>
        <HeroGraph />
      </section>

      <section className="landing-section">
        <h2 className="landing-h2">Как это работает</h2>
        <ol className="landing-steps">
          {steps.map((s, i) => (
            <li key={s.title} className="landing-step">
              <span className="landing-step-icon">
                <Icon src={s.icon} size={20} className="accent" />
              </span>
              <span className="landing-step-n">0{i + 1}</span>
              <h3>{s.title}</h3>
              <p>{s.text}</p>
            </li>
          ))}
        </ol>
      </section>

      <section className="landing-section">
        <ul className="landing-reasons">
          {reasons.map((r) => (
            <li key={r.title}>
              <h3>{r.title}</h3>
              <p>{r.text}</p>
            </li>
          ))}
        </ul>
      </section>

      <section className="landing-final">
        <h2 className="landing-h2">Начните со своих документов</h2>
        <p>Около минуты на страницу. Регистрация не нужна.</p>
        <div className="landing-actions">
          <a className="button primary landing-cta" href="/new" onClick={linkClick('/new')}>
            Загрузить документы
          </a>
        </div>
      </section>

      <footer className="landing-footer">Граф знаний · 2026</footer>
    </div>
  )
}

// Фрагмент карты модуля со ссылкой на интерактивный пример.
const preview = [
  { title: 'Андрей Кудлис', role: 'Руководитель модуля', x: 110, y: 58 },
  { title: 'Яна Музыченко', role: 'Учебные вопросы', x: 480, y: 58 },
  { title: 'Физический факультет', role: 'Деканат и курсы', x: 110, y: 280 },
  { title: 'Анна Назарова', role: 'Расписание', x: 480, y: 280 },
]

function HeroGraph() {
  return (
    <a className="hero-graph" href={demoLink} onClick={linkClick(demoLink)} aria-label="Карта модуля физики ИТМО">
      <svg viewBox="0 0 590 338" aria-hidden="true">
        {preview.map(({ title, role, x, y }, i) => (
          <g key={title}>
            <g className="hero-edge" style={{ animationDelay: `${i * 0.12}s` }}>
              <path d={`M295 169 L${x} ${y}`} pathLength={1} />
            </g>
            <g className="hero-node" textAnchor="middle" style={{ animationDelay: `${i * 0.12}s` }}>
              <rect x={x - 99} y={y - 34} width="198" height="68" rx="12" />
              <text className="hero-node-title" x={x} y={y - 3}>{title}</text>
              <text className="hero-node-sub" x={x} y={y + 18}>{role}</text>
            </g>
          </g>
        ))}
        <g className="hero-node target" textAnchor="middle">
          <circle cx="295" cy="169" r="77" fill="var(--accent-soft)" />
          <circle cx="295" cy="169" r="68" fill="var(--accent)" />
          <text x="295" y="156" className="hero-node-title">ОУМ</text>
          <text x="295" y="187" fill="var(--on-accent)" fontSize="26" fontFamily="var(--font-serif)">Физика</text>
        </g>
      </svg>
    </a>
  )
}
