// Package builder строит граф знаний по тексту конспекта с помощью языковой модели.
//
// Схема работы: конспект режется на части → модель извлекает узлы и связи в JSON →
// цитаты сверяются с текстом → граф проверяется валидатором контента, ошибки
// отправляются модели на исправление, остаток исправляется детерминированно →
// отдельный проход ищет ошибки в формулах.
package builder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"graph_of_physical_knowledge/internal/content"
	"graph_of_physical_knowledge/internal/document"
	"graph_of_physical_knowledge/internal/domain"
	"graph_of_physical_knowledge/internal/llm"
)

// ErrNoPhysics — модель не нашла в конспекте физических понятий.
var ErrNoPhysics = errors.New("no physics concepts found")

var errTruncated = errors.New("ответ модели оборвался на лимите токенов")

// IncompleteExtraction describes a required fragment that exceeded the response limit.
type IncompleteExtraction struct {
	Range string
}

func (e *IncompleteExtraction) Error() string {
	return fmt.Sprintf("%s: %v", e.Range, errTruncated)
}

func (e *IncompleteExtraction) Unwrap() error { return errTruncated }

// Этапы построения для отображения пользователю.
const (
	StageReading    = "reading"
	StageExtracting = "extracting"
	StageLinking    = "linking"
	StageChecking   = "checking"
)

// Progress сообщает о смене этапа; note — подробность для пользователя.
type Progress func(stage, note string, batches *domain.BatchProgress)

type Builder struct {
	LLM llm.Client
	Log *slog.Logger
	// CheckPhysics включает отдельный проход проверки формул.
	CheckPhysics bool
	// ChunkRunes — размер части конспекта в символах для одного запроса.
	ChunkRunes                          int
	ExtractConcurrency, LinkConcurrency int
}

type Result struct {
	Title   string
	Section string
	Graph   domain.Graph
	Usage   llm.Usage
	// Fixes — что пришлось исправить автоматически (для логов и eval).
	Fixes []string
}

// Draft — граф в том виде, в котором его возвращает модель.
type Draft struct {
	Profile string      `json:"profile,omitempty"`
	Title   string      `json:"title"`
	Section string      `json:"section"`
	Nodes   []DraftNode `json:"nodes"`
	Edges   []DraftEdge `json:"edges"`
}

type DraftNode struct {
	profile        string
	Path           []string `json:"path,omitempty"`
	sources        []domain.Citation
	SourceLocation *domain.SourceLocation `json:"-"`
	Source         int                    `json:"source,omitempty"`
	Kind           string                 `json:"kind,omitempty"`
	Scope          string                 `json:"scope,omitempty"`
	source         *sourceSpan
	fragment       int
	Slug           string `json:"slug"`
	Type           string `json:"type"`
	Title          string `json:"title"`
	Summary        string `json:"summary"`
	Formula        string `json:"formula,omitempty"`
	Unit           string `json:"unit,omitempty"`
	Origin         string `json:"origin"`
	Quote          string `json:"quote,omitempty"`
	Page           int    `json:"page,omitempty"`
	Note           string `json:"note,omitempty"`
}

