package builder

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"graph_of_physical_knowledge/internal/domain"
)

// Keep the case of variable names, even if the model changed the kind
// between pages or appended the symbol to its definition.
var symbolLabel = regexp.MustCompile(`^(?:(.+?)[ ·(]+)?([A-Za-zΑ-Ωα-ωℰ][₀-₉0-9′']*)\)?$`)

func normalizeQuantity(n *DraftNode) {
	if n.Type != "quantity" && !(n.Type == "concept" && n.Kind == "quantity") {
		return
	}
	n.Kind, n.Type = "quantity", "quantity"
	parts := symbolLabel.FindStringSubmatch(strings.TrimSpace(n.Title))
	if parts == nil {
		return
	}
	label, symbol := strings.TrimSpace(parts[1]), parts[2]
	if label == "" {
		label, _, _ = strings.Cut(strings.TrimSpace(n.Summary), ",")
		label, _, _ = strings.Cut(label, " — ")
		label = strings.TrimSuffix(label, ".")
		if strings.ContainsAny(label, "=\n:") || len(strings.Fields(label)) > 5 || utf8.RuneCountInString(label) < 3 {
			return
		}
	}
	n.Title = label + " · " + symbol
}

func studyIdentity(n DraftNode) string {
	switch n.Type {
	case "formula":
		return "formula:" + strings.Join(strings.Fields(n.Title), "") + "\x00" + strings.Join(strings.Fields(n.Formula), "")
	case "quantity":
		name, symbol, hasSymbol := strings.Cut(n.Title, " · ")
		if !hasSymbol && symbolLabel.MatchString(name) {
			return "symbol:" + name
		}
		name = strings.ToLower(strings.Join(strings.Fields(name), " "))
		// Short and expanded names for the same quantity in adjacent notes.
		if hasSymbol {
			switch name {
			case "электрический заряд":
				name = "заряд"
			case "длина проводника":
				name = "длина"
			case "сопротивление проводника":
				name = "сопротивление"
			case "площадь поперечного сечения", "площадь сечения", "площадь поперечного сечения проводника":
				name = "площадь"
			case "удельное сопротивление вещества", "удельное сопротивление проводника", "удельное сопротивление вещества проводника":
				name = "удельное сопротивление"
			}
			return "quantity:" + name + "\x00" + symbol
		}
	case "law":
	case "concept":
		if n.profile != "study" || (n.Kind != "definition" && n.Kind != "concept" && n.Kind != "") {
			return ""
		}
	default:
		return ""
	}
	if n.profile != "study" {
		return ""
	}
	return "study:" + strings.ToLower(strings.Join(strings.Fields(n.Title), " "))
}

// Resolve definition ↔ symbol pairs only after seeing the entire graph.
// A definition like "Сопротивление" is ambiguous if both R and r exist.
// Keep formulas separate from definitions, even when their titles coincide.
func consolidateStudy(g domain.Graph, res *Result) domain.Graph {
	type key struct{ name, scope string }
	quantities := map[key]int{}
	aliases := map[string]string{}
	titles := map[string]bool{}
	bySymbol := map[[4]string]int{}
	for i, n := range g.Nodes {
		if n.Outline == nil || n.Outline.Profile != "study" {
			continue
		}
		if n.Type != domain.NodeFormula {
			titles[n.Title] = true
		}
		if n.Type != domain.NodeQuantity || n.Origin != domain.OriginExplicit {
			continue
		}
		label, symbol, ok := strings.Cut(n.Title, " · ")
		if !ok || symbol == "" {
			continue
		}
		k := key{strings.ToLower(label), n.Outline.Scope}
		if symbol == "ℓ" {
			symbol = "l"
		}
		id := [4]string{k.name, k.scope, symbol, n.Unit}
		if j, ok := bySymbol[id]; ok && g.Nodes[j].Formula == n.Formula {
			aliases[n.Slug] = g.Nodes[j].Slug
			continue
		}
		bySymbol[id] = i
		if _, ok := quantities[k]; ok {
			quantities[k] = -1
		} else {
			quantities[k] = i
		}
	}
	for i, n := range g.Nodes {
		if n.Outline == nil || n.Outline.Profile != "study" {
			continue
		}
		if n.Type == domain.NodeFormula && titles[n.Title] {
			g.Nodes[i].Title = "Формула · " + n.Title
		}
		if n.Type != domain.NodeConcept || n.Outline.Kind != "definition" || n.Origin != domain.OriginExplicit || n.Formula != "" {
			continue
		}
		j, ok := quantities[key{strings.ToLower(n.Title), n.Outline.Scope}]
		if !ok || j < 0 || (n.Unit != "" && n.Unit != g.Nodes[j].Unit) {
			continue
		}
		aliases[n.Slug] = g.Nodes[j].Slug
	}
	if len(aliases) == 0 || len(g.Nodes)-len(aliases) < 2 {
		return g
	}
	target := map[string]*domain.Node{}
	for i := range g.Nodes {
		target[g.Nodes[i].Slug] = &g.Nodes[i]
	}
	for _, n := range g.Nodes {
		dst := target[aliases[n.Slug]]
		if dst == nil {
			continue
		}
		if n.Type == domain.NodeConcept {
			dst.Summary = n.Summary
			if len(n.Sources) > 0 {
				dst.SourceLocation, dst.SourceQuote, dst.SourcePage = n.SourceLocation, n.SourceQuote, n.SourcePage
				dst.Sources, n.Sources = n.Sources, dst.Sources
			}
			if len(n.Outline.Path) > 0 {
				dst.Outline.Path = n.Outline.Path
			}
		}
		for _, c := range n.Sources {
			dst.Sources = cite(dst.Sources, &c.SourceLocation, c.Quote, c.Unverified)
		}
		if dst.Warning == "" {
			dst.Warning = n.Warning
		}
	}
	var out domain.Graph
	for _, n := range g.Nodes {
		if aliases[n.Slug] == "" {
			out.Nodes = append(out.Nodes, n)
		}
	}
	for _, e := range g.Edges {
		if to := aliases[e.From]; to != "" {
			e.From = to
		}
		if to := aliases[e.To]; to != "" {
			e.To = to
		}
		if e.From != e.To {
			out.Edges = append(out.Edges, e)
		}
	}
	return enforce(out, res)
}
