package builder

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"graph_of_physical_knowledge/internal/document"
	"graph_of_physical_knowledge/internal/domain"
	"graph_of_physical_knowledge/internal/llm"
)

type sourceSpan struct {
	guide                           *guide
	path                            []string
	id, page, file, localPage, line int
	text                            string
}

type part struct {
	spans      []sourceSpan
	image      *llm.Image
	imagePage  int
	imageCount int
}

var numberedParagraph = regexp.MustCompile(`^\s*\d+(?:\.\d+)*\.?\s+\S`)

func (b *Builder) split(doc document.Document) []part {
	parts := make([]part, 0)
	for i, img := range doc.Images {
		parts = append(parts, part{
			image: &llm.Image{MIME: img.MIME, Data: img.Data}, imagePage: i + 1, imageCount: len(doc.Images),
		})
	}
	limit := b.ChunkRunes
	if limit <= 0 {
		limit = 12000
	}
	var current part
	var size, lastID int
	flush := func() {
		if len(current.spans) > 0 {
			parts = append(parts, current)
			current, size = part{}, 0
		}
	}
	for i, page := range doc.Pages {
		if i > 0 && doc.Pages[i-1].File != page.File {
			flush()
		}
		localPage := page.LocalPage
		if localPage == 0 && doc.Pages[len(doc.Pages)-1].File == 0 {
			localPage = page.Number
		}
		var paragraph strings.Builder
		var firstLine int
		emit := func() {
			remaining := paragraph.String()
			paragraph.Reset()
			for remaining != "" {
				nextID := lastID + 1
				header := fmt.Sprintf("[%d]\n", nextID)
				maxText := max(1, limit-utf8.RuneCountInString(header)-2)
				text, rest := cutText(remaining, maxText)
				remaining = rest
				if text == "" {
					continue
				}
				span := sourceSpan{
					id: nextID, page: page.Number, file: page.File, localPage: localPage,
					line: firstLine, text: text,
				}
				cost := utf8.RuneCountInString(header) + utf8.RuneCountInString(text) + 2
				if size+cost > limit {
					flush()
				}
				current.spans = append(current.spans, span)
				size += cost
				lastID = nextID
				firstLine += strings.Count(text, "\n")
			}
		}
		for line, text := range page.Lines() {
			if strings.TrimSpace(text) == "" || numberedParagraph.MatchString(text) || sectionStart.MatchString(text) || paragraph.Len() >= 700 {
				emit()
			}
			if strings.TrimSpace(text) == "" {
				continue
			}
			if paragraph.Len() == 0 {
				firstLine = line + 1
			} else {
				paragraph.WriteByte('\n')
			}
			paragraph.WriteString(text)
		}
		emit()
	}
	flush()
	planDocument(parts)
	return parts
}

// cutText prefers a sentence end, then whitespace, while enforcing the rune budget.
func cutText(text string, limit int) (string, string) {
	runes := []rune(text)
	if len(runes) <= limit {
		return text, ""
	}
	cut, space := limit, 0
	for i := limit - 1; i >= limit/2; i-- {
		if !unicode.IsSpace(runes[i]) {
			continue
		}
		if space == 0 {
			space = i
		}
		if i > 0 && strings.ContainsRune(".!?;", runes[i-1]) {
			cut = i
			break
		}
	}
	if cut == limit && space > 0 {
		cut = space
	}
	return string(runes[:cut]), string(runes[cut:])
}

func (p part) label() string {
	if p.image != nil {
		return fmt.Sprintf("страница %d из %d", p.imagePage, p.imageCount)
	}
	first, last := p.spans[0], p.spans[len(p.spans)-1]
	prefix := fmt.Sprintf("файл %d", first.file+1)
	switch {
	case first.localPage == 0:
		return fmt.Sprintf("%s, строки %d–%d", prefix, first.line, last.line+strings.Count(last.text, "\n"))
	case first.localPage == last.localPage:
		return fmt.Sprintf("%s, страница %d", prefix, first.localPage)
	default:
		return fmt.Sprintf("%s, страницы %d–%d", prefix, first.localPage, last.localPage)
	}
}

func (p part) bisect() (part, part, bool) {
	if len(p.spans) > 1 {
		total := 0
		for _, span := range p.spans {
			total += utf8.RuneCountInString(span.text)
		}
		cut, size := 1, 0
		for i, span := range p.spans[:len(p.spans)-1] {
			size += utf8.RuneCountInString(span.text)
			cut = i + 1
			if size >= total/2 {
				break
			}
		}
		return part{spans: p.spans[:cut]}, part{spans: p.spans[cut:]}, true
	}
	if len(p.spans) == 1 {
		span := p.spans[0]
		length := utf8.RuneCountInString(span.text)
		if length > 1 {
			left, right := span, span
			left.text, right.text = cutText(span.text, length/2)
			right.line += strings.Count(left.text, "\n")
			if strings.TrimSpace(left.text) != "" && strings.TrimSpace(right.text) != "" {
				return part{spans: []sourceSpan{left}}, part{spans: []sourceSpan{right}}, true
			}
		}
	}
	return part{}, part{}, false
}