type DraftEdge struct {
	location    *domain.SourceLocation
	photo       bool
	Source      int    `json:"source,omitempty"`
	From        string `json:"from"`
	To          string `json:"to"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
	Origin      string `json:"origin"`
	Quote       string `json:"quote,omitempty"`
	Note        string `json:"note,omitempty"`
}

func (b *Builder) log() *slog.Logger {
	if b.Log != nil {
		return b.Log
	}
	return slog.New(slog.DiscardHandler)
}

// Build строит граф по документу. progress может быть nil.
func (b *Builder) Build(ctx context.Context, doc document.Document, progress Progress) (Result, error) {
	if len(doc.Pages) == 1 && content.IsModule(doc.Pages[0].OriginalText) {
		module, err := content.ParseModule(doc.Pages[0].OriginalText)
		return Result{Title: module.Meta.Title, Section: module.Meta.Section, Graph: module.Graph}, err
	}
	if progress == nil {
		progress = func(string, string, *domain.BatchProgress) {}
	}
	var res Result
	var draft Draft

	parts := b.split(doc)
	batches, err := runBatches(ctx, len(parts), b.ExtractConcurrency, StageExtracting, progress, &res,
		func(ctx context.Context, i int, stats *Result, report func(string)) ([]Draft, error) {
			var pieces []Draft
			err := b.extract(ctx, stats, &pieces, parts[i], i+1, len(parts), 0, report)
			return pieces, err
		})
	if err != nil {
		return res, err
	}
	for i, pieces := range batches {
		for _, piece := range pieces {
			merge(&draft, piece, parts[i].image != nil)
		}
	}
	if len(draft.Nodes) < 2 {
		return res, ErrNoPhysics
	}

	ground(&draft, doc, &res)
	progress(StageLinking, fmt.Sprintf("найдено %d %s, проверяю связи", len(draft.Nodes), plural(len(draft.Nodes), "понятие", "понятия", "понятий")), nil)
	// Optional model passes must leave time for graph validation and persistence.
	extraCtx := ctx
	if deadline, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		extraCtx, cancel = context.WithDeadline(ctx, deadline.Add(-15*time.Second))
		defer cancel()
	}
	b.link(extraCtx, &draft, &res, progress)
	if err := ctx.Err(); err != nil {
		return res, err
	}
	g := enforce(b.toGraph(&draft, &res), &res)
	if len(g.Nodes) < 2 {
		return res, ErrNoPhysics
	}
	if err := content.Validate(g); err != nil {
		return res, fmt.Errorf("validate graph: %w", err)
	}

	if b.CheckPhysics && extraCtx.Err() == nil {
		b.checkPhysics(extraCtx, &g, &res, progress)
	}
	if extraCtx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
		res.Fixes = append(res.Fixes, "время на дополнительную проверку графа истекло")
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}

	g = consolidateStudy(g, &res)
	if err := content.Validate(g); err != nil {
		return res, fmt.Errorf("validate consolidated graph: %w", err)
	}
	res.Title = strings.TrimSpace(draft.Title)
	res.Section = strings.TrimSpace(draft.Section)
	res.Graph = g
	return res, nil
}

// ask отправляет запрос модели и разбирает JSON-ответ в out.
// Сбои провайдера и лимиты повторяются с паузой.
func (b *Builder) ask(ctx context.Context, res *Result, task, system, user string, images []llm.Image, out any, onRetry func()) error {
	req := llm.Request{
		Task: task,
		Messages: []llm.Message{
			{Role: "system", Text: system},
			{Role: "user", Text: user, Images: images},
		},
		JSON:        true,
		MaxTokens:   9000,
		Temperature: 0.1,
	}
	var resp llm.Response
	var err error
	for attempt, delay := 0, 2*time.Second; attempt < 3; attempt, delay = attempt+1, delay*3 {
		if attempt > 0 && onRetry != nil {
			onRetry()
		}
		start := time.Now()
		requestCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		resp, err = b.LLM.Complete(requestCtx, req)
		cancel()
		res.Usage.InputTokens += resp.Usage.InputTokens
		res.Usage.OutputTokens += resp.Usage.OutputTokens
		b.log().Info("llm call", "task", task, "model", b.LLM.Name(), "duration", time.Since(start).Round(time.Millisecond),
			"in", resp.Usage.InputTokens, "out", resp.Usage.OutputTokens, "truncated", resp.Truncated, "attempt", attempt+1, "err", err)
		if err == nil || !llm.Retryable(err) || attempt == 2 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	if err != nil {
		return err
	}
	if resp.Truncated {
		return fmt.Errorf("%s: %w (%d на выходе)", task, errTruncated, resp.Usage.OutputTokens)
	}
	if err := parseJSON(resp.Text, out); err != nil {
		return fmt.Errorf("%s: model returned invalid JSON: %w", task, err)
	}
	return nil
}

// parseJSON достаёт JSON-объект из ответа, даже если модель обернула его в ```json.
func parseJSON(text string, out any) error {
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end < start {
		return errors.New("no JSON object in response")
	}
	return json.Unmarshal([]byte(text[start:end+1]), out)
}

// merge resolves local IDs before appending edges. An ID may be reused independently
// in each response, including after an overlong request was split in two.
func merge(draft *Draft, next Draft, fromPhoto bool) {
	if draft.Title == "" {
		draft.Title = next.Title
	}
	if draft.Section == "" {
		draft.Section = next.Section
	}
	used := make(map[string]bool, len(draft.Nodes))
	byIdentity := make(map[string]int, len(draft.Nodes))
	for i, n := range draft.Nodes {
		used[n.Slug] = true
		if key := identityKey(n); key != "" {
			byIdentity[key] = i
		}
	}
	ids := make(map[string]string, len(next.Nodes))
	for _, n := range next.Nodes {
		id := strings.TrimSpace(n.Slug)
		if id == "" || ids[id] != "" {
			continue
		}
		normalizeQuantity(&n)
		n.sources = cite(n.sources, n.SourceLocation, n.Quote, fromPhoto)
		key := identityKey(n)
		if i, ok := byIdentity[key]; ok {
			existing := &draft.Nodes[i]
			existing.sources = cite(existing.sources, n.SourceLocation, n.Quote, fromPhoto)
			if existing.Type == "concept" && n.Type != "concept" {
				existing.Type, existing.Kind = n.Type, n.Kind
			}
			if len(existing.Path) == 0 {
				existing.Path = n.Path
			}
			ids[id] = existing.Slug
			if n.SourceLocation != nil && (existing.SourceLocation == nil || (existing.Quote == "" && n.Quote != "")) {
				existing.SourceLocation, existing.Page, existing.Quote = n.SourceLocation, n.Page, n.Quote
				existing.Source, existing.source, existing.Origin = n.Source, n.source, n.Origin
			}
			if existing.Formula == "" {
				existing.Formula = n.Formula
			}
			if existing.Unit == "" {
				existing.Unit = n.Unit
			}
			continue
		}
		n.Slug = cleanSlug(id)
		for i := len(draft.Nodes) + 1; n.Slug == "" || used[n.Slug]; i++ {
			n.Slug = fmt.Sprintf("node-%d", i)
		}
		ids[id], used[n.Slug] = n.Slug, true
		if key != "" {
			byIdentity[key] = len(draft.Nodes)
		}
		draft.Nodes = append(draft.Nodes, n)
	}
	for _, e := range next.Edges {
		from, to := ids[e.From], ids[e.To]
		if fromPhoto && from == "" && used[e.From] {
			from = e.From
		}
		if fromPhoto && to == "" && used[e.To] {
			to = e.To
		}
		if from != "" && to != "" && from != to {
			e.From, e.To = from, to
			draft.Edges = append(draft.Edges, e)
		}
	}
}

func identityKey(n DraftNode) string {
	name := strings.Join(strings.Fields(strings.ToLower(n.Title)), " ")
	kind := strings.ToLower(strings.TrimSpace(n.Kind))
	scope := strings.Join(strings.Fields(strings.ToLower(n.Scope)), " ")
	if name == "" || ((kind == "person" || kind == "role") && scope == "") {
		return ""
	}
	// The same name and organization can still describe different people.
	if kind == "person" && n.source != nil {
		scope += fmt.Sprintf(":%d:%s", n.Source, n.source.text)
	}
	if key := studyIdentity(n); key != "" {
		if n.Type == "quantity" {
			key += "\x00" + strings.Join(strings.Fields(n.Unit), "")
		}
		return key + "\x00" + scope
	}
	return strings.Join([]string{strings.ToLower(strings.TrimSpace(n.Type)), kind, scope, name}, "\x00")
}

// squash приводит текст к виду для нечувствительного сравнения: нижний регистр,
// ё→е, без пробелов и с унифицированными тире и кавычками. PDF и модели по-разному
// расставляют пробелы («I = q / t» и «I=q/t»), поэтому пробелы убираются совсем.
func squash(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsSpace(r), r == '­':
			continue
		case r == 'ё':
			r = 'е'
		case r == '—' || r == '–' || r == '−':
			r = '-'
		case r == '«' || r == '»' || r == '“' || r == '”' || r == '„':
			r = '"'
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// ground сверяет цитаты с текстом конспекта. «Из конспекта» без подтверждённой
// цитаты становится «дополнено моделью»; номер страницы определяется по тексту.
// Для изображений текста нет, и цитаты проверить нельзя — они принимаются как есть.
func ground(d *Draft, doc document.Document, res *Result) {
	if len(doc.Pages) == 0 {
		for i := range d.Nodes {
			n := &d.Nodes[i]
			if n.Origin == "inferred" {
				n.Quote, n.Page, n.SourceLocation = "", 0, nil
				continue
			}
			if n.Page == 0 && len(doc.Images) == 1 {
				n.Page = 1
			}
			if n.Origin == string(domain.OriginExplicit) && n.Quote != "" && n.Page > 0 && n.Page <= len(doc.Images) {
				n.SourceLocation = &domain.SourceLocation{File: n.Page - 1, Page: 1}
			}
		}
		return
	}
	type searchablePage struct {
		text string
		ends []int
	}
	pages := make([]searchablePage, len(doc.Pages))
	for i, p := range doc.Pages {
		var text strings.Builder
		for _, line := range p.Lines() {
			text.WriteString(squash(line))
			pages[i].ends = append(pages[i].ends, text.Len())
		}
		pages[i].text = text.String()
	}
	find := func(quote string, preferred int) (int, *domain.SourceLocation) {
		q := squash(quote)
		if utf8.RuneCountInString(q) < 3 {
			return 0, nil
		}
		for _, preferPage := range []bool{true, false} {
			for i, p := range pages {
				page := doc.Pages[i]
				if (page.Number == preferred) != preferPage {
					continue
				}
				offset := strings.Index(p.text, q)
				if offset < 0 {
					continue
				}
				for line, end := range p.ends {
					if end > offset {
						return page.Number, &domain.SourceLocation{File: page.File, Page: page.LocalPage, Line: line + 1}
					}
				}
			}
		}
		return 0, nil
	}
	for i := range d.Nodes {
		n := &d.Nodes[i]
		if n.SourceLocation != nil {
			continue
		}
		if n.Origin != string(domain.OriginExplicit) {
			n.Origin, n.Quote = string(domain.OriginInferred), ""
			continue
		}
		page, location := find(n.Quote, n.Page)
		if location == nil {
			res.Fixes = append(res.Fixes, fmt.Sprintf("цитата узла %q не найдена в конспекте", n.Slug))
			n.Origin, n.Quote, n.Page = string(domain.OriginInferred), "", 0
			if n.Note == "" {
				n.Note = "Понятие добавлено для связности: дословно в конспекте его не нашлось."
			}
			continue
		}
		n.Page, n.SourceLocation = page, location
	}
	for i := range d.Edges {
		e := &d.Edges[i]
		if e.Origin != string(domain.OriginExplicit) {
			e.Origin = string(domain.OriginInferred)
			continue
		}
		// У связи цитата необязательна: связь, видимая из структуры конспекта, тоже явная.
		if e.Quote != "" {
			if e.location != nil {
				continue
			}
			_, e.location = find(e.Quote, 0)
			if e.location == nil {
				e.Origin = string(domain.OriginInferred)
			}
		}
	}
}

var slugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// toGraph превращает черновик в граф, исправляя то, что можно исправить без модели:
// неверные slug, неизвестные типы, дубли, связи на несуществующие узлы и петли.
func (b *Builder) toGraph(d *Draft, res *Result) domain.Graph {
	var g domain.Graph
	kinds := map[string]string{}
	slugs := map[string]string{} // slug модели → итоговый
	used := map[string]bool{}
	for i, n := range d.Nodes {
		t := domain.NodeType(strings.ToLower(strings.TrimSpace(n.Type)))
		if !t.Valid() || strings.TrimSpace(n.Title) == "" {
			res.Fixes = append(res.Fixes, fmt.Sprintf("узел %q пропущен: тип %q", n.Slug, n.Type))
			continue
		}
		slug := cleanSlug(n.Slug)
		if slug == "" || used[slug] {
			slug = fmt.Sprintf("node-%d", i+1)
		}
		used[slug] = true
		slugs[n.Slug] = slug
		kinds[slug] = n.Kind
		summary := strings.TrimSpace(n.Summary)
		if summary == "" {
			summary = n.Title
		}
		if len(n.sources) == 0 {
			n.sources = cite(nil, n.SourceLocation, n.Quote, false)
		}
		g.Nodes = append(g.Nodes, domain.Node{
			Slug:           slug,
			Outline:        &domain.Outline{Profile: n.profile, Kind: n.Kind, Scope: n.Scope, Path: n.Path},
			Sources:        n.sources,
			Type:           t,
			Title:          strings.TrimSpace(n.Title),
			Section:        strings.TrimSpace(d.Section),
			Summary:        summary,
			Formula:        strings.TrimSpace(n.Formula),
			Unit:           strings.TrimSpace(n.Unit),
			Origin:         domain.Origin(n.Origin),
			SourceQuote:    strings.TrimSpace(n.Quote),
			SourcePage:     n.Page,
			SourceLocation: n.SourceLocation,
			Note:           strings.TrimSpace(n.Note),
		})
		d.Nodes[i].Slug = slug
	}
	for _, e := range d.Edges {
		from, to := slugs[e.From], slugs[e.To]
		et := domain.EdgeType(strings.ToLower(strings.TrimSpace(e.Type)))
		if from == "" || to == "" || from == to || !et.Valid() {
			continue
		}
		if e.location != nil && (et == domain.EdgeRequires || et == domain.EdgeRelated) {
			switch kinds[to] {
			case "deadline":
				et = domain.EdgeDeadline
			case "condition":
				et = domain.EdgeCondition
			}
		}
		if e.location == nil && (et == domain.EdgeResponsible || et == domain.EdgeReports || et == domain.EdgeApproves || et == domain.EdgeRegulates || et == domain.EdgeDeadline || et == domain.EdgeCondition) {
			continue
		}
		desc := strings.TrimSpace(e.Description)
		if desc == "" {
			desc = strings.TrimSpace(e.Note)
		}
		g.Edges = append(g.Edges, domain.Edge{From: from, To: to, Type: et, Sources: cite(nil, e.location, e.Quote, e.photo), Description: desc, Origin: domain.Origin(e.Origin)})
	}
	return g
}

func cleanSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			sb.WriteRune(r)
		default:
			sb.WriteRune('-')
		}
	}
	out := strings.Trim(regexp.MustCompile(`-+`).ReplaceAllString(sb.String(), "-"), "-")
	if !slugRe.MatchString(out) {
		return ""
	}
	return out
}

