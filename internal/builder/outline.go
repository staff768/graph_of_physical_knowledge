package builder

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"graph_of_physical_knowledge/internal/domain"
)

type guide struct {
	profile string
	titles  []string
}

var heading = regexp.MustCompile(`(?i)^\s*(?:(?:глава|раздел|статья|тема|лекция)\s+)?(\d+(?:\.\d+)*)[.)]?\s+(.+)$`)
var sectionStart = regexp.MustCompile(`(?i)^\s*(?:(?:глава|раздел|статья|тема|лекция)\s+\d+|#{1,6}\s+)`)
var markdownHeading = regexp.MustCompile(`^(#{1,6})\s+(.+)$`)
var regulation = regexp.MustCompile(`(?i)регламент|устав|полномочи|обязан|ответственн|утвержда|должност|деканат|подразделен|порядок\s+\pL+`)
var study = regexp.MustCompile(`(?i)конспект|лекци|физик|закон\s+\pL+|формул|величин|измеряется|[a-zα-ω]\s*=`)

// Build a bounded, per-file table of contents before extracting any chunks.
// Spans retain their context even when a request has to be bisected.
func planDocument(parts []part) {
	plans := map[int]*guide{}
	var path []string
	lastFile := -1
	for _, p := range parts {
		for i := range p.spans {
			span := &p.spans[i]
			if lastFile != span.file {
				path = nil
				lastFile = span.file
			}
			if plans[span.file] == nil {
				plans[span.file] = &guide{profile: "general"}
			}
			g := plans[span.file]
			span.guide = g
			if regulation.MatchString(span.text) && g.profile != "study" {
				g.profile = "regulation"
			}
			if study.MatchString(span.text) && (g.profile == "general" || strings.Contains(span.text, "=")) {
				g.profile = "study"
			}
			first, _, _ := strings.Cut(strings.TrimSpace(span.text), "\n")
			m := heading.FindStringSubmatch(first)
			depth := 0
			if m != nil {
				depth = strings.Count(m[1], ".")
			} else if m = markdownHeading.FindStringSubmatch(first); m != nil {
				depth = len(m[1]) - 1
			}
			if m != nil && utf8.RuneCountInString(m[2]) <= 82 && !strings.HasSuffix(m[2], ".") {
				depth = min(depth, len(path), 5)
				path = append(slices.Clone(path[:depth]), strings.TrimSpace(m[2]))
				if len(g.titles) < 20 && depth == 0 {
					g.titles = append(g.titles, path[0])
				}
			}
			span.path = path
		}
	}
}

func (p part) instruction() string {
	if p.image != nil {
		return extractPrompt + photoPrompt
	}
	if len(p.spans) == 0 || p.spans[0].guide == nil {
		return extractPrompt
	}
	g := p.spans[0].guide
	hint := map[string]string{
		"regulation": "Выделяй органы, должности, конкретные действия, условия, исключения, сроки и контакты. Сохраняй номер пункта. Для срока укажи kind deadline, для условия kind condition и одноимённый тип связи от соответствующего действия. Не домысливай обязанности.",
		"study":      "Группируй по темам и подтемам, связывай определения, законы, обозначения, формулы, единицы и примеры.",
		"general":    "Группируй по темам документа, не навязывай предметную область.",
	}[g.profile]
	return extractPrompt + "\n" + hint
}

// Use heading names as data, never as system instructions.
func (p part) context() string {
	if len(p.spans) == 0 || p.spans[0].guide == nil {
		return ""
	}
	first := p.spans[0]
	return fmt.Sprintf("Ориентир для группировки, не источник фактов. Разделы файла: %q. Начало фрагмента: %q.\n", first.guide.titles, first.path)
}

func (p part) classify(d *Draft) {
	profile := d.Profile
	if profile != "study" && profile != "regulation" && profile != "general" {
		profile = "general"
		if len(p.spans) > 0 && p.spans[0].guide != nil {
			profile = p.spans[0].guide.profile
		}
	}
	for i := range d.Nodes {
		n := &d.Nodes[i]
		n.profile = profile
		if len(n.Path) == 0 && n.source != nil {
			n.Path = n.source.path
		}
		var clean []string
		for _, title := range n.Path {
			title = strings.Join(strings.Fields(title), " ")
			if title != "" && !strings.EqualFold(title, d.Title) && !slices.Contains(clean, title) && utf8.RuneCountInString(title) <= 100 {
				clean = append(clean, title)
			}
			if len(clean) == 10 {
				break
			}
		}
		n.Path = clean
	}
}

func cite(all []domain.Citation, loc *domain.SourceLocation, quote string, photo bool) []domain.Citation {
	if loc == nil || strings.TrimSpace(quote) == "" {
		return all
	}
	c := domain.Citation{SourceLocation: *loc, Quote: strings.TrimSpace(quote), Unverified: photo}
	if !slices.Contains(all, c) {
		all = append(all, c)
	}
	return all
}

func (s *sourceSpan) reference(quote string) *domain.SourceLocation {
	line := s.line
	// A quote can start midway through one line and end on another.
	// Use byte offsets in the same normalized text for both sides.
	if q := squash(quote); q != "" {
		start := strings.Index(squash(s.text), q)
		if start >= 0 {
			for text := range strings.SplitSeq(s.text, "\n") {
				start -= len(squash(text))
				if start < 0 {
					break
				}
				line++
			}
		}
	}
	return &domain.SourceLocation{File: s.file, Page: s.localPage, Line: line}
}

// Prefer a sentence mentioning both endpoints over a heading. Retain the
// physical line where the excerpt starts, including for multi-line evidence.
func (s *sourceSpan) evidence(labels ...string) (string, *domain.SourceLocation) {
	lines := strings.Split(s.text, "\n")
	best, score := 0, -1
	for i, line := range lines {
		hits := 0
		for _, label := range labels {
			label, symbol, _ := strings.Cut(label, " · ")
			if symbol == "" && len([]rune(label)) == 1 {
				symbol, label = label, ""
			}
			if (label != "" && strings.Contains(squash(line), squash(label))) ||
				(symbol != "" && strings.Contains(line, symbol)) {
				hits += 4
			}
		}
		if len(strings.Fields(line)) >= 4 {
			hits++
		}
		if i+1 < len(lines) && (heading.MatchString(line) || markdownHeading.MatchString(line)) {
			hits -= 3
		}
		if hits > score {
			score, best = hits, i
		}
	}
	start, end := best, best+1
	if len(strings.Fields(lines[best])) < 4 || heading.MatchString(lines[best]) {
		if end < len(lines) {
			end++
		} else if start > 0 {
			start--
		}
	}
	quote := sourceExcerpt(strings.Join(lines[start:end], "\n"), 400)
	return quote, &domain.SourceLocation{File: s.file, Page: s.localPage, Line: s.line + start}
}
