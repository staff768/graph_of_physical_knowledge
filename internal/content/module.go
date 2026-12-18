package content

import (
	"fmt"
	"regexp"
	"strings"

	"graph_of_physical_knowledge/internal/domain"
)

// В выгрузке ИТМО разделы портала, карточки и потоки начинаются с заголовка.
// Между последней карточкой и расписанием нет пустой строки.
const moduleHeader = "ОУМ «Физика» Университета ИТМО"

var (
	facultyLine  = regexp.MustCompile("^Раздел учебного портала ОУМ «Физика» — «(.+)»")
	courseLine   = regexp.MustCompile("^Раздел «(.+)» содержит Курс Ф([0-9]+) «(.+)»")
	variantLine  = regexp.MustCompile("^ОУМ «Физика» предлагает вариант «(.+)»[.] (.+)")
	streamLine   = regexp.MustCompile("^ОУМ «Физика» — учебный поток или группа «(.+)»")
	streamLink   = regexp.MustCompile("^«(.+?)» связан с «.+» по обозначению ")
	deanLine     = regexp.MustCompile("^(Декан|Директор) подразделения «(.+)» — (.+)")
	semesterLine = regexp.MustCompile("^Ф[0-9]+ — ([0-9–]+)-й (семестры|семестр)")
	personLine   = regexp.MustCompile("^(?:ОУМ «Физика» возглавляет |Контактное лицо ОУМ «Физика» по учебным вопросам — |За расписание .+ отвечает )(.+?)[.] (?:Рабочая почта|Почта) .+ — (.+)$")
)

// IsModule распознаёт текстовый экспорт по заголовку и разделам портала.
func IsModule(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(text, "\uFEFF")), moduleHeader) &&
		strings.Contains(text, "Раздел учебного портала ОУМ «Физика»")
}