// enforce делает граф валидным, удаляя недопустимые связи и разрывая циклы.
// При разрыве цикла сначала удаляются связи, дополненные моделью.
func enforce(g domain.Graph, res *Result) domain.Graph {
	types := map[string]domain.NodeType{}
	for _, n := range g.Nodes {
		types[n.Slug] = n.Type
	}
	// Модель часто проводит осмысленную связь, но называет её не тем типом или ведёт
	// в обратную сторону. Такую связь чиним, а не выбрасываем: иначе граф рассыпается.
	// Не добавляем обратную догадку того же типа к подтверждённому факту.
	explicit := map[[3]string]bool{}
	for _, e := range g.Edges {
		if e.Origin == domain.OriginExplicit {
			explicit[[3]string{e.From, e.To, string(e.Type)}] = true
		}
	}
	kept := g.Edges[:0:0]
	for _, e := range g.Edges {
		if e.Origin == domain.OriginInferred && explicit[[3]string{e.To, e.From, string(e.Type)}] {
			continue
		}
		from, to := types[e.From], types[e.To]
		switch {
		case content.EdgeAllowed(e.Type, from, to):
		case content.EdgeAllowed(e.Type, to, from):
			res.Fixes = append(res.Fixes, fmt.Sprintf("связь %s→%s развёрнута", e.From, e.To))
			e.From, e.To = e.To, e.From
		default:
			if t, ok := content.TypeFor(from, to); ok {
				res.Fixes = append(res.Fixes, fmt.Sprintf("связь %s→%s: тип %s → %s", e.From, e.To, e.Type, t))
				e.Type = t
			} else if t, ok := content.TypeFor(to, from); ok {
				res.Fixes = append(res.Fixes, fmt.Sprintf("связь %s→%s развёрнута, тип %s → %s", e.From, e.To, e.Type, t))
				e.From, e.To, e.Type = e.To, e.From, t
			} else {
				res.Fixes = append(res.Fixes, fmt.Sprintf("связь %s -[%s]-> %s удалена: недопустима", e.From, e.Type, e.To))
				continue
			}
		}
		kept = append(kept, e)
	}
	g.Edges = kept
	for {
		cycle := content.FindCycle(g)
		if cycle == nil {
			break
		}
		// Рвём наименее ценную связь цикла: сначала «вводит величину» (частый цикл
		// «формула вводит величину, величина входит в формулу»), затем дополненные моделью.
		rank := func(e domain.Edge) int {
			switch {
			case e.Type == domain.EdgeDefines:
				return 0
			case e.Origin == domain.OriginInferred:
				return 1
			}
			return 2
		}
		drop := -1
		for i, e := range g.Edges {
			if e.Type == domain.EdgePartOf && onCycle(cycle, e) && (drop < 0 || rank(e) < rank(g.Edges[drop])) {
				drop = i
			}
		}
		if drop < 0 {
			for i, e := range g.Edges {
				if onCycle(cycle, e) {
					drop = i
					break
				}
			}
		}
		res.Fixes = append(res.Fixes, fmt.Sprintf("связь %s→%s удалена: цикл", g.Edges[drop].From, g.Edges[drop].To))
		g.Edges = append(g.Edges[:drop:drop], g.Edges[drop+1:]...)
	}
	// Повторяющиеся связи между той же парой после разворота.
	type key struct {
		from, to string
		typ      domain.EdgeType
	}
	seen := map[key]int{}
	uniq := g.Edges[:0:0]
	for _, e := range g.Edges {
		k := key{e.From, e.To, e.Type}
		if i, ok := seen[k]; ok {
			old := &uniq[i]
			if e.Origin == domain.OriginExplicit && old.Origin != domain.OriginExplicit {
				old.Origin = e.Origin
				old.Description = e.Description
			}
			for _, c := range e.Sources {
				old.Sources = cite(old.Sources, &c.SourceLocation, c.Quote, c.Unverified)
			}
			continue
		}
		seen[k] = len(uniq)
		uniq = append(uniq, e)
	}
	g.Edges = uniq
	return g
}

