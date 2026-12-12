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

// Этапы построения для отображения пользователю.
const (
	StageReading    = "reading"
	StageExtracting = "extracting"
	StageLinking    = "linking"
	StageChecking   = "checking"
)

// Progress сообщает о смене этапа; note — подробность для пользователя.
type Progress func(stage, note string)

type Builder struct {
	LLM llm.Client
	Log *slog.Logger
	// CheckPhysics включает отдельный проход проверки формул.
	CheckPhysics bool
	// ChunkRunes — размер части конспекта в символах для одного запроса.
	ChunkRunes int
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
	Title   string      `json:"title"`
	Section string      `json:"section"`
	Nodes   []DraftNode `json:"nodes"`
	Edges   []DraftEdge `json:"edges"`
}

type DraftNode struct {
	SourceLocation *domain.SourceLocation `json:"-"`
	Slug           string                 `json:"slug"`
	Type           string                 `json:"type"`
	Title          string                 `json:"title"`
	Summary        string                 `json:"summary"`
	Formula        string                 `json:"formula,omitempty"`
	Unit           string                 `json:"unit,omitempty"`
	Origin         string                 `json:"origin"`
	Quote          string                 `json:"quote,omitempty"`
	Page           int                    `json:"page,omitempty"`
	Note           string                 `json:"note,omitempty"`
}

type DraftEdge struct {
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
	if progress == nil {
		progress = func(string, string) {}
	}
	var res Result
	var draft Draft

	parts := b.split(doc)
	for i, part := range parts {
		note := "ищу понятия и формулы"
		switch {
		case len(parts) > 1 && part.page > 0:
			note = fmt.Sprintf("страница %d из %d", part.page, len(parts))
		case len(parts) > 1:
			note = fmt.Sprintf("часть %d из %d", i+1, len(parts))
		}
		if n := len(draft.Nodes); n > 0 {
			note += fmt.Sprintf(" · найдено %d %s", n, plural(n, "понятие", "понятия", "понятий"))
		}
		progress(StageExtracting, note)

		user := part.text
		if len(draft.Nodes) > 0 {
			user = knownNodes(draft) + "\n\nКонспект (продолжение):\n" + part.text
		}
		var d Draft
		if err := b.ask(ctx, &res, "extract", extractPrompt, user, part.images, &d); err != nil {
			return Result{}, err
		}
		merge(&draft, d)
	}
	if len(draft.Nodes) < 2 {
		return Result{}, ErrNoPhysics
	}

	progress(StageLinking, fmt.Sprintf("найдено %d %s, проверяю связи", len(draft.Nodes), plural(len(draft.Nodes), "понятие", "понятия", "понятий")))
	// Страницы и части разбираются по отдельности, и связей между ними мало:
	// отдельный проход связывает одиночные понятия и куски графа.
	if isolated, parts := connectivity(draft); isolated > 0 || parts > 1 {
		progress(StageLinking, fmt.Sprintf("связываю понятия: без связей %d, отдельных частей %d", isolated, parts))
		b.link(ctx, &draft, doc, &res)
	}
	ground(&draft, doc, &res)
	g := b.toGraph(&draft, &res)
	// Ошибки структуры исправляются на месте: поменять тип или направление связи,
	// разорвать цикл. Повторная генерация моделью медленная и помогала хуже.
	g = enforce(g, &res)
	if err := content.Validate(g); err != nil {
		b.log().Warn("graph is still invalid after enforce", "err", err)
		res.Fixes = append(res.Fixes, "граф не прошёл проверку: "+truncateRunes(err.Error(), 300))
	}
	if len(g.Nodes) < 2 {
		return Result{}, ErrNoPhysics
	}

	if b.CheckPhysics {
		progress(StageChecking, "проверяю формулы")
		b.checkPhysics(ctx, &g, &res)
	}

	res.Title = strings.TrimSpace(draft.Title)
	res.Section = strings.TrimSpace(draft.Section)
	res.Graph = g
	return res, nil
}

type part struct {
	text   string
	images []llm.Image
	page   int // номер страницы для частей-фото, 0 — для текста
}

// split режет документ на части: изображения — по одному, текст — по страницам
// до ChunkRunes символов. Страницы помечаются [стр. N], чтобы модель указывала их в цитатах.
func (b *Builder) split(doc document.Document) []part {
	var parts []part
	for i, img := range doc.Images {
		text := "Конспект — на изображении. Прочитай его внимательно, включая рукописный текст и формулы."
		if len(doc.Images) > 1 {
			text = fmt.Sprintf("Страница %d из %d конспекта — на изображении. Прочитай её внимательно, включая рукописный текст и формулы. "+
				"У всех понятий и связей, взятых с этой страницы, укажи page = %d.", i+1, len(doc.Images), i+1)
		}
		parts = append(parts, part{text: text, images: []llm.Image{{MIME: img.MIME, Data: img.Data}}, page: i + 1})
	}
	limit := b.ChunkRunes
	if limit <= 0 {
		limit = 12000
	}
	var cur strings.Builder
	flush := func() {
		if strings.TrimSpace(cur.String()) != "" {
			parts = append(parts, part{text: "Конспект:\n" + cur.String()})
		}
		cur.Reset()
	}
	for _, p := range doc.Pages {
		text := p.Text
		if p.Number > 0 {
			text = fmt.Sprintf("[стр. %d]\n%s", p.Number, p.Text)
		}
		if cur.Len() > 0 && utf8.RuneCountInString(cur.String())+utf8.RuneCountInString(text) > limit {
			flush()
		}
		cur.WriteString(text)
		cur.WriteString("\n\n")
	}
	flush()
	return parts
}