// ParseModule разделяет варианты модуля, многолетний каталог Moodle и выборку расписания ИСУ.
func ParseModule(text string) (Bundle, error) {
	text = strings.TrimPrefix(text, "\uFEFF")
	if !IsModule(text) {
		return Bundle{}, fmt.Errorf("missing ITMO module header")
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var graph domain.Graph
	faculties := make(map[string]string)
	var stream, variant int
	var current *domain.Node
	var body strings.Builder

	// Сохраняем исходные строки для перехода к месту в загруженном TXT.
	flush := func() {
		if current != nil {
			current.Body = strings.TrimSuffix(body.String(), "\n")
			body.Reset()
			current = nil
		}
	}

	add := func(line int, parent, slug, section, title, summary string) *domain.Node {
		flush()
		graph.Nodes = append(graph.Nodes, domain.Node{
			Slug: slug, Title: title, Type: domain.NodeConcept, Section: section, Summary: summary,
			Origin: domain.OriginExplicit, SourceQuote: lines[line],
			SourceLocation: &domain.SourceLocation{Line: line + 1},
		})
		if parent != "" {
			graph.Edges = append(graph.Edges, domain.Edge{From: slug, To: parent, Type: domain.EdgePartOf, Origin: domain.OriginExplicit})
		}
		return &graph.Nodes[len(graph.Nodes)-1]
	}

	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, moduleHeader):
			current = add(i, "", "oum", "Модуль", "ОУМ «Физика»", line)
		case strings.HasPrefix(line, "Варианты ОУМ"), strings.HasPrefix(line, "Каталог физики ИТМО"):
			flush()
		case strings.HasPrefix(line, "Расписание ОУМ"):
			current = add(i, "oum", "schedule", "Расписание", "Расписание ИСУ", line)
		case facultyLine.MatchString(line):
			name := facultyLine.FindStringSubmatch(line)[1]
			if faculties[name] != "" {
				return Bundle{}, fmt.Errorf("duplicate department on line %d", i+1)
			}
			slug := fmt.Sprintf("faculty-%d", len(faculties)+1)
			faculties[name] = slug
			current = add(i, "oum", slug, "Подразделение", name, "")
		case courseLine.MatchString(line):
			m := courseLine.FindStringSubmatch(line)
			if faculties[m[1]] == "" {
				return Bundle{}, fmt.Errorf("unknown department on line %d", i+1)
			}
			current = add(i, faculties[m[1]], "course-"+m[2], "Курс", m[3], "Семестр не указан")
		case variantLine.MatchString(line):
			m := variantLine.FindStringSubmatch(line)
			variant++
			current = add(i, "oum", fmt.Sprintf("variant-%d", variant), "Вариант", m[1], m[2])
		case streamLine.MatchString(line):
			stream++
			current = add(i, "schedule", fmt.Sprintf("stream-%d", stream), "Поток", streamLine.FindStringSubmatch(line)[1], "")
		case current != nil:
			if current.Section == "Поток" {
				if m := streamLink.FindStringSubmatch(line); m != nil && faculties[m[1]] != "" {
					graph.Edges = append(graph.Edges, domain.Edge{From: current.Slug, To: faculties[m[1]], Type: domain.EdgePartOf, Description: line, Origin: domain.OriginInferred})
				}
				if count, ok := strings.CutPrefix(line, "Число пар в выборке — "); ok {
					current.Summary = "Пар в выборке — " + count
					continue
				}
			}
			if m := semesterLine.FindStringSubmatch(line); m != nil && current.Section == "Курс" {
				current.Summary = m[1] + "-й " + m[2]
			}
			body.WriteString(line)
			body.WriteByte('\n')
		}
	}

	flush()
	if len(faculties) == 0 {
		return Bundle{}, fmt.Errorf("no departments in ITMO catalogue")
	}

	// Контакт относится к разделу, где он указан. Подразделение декана
	// может отличаться от названия раздела Moodle.
	for i := range graph.Nodes {
		n := graph.Nodes[i]
		if n.Section != "Модуль" && n.Section != "Подразделение" {
			continue
		}
		var details []string
		contact := 0
		entries := strings.Split(n.Body, "\n")
		for j := 0; j < len(entries); j++ {
			line := entries[j]
			start := n.SourceLocation.Line + j
			role, name, info := parseContact(line)
			if m := deanLine.FindStringSubmatch(line); m != nil {
				role, name = m[1], strings.TrimSuffix(m[3], ".")
				if m[2] != n.Title {
					role += " · " + m[2]
				}
				if j+1 < len(entries) {
					if mail, ok := strings.CutPrefix(entries[j+1], name+" — рабочая почта "); ok {
						info = mail
						j++
					}
				}
			}
			if name == "" {
				details = append(details, line)
				continue
			}
			contact++
			person := add(start, n.Slug, fmt.Sprintf("%s-person-%d", n.Slug, contact), "Контакт", name, role)
			person.Body = info
		}
		graph.Nodes[i].Body = strings.Join(details, "\n")
	}

	if err := Validate(graph); err != nil {
		return Bundle{}, err
	}
	return Bundle{Meta: domain.GraphMeta{ID: "oum-physics", Title: "ОУМ «Физика»", Section: "ОУМ ИТМО", Source: "ИТМО · Каталог и расписание"}, Graph: graph}, nil
}

func parseContact(line string) (role, name, info string) {
	if strings.HasPrefix(line, "РОП ") || strings.HasPrefix(line, "Ответственный ") {
		role, value, _ := strings.Cut(line, " — ")
		name, info, _ = strings.Cut(value, " | ")
		return role, name, info
	}
	m := personLine.FindStringSubmatch(line)
	if m == nil {
		return "", "", ""
	}
	switch {
	case strings.HasPrefix(line, "ОУМ"):
		return "Руководитель модуля", m[1], m[2]
	case strings.HasPrefix(line, "За расписание"):
		return "Расписание бакалавриата", m[1], m[2]
	default:
		return "Учебные вопросы", m[1], m[2]
	}
}