func (b *Builder) extract(ctx context.Context, res *Result, draft *Draft, p part, index, total, depth int, progress Progress) error {
	label := p.label()
	note := fmt.Sprintf("часть %d из %d · %s", index, total, label)
	if p.image != nil {
		note = label
	}
	if depth > 0 {
		note += fmt.Sprintf(" · повтор после деления (%d/3)", depth)
	}
	report := func() { progress(StageExtracting, note) }
	report()

	var user strings.Builder
	user.WriteString(p.context())
	var images []llm.Image
	if p.image != nil {
		fmt.Fprintf(&user, "Страница %d из %d конспекта — на изображении. Укажи page = %d.", p.imagePage, p.imageCount, p.imagePage)
		images = []llm.Image{*p.image}
	} else {
		for _, span := range p.spans {
			fmt.Fprintf(&user, "[%d]\n%s\n\n", span.id, span.text)
		}
	}

	extractor := *b
	extractor.Log = b.log().With("range", label, "fragment", index, "split_depth", depth)
	var next Draft
	err := extractor.ask(ctx, res, "extract", p.instruction(), user.String(), images, &next, report)
	if errors.Is(err, errTruncated) {
		if depth < 3 {
			if left, right, ok := p.bisect(); ok {
				if err := b.extract(ctx, res, draft, left, index, total, depth+1, progress); err != nil {
					return err
				}
				return b.extract(ctx, res, draft, right, index, total, depth+1, progress)
			}
		}
		return &IncompleteExtraction{Range: label}
	}
	if err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}

	p.resolveSources(&next)
	p.classify(&next)
	for i := range next.Nodes {
		next.Nodes[i].fragment = index
	}
	merge(draft, next, p.image != nil)
	return nil
}

func (p part) resolveSources(draft *Draft) {
	if p.image != nil {
		for i := range draft.Nodes {
			n := &draft.Nodes[i]
			if n.Origin != "inferred" {
				n.Quote = strings.TrimSpace(n.Quote)
				if n.Quote != "" {
					n.Origin = "explicit"
				}
				n.Page = p.imagePage
				n.SourceLocation = &domain.SourceLocation{File: p.imagePage - 1, Page: 1}
			}
		}
		for i := range draft.Edges {
			e := &draft.Edges[i]
			if strings.TrimSpace(e.Quote) != "" && e.Origin != "inferred" {
				e.Origin = "explicit"
				e.location = &domain.SourceLocation{File: p.imagePage - 1, Page: 1}
				e.photo = true
			}
		}
		return
	}
	spans := make(map[int]*sourceSpan, len(p.spans))
	for i := range p.spans {
		span := &p.spans[i]
		spans[span.id] = span
	}
	nodes := draft.Nodes[:0]
	for _, candidate := range draft.Nodes {
		candidate.source = spans[candidate.Source]
		if candidate.source == nil && candidate.Origin == "explicit" && len([]rune(squash(candidate.Quote))) >= 3 {
			for i := range p.spans {
				span := &p.spans[i]
				if (candidate.Page == 0 || candidate.Page == span.page) && strings.Contains(squash(span.text), squash(candidate.Quote)) {
					candidate.source = span
					candidate.SourceLocation = span.reference(candidate.Quote)
					break
				}
			}
		}
		kind := strings.ToLower(strings.TrimSpace(candidate.Kind))
		if (kind == "person" || kind == "contact") &&
			(candidate.source == nil || !strings.Contains(squash(candidate.source.text), squash(candidate.Title))) {
			continue
		}
		nodes = append(nodes, candidate)
		node := &nodes[len(nodes)-1]
		if node.source == nil {
			continue
		}
		span := node.source
		node.Origin = string(domain.OriginExplicit)
		node.Page = span.page
		if node.SourceLocation == nil {
			node.Quote, node.SourceLocation = span.evidence(node.Title, node.Formula)
		}
	}
	draft.Nodes = nodes
	names := make(map[string]string, len(nodes))
	for _, n := range nodes {
		names[n.Slug] = n.Title
	}
	for i := range draft.Edges {
		edge := &draft.Edges[i]
		if edge.Source == 0 && edge.Origin == "explicit" && len([]rune(squash(edge.Quote))) >= 3 {
			for i := range p.spans {
				if strings.Contains(squash(p.spans[i].text), squash(edge.Quote)) {
					edge.location = p.spans[i].reference(edge.Quote)
					break
				}
			}
		}
		if span := spans[edge.Source]; span != nil {
			edge.Origin = string(domain.OriginExplicit)
			if len(strings.Fields(edge.Quote)) < 2 || !strings.Contains(span.text, edge.Quote) {
				edge.Quote, edge.location = span.evidence(names[edge.From], names[edge.To])
			} else {
				edge.location = span.reference(edge.Quote)
			}
		}
	}
}

func sourceExcerpt(text string, limit int) string {
	excerpt, _ := cutText(strings.TrimSpace(text), limit)
	return strings.TrimSpace(excerpt)
}