func knownNodes(d Draft) string {
	var sb strings.Builder
	sb.WriteString(knownNodesIntro)
	for _, n := range d.Nodes {
		fmt.Fprintf(&sb, "\n- %s (%s): %s", n.Slug, n.Type, n.Title)
	}
	return sb.String()
}

// ask отправляет запрос модели и разбирает JSON-ответ в out.
// Сбои провайдера и лимиты повторяются с паузой.
func (b *Builder) ask(ctx context.Context, res *Result, task, system, user string, images []llm.Image, out any) error {
	req := llm.Request{
		Task: task,
		Messages: []llm.Message{
			{Role: "system", Text: system},
			{Role: "user", Text: user, Images: images},
		},
		JSON: true,
		// С большим запасом: сам граф — около 7 тыс. токенов, а «думающие» модели ещё
		// столько же тратят на рассуждения. Оплачиваются только потраченные токены.
		MaxTokens:   32000,
		Temperature: 0.1,
	}
	var resp llm.Response
	var err error
	for attempt, delay := 0, 2*time.Second; attempt < 3; attempt, delay = attempt+1, delay*3 {
		start := time.Now()
		resp, err = b.LLM.Complete(ctx, req)
		b.log().Info("llm call", "task", task, "model", b.LLM.Name(), "duration", time.Since(start).Round(time.Millisecond),
			"in", resp.Usage.InputTokens, "out", resp.Usage.OutputTokens, "err", err)
		var apiErr *llm.APIError
		if err == nil || !errors.As(err, &apiErr) || !apiErr.Retryable() {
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
	res.Usage.InputTokens += resp.Usage.InputTokens
	res.Usage.OutputTokens += resp.Usage.OutputTokens
	if resp.Truncated {
		return fmt.Errorf("%s: ответ модели оборвался на лимите токенов (%d на выходе): уменьшите ChunkRunes или LLM_REASONING_EFFORT",
			task, resp.Usage.OutputTokens)
	}
	if err := parseJSON(resp.Text, out); err != nil {
		return fmt.Errorf("%s: model returned invalid JSON: %w", task, err)
	}
	return nil
}

// connectivity считает понятия без связей и число связных частей черновика.
func connectivity(d Draft) (isolated, parts int) {
	parent := map[string]string{}
	var find func(string) string
	find = func(x string) string {
		if parent[x] != x {
			parent[x] = find(parent[x])
		}
		return parent[x]
	}
	for _, n := range d.Nodes {
		parent[n.Slug] = n.Slug
	}
	degree := map[string]int{}
	for _, e := range d.Edges {
		if _, ok := parent[e.From]; !ok {
			continue
		}
		if _, ok := parent[e.To]; !ok {
			continue
		}
		degree[e.From]++
		degree[e.To]++
		parent[find(e.From)] = find(e.To)
	}
	roots := map[string]bool{}
	for _, n := range d.Nodes {
		roots[find(n.Slug)] = true
		if degree[n.Slug] == 0 {
			isolated++
		}
	}
	return isolated, len(roots)
}

// linkTextLimit — сколько текста конспекта прикладывать к запросу связывания.
const linkTextLimit = 12000

// link просит модель связать одиночные понятия и отдельные части графа.
// Сбой не ломает построение: граф просто останется менее связным.
func (b *Builder) link(ctx context.Context, d *Draft, doc document.Document, res *Result) {
	var sb strings.Builder
	sb.WriteString("Понятия:\n")
	for _, n := range d.Nodes {
		fmt.Fprintf(&sb, "- %s (%s): %s — %s\n", n.Slug, n.Type, n.Title, n.Summary)
	}
	sb.WriteString("\nУже проведённые связи:\n")
	for _, e := range d.Edges {
		fmt.Fprintf(&sb, "- %s -[%s]-> %s\n", e.From, e.Type, e.To)
	}
	if text := doc.Text(); text != "" {
		r := []rune(text)
		if len(r) > linkTextLimit {
			r = r[:linkTextLimit]
		}
		sb.WriteString("\nТекст конспекта:\n")
		sb.WriteString(string(r))
	}
	var out struct {
		Edges []DraftEdge `json:"edges"`
	}
	if err := b.ask(ctx, res, "link", linkPrompt, sb.String(), nil, &out); err != nil {
		res.Fixes = append(res.Fixes, "связывание не удалось: "+err.Error())
		return
	}
	// Берём только связи, которые соединяют разные части графа: каждая принятая связь
	// объединяет две части, поэтому лишних «для количества» не бывает.
	parent := map[string]string{}
	var find func(string) string
	find = func(x string) string {
		if parent[x] != x {
			parent[x] = find(parent[x])
		}
		return parent[x]
	}
	for _, n := range d.Nodes {
		parent[n.Slug] = n.Slug
	}
	for _, e := range d.Edges {
		if _, ok := parent[e.From]; ok {
			if _, ok := parent[e.To]; ok {
				parent[find(e.From)] = find(e.To)
			}
		}
	}
	accepted := 0
	for _, e := range out.Edges {
		_, okFrom := parent[e.From]
		_, okTo := parent[e.To]
		if !okFrom || !okTo || find(e.From) == find(e.To) {
			continue
		}
		parent[find(e.From)] = find(e.To)
		d.Edges = append(d.Edges, e)
		accepted++
	}
	res.Fixes = append(res.Fixes, fmt.Sprintf("связывание: принято %d из %d предложенных связей", accepted, len(out.Edges)))
}

// parseJSON достаёт JSON-объект из ответа, даже если модель обернула его в ```json.
func parseJSON(text string, out any) error {
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end < start {
		return errors.New("no JSON object in response")
	}
	return json.Unmarshal([]byte(text[start:end+1]), out)
}

// merge добавляет в draft узлы и связи из следующей части конспекта.
// Узел с тем же slug или тем же названием считается тем же понятием.
func merge(draft *Draft, next Draft) {
	if draft.Title == "" {
		draft.Title, draft.Section = next.Title, next.Section
	}
	bySlug := map[string]string{} // slug или ключ названия → итоговый slug
	for _, n := range draft.Nodes {
		bySlug[n.Slug] = n.Slug
		bySlug[titleKey(n.Title)] = n.Slug
	}
	rename := map[string]string{}
	for _, n := range next.Nodes {
		if existing, ok := bySlug[n.Slug]; ok {
			rename[n.Slug] = existing
			continue
		}
		if existing, ok := bySlug[titleKey(n.Title)]; ok {
			rename[n.Slug] = existing
			continue
		}
		draft.Nodes = append(draft.Nodes, n)
		bySlug[n.Slug] = n.Slug
		bySlug[titleKey(n.Title)] = n.Slug
	}
	for _, e := range next.Edges {
		if r, ok := rename[e.From]; ok {
			e.From = r
		}
		if r, ok := rename[e.To]; ok {
			e.To = r
		}
		draft.Edges = append(draft.Edges, e)
	}
}

func titleKey(title string) string {
	return "title:" + squash(title)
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
			if _, location := find(e.Quote, 0); location == nil {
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
		summary := strings.TrimSpace(n.Summary)
		if summary == "" {
			summary = n.Title
		}
		g.Nodes = append(g.Nodes, domain.Node{
			Slug:           slug,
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
	type key struct{ from, to string }
	seen := map[key]bool{}
	for _, e := range d.Edges {
		from, to := slugs[e.From], slugs[e.To]
		et := domain.EdgeType(strings.ToLower(strings.TrimSpace(e.Type)))
		if from == "" || to == "" || from == to || !et.Valid() || seen[key{from, to}] {
			continue
		}
		seen[key{from, to}] = true
		desc := strings.TrimSpace(e.Description)
		if desc == "" {
			desc = strings.TrimSpace(e.Note)
		}
		g.Edges = append(g.Edges, domain.Edge{From: from, To: to, Type: et, Description: desc, Origin: domain.Origin(e.Origin)})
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
	kept := g.Edges[:0:0]
	for _, e := range g.Edges {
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
			if onCycle(cycle, e) && (drop < 0 || rank(e) < rank(g.Edges[drop])) {
				drop = i
			}
		}
		res.Fixes = append(res.Fixes, fmt.Sprintf("связь %s→%s удалена: цикл", g.Edges[drop].From, g.Edges[drop].To))
		g.Edges = append(g.Edges[:drop:drop], g.Edges[drop+1:]...)
	}
	// Повторяющиеся связи между той же парой после разворота.
	type key struct{ from, to string }
	seen := map[key]bool{}
	uniq := g.Edges[:0:0]
	for _, e := range g.Edges {
		if !seen[key{e.From, e.To}] {
			seen[key{e.From, e.To}] = true
			uniq = append(uniq, e)
		}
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
func (b *Builder) checkPhysics(ctx context.Context, g *domain.Graph, res *Result) {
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
	if err := b.ask(ctx, res, "check", checkPrompt, "Формулы из конспекта:\n"+sb.String(), nil, &out); err != nil {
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