func onCycle(cycle []string, e domain.Edge) bool {
	for i := 0; i+1 < len(cycle); i++ {
		if cycle[i] == e.From && cycle[i+1] == e.To {
			return true
		}
	}
	return false
}

// checkPhysics отмечает узлы с вероятными ошибками в формулах. Сбой проверки
// не ломает построение графа: граф полезен и без неё.
func (b *Builder) checkPhysics(ctx context.Context, g *domain.Graph, res *Result, progress Progress) {
	// Модель при извлечении иногда молча исправляет формулу из конспекта, поэтому
	// проверяется прежде всего цитата — то, что записано в конспекте на самом деле.
	var sb strings.Builder
	for _, n := range g.Nodes {
		if n.Type == domain.NodeQuantity || (n.Formula == "" && !strings.Contains(n.SourceQuote, "=")) {
			continue
		}
		fmt.Fprintf(&sb, "- %s (%s)", n.Slug, n.Title)
		if n.SourceQuote != "" {
			fmt.Fprintf(&sb, "; в конспекте записано: «%s»", n.SourceQuote)
		}
		if n.Formula != "" {
			fmt.Fprintf(&sb, "; формула в графе: %s", n.Formula)
		}
		sb.WriteString("\n")
	}
	if sb.Len() == 0 {
		return
	}
	var out struct {
		Issues []struct {
			Slug  string `json:"slug"`
			Issue string `json:"issue"`
		} `json:"issues"`
	}
	report := func() { progress(StageChecking, "проверяю формулы", nil) }
	report()
	if err := b.ask(ctx, res, "check", checkPrompt, "Формулы из конспекта:\n"+sb.String(), nil, &out, report); err != nil {
		res.Fixes = append(res.Fixes, "проверка формул не удалась: "+err.Error())
		return
	}
	for _, is := range out.Issues {
		for i := range g.Nodes {
			if g.Nodes[i].Slug == is.Slug && strings.TrimSpace(is.Issue) != "" {
				g.Nodes[i].Warning = strings.TrimSpace(is.Issue)
			}
		}
	}
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func plural(n int, one, few, many string) string {
	m := n % 100
	if m >= 11 && m <= 14 {
		return many
	}
	switch n % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return few
	}
	return many
}
