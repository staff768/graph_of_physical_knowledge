package builder

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"graph_of_physical_knowledge/internal/content"
	"graph_of_physical_knowledge/internal/document"
	"graph_of_physical_knowledge/internal/domain"
	"graph_of_physical_knowledge/internal/explain"
	"graph_of_physical_knowledge/internal/llm"
)

func TestOutlineMultipleSourcesAndCycles(t *testing.T) {
	doc := document.Document{Pages: []document.Page{
		{File: 0, Number: 1, Text: "1. Общие положения\n1.1 Управление\nСовет утверждает план."},
		{File: 1, Number: 2, Text: "Устав\nСовет утверждает план."},
	}}
	first := `{"profile":"regulation","nodes":[{"slug":"a","kind":"department","type":"concept","title":"Совет","source":2},{"slug":"b","type":"concept","title":"план","source":2}],"edges":[{"from":"a","to":"b","type":"approves","source":2},{"from":"b","to":"a","type":"related","source":2},{"from":"b","to":"a","type":"reports_to"}]}`
	second := `{"profile":"regulation","nodes":[{"slug":"a","kind":"department","type":"concept","title":"Совет","source":3},{"slug":"b","type":"concept","title":"план","source":3}],"edges":[{"from":"a","to":"b","type":"approves","source":3}]}`
	m := &scripted{replies: map[string][]any{"extract": {first, second}}}
	result, err := (&Builder{LLM: m}).Build(context.Background(), doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	g := result.Graph
	if len(g.Nodes) != 2 || len(g.Edges) != 2 {
		t.Fatalf("expected two nodes and two supported relations, got %+v", g)
	}
	n := g.Nodes[0]
	if n.Outline.Kind != "department" || !slices.Equal(n.Outline.Path, []string{"Общие положения", "Управление"}) {
		t.Fatalf("outline = %+v", n.Outline)
	}
	for _, sources := range [][]domain.Citation{n.Sources, g.Edges[0].Sources} {
		if len(sources) != 2 || sources[0].File != 0 || sources[1].File != 1 || sources[0].Page != 0 || sources[1].Page != 0 {
			t.Fatalf("citations = %+v", sources)
		}
	}
	chain, err := explain.Build("b", g)
	if err != nil || chain.Levels != 2 || len(chain.Steps) != 2 || chain.Steps[1].Node.Slug != "b" {
		t.Fatalf("cyclic explanation = %+v, %v", chain, err)
	}
	g.Edges[0].Type = domain.EdgePartOf
	g.Edges[1].Type = domain.EdgePartOf
	if content.Validate(g) == nil {
		t.Fatal("cycle in containment accepted")
	}
}

func TestOutlineKeepsDistinctRolesAndPhotoEvidence(t *testing.T) {
	doc := document.Document{Images: []document.Image{{MIME: "image/jpeg"}}}
	out := `{"profile":"regulation","nodes":[{"slug":"a","type":"concept","title":"Декан","kind":"role","scope":"А","origin":"explicit","quote":"Декан А","path":["Документы","Факультет А"]},{"slug":"b","type":"concept","title":"Декан","kind":"role","scope":"Б","origin":"explicit","quote":"Декан Б"}]}`
	m := &scripted{replies: map[string][]any{"extract": {out}}}
	result, err := (&Builder{LLM: m}).Build(context.Background(), doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range result.Graph.Nodes {
		if len(n.Sources) != 1 || !n.Sources[0].Unverified || n.Sources[0].Page != 1 || n.Outline.Scope == "" {
			t.Fatalf("unexpected photo reference %+v", n)
		}
	}
}

func TestPhotoLocationIndependentOfQuote(t *testing.T) {
	p := part{imagePage: 2, imageCount: 3, image: &llm.Image{}}
	d := Draft{Nodes: []DraftNode{
		{Slug: "a", Type: "concept", Title: "Луч", Page: 1},
		{Slug: "b", Type: "concept", Title: "Свет", Quote: "Свет — видимое излучение"},
		{Slug: "c", Type: "concept", Title: "Дополнение", Origin: "inferred", Quote: "не из тетради"},
	}, Edges: []DraftEdge{{From: "a", To: "b", Type: "related", Quote: "Световой луч"}}}
	p.resolveSources(&d)
	var all Draft
	merge(&all, d, true)
	ground(&all, document.Document{Images: make([]document.Image, 3)}, &Result{})
	g := (&Builder{}).toGraph(&all, &Result{})
	a, b, c := g.Nodes[0], g.Nodes[1], g.Nodes[2]
	if a.SourceLocation == nil || a.SourceLocation.File != 1 || a.SourcePage != 2 || len(a.Sources) != 0 {
		t.Fatal(a)
	}
	if len(b.Sources) != 1 || b.Sources[0].File != 1 || !b.Sources[0].Unverified || b.Origin != domain.OriginExplicit {
		t.Fatal(b)
	}
	if c.SourceLocation != nil || c.SourceQuote != "" || len(c.Sources) > 0 {
		t.Fatal(c)
	}
	if len(g.Edges[0].Sources) != 1 || !g.Edges[0].Sources[0].Unverified {
		t.Fatal(g.Edges)
	}
}

func TestStudyIdentityAndPhotoMerge(t *testing.T) {
	var d Draft
	for i, n := range []DraftNode{
		{Type: "concept", Kind: "quantity", Title: "R", Summary: "Сопротивление проводника, Ом"},
		{Type: "quantity", Title: "Сопротивление · R"},
		{Type: "quantity", Title: "Сопротивление · r"},
		{Type: "quantity", Title: "q"},
		{Type: "quantity", Title: "Q"},
		{Type: "quantity", Title: "Радиус R"},
		{Type: "quantity", Title: "Сопротивление · R", Scope: "Другой элемент"},
	} {
		n.Slug = "x"
		n.profile = "study"
		n.Quote = n.Title
		n.SourceLocation = &domain.SourceLocation{File: i, Page: 1}
		merge(&d, Draft{Nodes: []DraftNode{n}}, true)
	}
	if len(d.Nodes) != 6 || len(d.Nodes[0].sources) != 2 || d.Nodes[0].sources[1].File != 1 {
		t.Fatalf("%+v", d.Nodes)
	}
}

func TestContextAndDeadlines(t *testing.T) {
	p := part{spans: []sourceSpan{{id: 1, line: 3, text: "1. Решение\nРешение направляют в течение трёх дней."}}}
	d := Draft{Nodes: []DraftNode{
		{Slug: "a", Title: "Решение", Type: "concept", Source: 1},
		{Slug: "b", Title: "В течение трёх дней", Type: "concept", Kind: "deadline", Source: 1},
	}, Edges: []DraftEdge{{From: "a", To: "b", Type: "requires", Source: 1}}}
	p.resolveSources(&d)
	g := (&Builder{}).toGraph(&d, &Result{})
	if g.Nodes[0].SourceLocation.Line != 4 || g.Edges[0].Type != domain.EdgeDeadline || g.Edges[0].Sources[0].Line != 4 {
		t.Fatal(g)
	}
}

func TestConsolidateStudyKeepsScopeAndCase(t *testing.T) {
	node := func(slug, title string, typ domain.NodeType, kind string) domain.Node {
		loc := domain.SourceLocation{File: 0, Page: 1}
		return domain.Node{Slug: slug, Title: title, Summary: title, Type: typ, Origin: domain.OriginExplicit,
			Outline: &domain.Outline{Profile: "study", Kind: kind}, SourceLocation: &loc, SourceQuote: title,
			Sources: cite(nil, &loc, title, true)}
	}
	g := domain.Graph{Nodes: []domain.Node{
		node("length", "Длина", domain.NodeConcept, "definition"),
		node("l", "Длина · l", domain.NodeQuantity, "quantity"),
		node("ell", "Длина · ℓ", domain.NodeQuantity, "quantity"),
		node("r", "Сопротивление · r", domain.NodeQuantity, "quantity"),
		node("res", "Сопротивление · R", domain.NodeQuantity, "quantity"),
		node("def", "Сопротивление", domain.NodeConcept, "definition"),
	}, Edges: []domain.Edge{
		{From: "length", To: "l", Type: domain.EdgeRequires},
		{From: "ell", To: "r", Type: domain.EdgeRequires},
	}}
	got := consolidateStudy(g, &Result{})
	if len(got.Nodes) != 4 || len(got.Edges) != 1 || got.Edges[0].From != "l" || len(got.Nodes[0].Sources) != 3 || got.Nodes[0].Sources[0].Quote != "Длина" {
		t.Fatal(got)
	}
}

func TestRegulationRepeatedRolesAcrossPages(t *testing.T) {
	const count = 60
	var doc document.Document
	for i := 1; i <= count; i++ {
		doc.Pages = append(doc.Pages, document.Page{Number: i, LocalPage: i, Text: fmt.Sprintf("%d. Подразделение %d\nДиректор утверждает план отдела %d.\nСекретарь отвечает за протокол отдела %d.", i, i, i, i)})
	}
	result, err := (&Builder{LLM: llm.Stub{}, ChunkRunes: 500}).Build(context.Background(), doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	scopes := map[string]bool{}
	for _, n := range result.Graph.Nodes {
		if n.Outline.Kind != "role" {
			continue
		}
		if len(n.Sources) != 1 || n.Outline.Scope != fmt.Sprintf("Подразделение %d", n.Sources[0].Page) {
			t.Fatalf("wrong scope or evidence for %s: %+v", n.Title, n.Sources)
		}
		scopes[n.Title+" / "+n.Outline.Scope] = true
	}
	if len(scopes) != 2*count || len(result.Graph.Edges) != 2*count {
		t.Fatalf("%d distinct role assignments, %d edges", len(scopes), len(result.Graph.Edges))
	}
}

func TestReferenceAcrossPhysicalLines(t *testing.T) {
	span := sourceSpan{file: 1, localPage: 2, line: 9, text: "1.2. Общество руководствуется Гражданским\nкодексом Российской Федерации, Федеральным законом «Об обществах\nс ограниченной ответственностью» и иными актами."}
	for q, line := range map[string]int{
		"Федеральным законом «Об обществах с ограниченной ответственностью»": 10,
		"с ограниченной ответственностью":                                    11,
		"Общество руководствуется":                                           9,
		"отсутствует": 9,
		"":            9,
	} {
		got := span.reference(q)
		if got.Line != line || got.File != 1 || got.Page != 2 {
			t.Errorf("%q: got %+v, want line %d", q, got, line)
		}
	}
}
