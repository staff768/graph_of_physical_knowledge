package builder

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"graph_of_physical_knowledge/internal/domain"
)

type nodePair struct{ first, second int }

func orderedPair(i, j int) nodePair {
	return nodePair{min(i, j), max(i, j)}
}

var pointNumber = regexp.MustCompile(`\b\d+(?:\.\d+)+\b`)

func terms(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// linkCandidates ranks explicit references and shared terms ahead of nearby fragments.
// Each node contributes at most two pairs, so large graphs do not produce all-pairs prompts.
func linkCandidates(d *Draft) []nodePair {
	indices := make(map[string]int, len(d.Nodes))
	postings := make(map[string][]int)
	definitions := make(map[string][]int)
	for i, n := range d.Nodes {
		indices[n.Slug] = i
		for _, word := range terms(n.Title) {
			if len([]rune(word)) >= 4 && !slices.Contains(postings[word], i) && len(postings[word]) <= 12 {
				postings[word] = append(postings[word], i)
			}
		}
		if n.source != nil {
			first, _, _ := strings.Cut(strings.TrimSpace(n.source.text), " ")
			if ref := pointNumber.FindString(first); ref != "" && strings.HasPrefix(first, ref) {
				definitions[ref] = append(definitions[ref], i)
			}
		}
	}
	linked := make(map[nodePair]bool)
	degree := make([]int, len(d.Nodes))
	for _, edge := range d.Edges {
		from, okFrom := indices[edge.From]
		to, okTo := indices[edge.To]
		if okFrom && okTo {
			linked[orderedPair(from, to)] = true
			degree[from]++
			degree[to]++
		}
	}
	var pairs []nodePair
	for i, n := range d.Nodes {
		scores := make(map[int]int)
		for _, word := range terms(n.Title) {
			if hits := postings[word]; len(hits) <= 12 {
				for _, j := range hits {
					if n.fragment != d.Nodes[j].fragment || degree[i] == 0 || degree[j] == 0 {
						scores[j] += 2
					}
				}
			}
		}
		if n.source != nil {
			for _, ref := range pointNumber.FindAllString(n.source.text, 12) {
				for _, j := range definitions[ref] {
					if other := d.Nodes[j].source; other != n.source && other.file == n.source.file {
						scores[j] += 8
					}
				}
			}
		}
		for j := max(0, i-4); j < min(len(d.Nodes), i+5); j++ {
			other := d.Nodes[j]
			if degree[i] == 0 || degree[j] == 0 || (n.source != nil && other.source != nil &&
				n.fragment != other.fragment && n.source.file == other.source.file &&
				n.source.page <= other.source.page+1 && other.source.page <= n.source.page+1 &&
				n.source.id <= other.source.id+2 && other.source.id <= n.source.id+2) {
				scores[j]++
			}
		}
		var ranked []int
		for j, score := range scores {
			if j != i && score > 0 && !linked[orderedPair(i, j)] {
				ranked = append(ranked, j)
			}
		}
		slices.SortFunc(ranked, func(a, b int) int {
			if scores[a] == scores[b] {
				return a - b
			}
			return scores[b] - scores[a]
		})
		for _, j := range ranked[:min(2, len(ranked))] {
			pair := orderedPair(i, j)
			pairs = append(pairs, pair)
			linked[pair] = true
		}
	}
	return pairs
}

func (b *Builder) link(ctx context.Context, d *Draft, res *Result, progress Progress) {
	pairs := linkCandidates(d)
	const batchSize = 12
	total := (len(pairs) + batchSize - 1) / batchSize
	// Candidate pairs are unique and exclude existing edges. Each worker reads
	// the same nodes and validates only its own proposed edges.
	batches, _ := runBatches(ctx, total, b.LinkConcurrency, StageLinking, progress, res,
		func(ctx context.Context, i int, stats *Result, notify func(string)) ([]DraftEdge, error) {
			start := i * batchSize
			report := func() {
				notify(fmt.Sprintf("проверяю связи · группа %d из %d", i+1, total))
			}
			report()
			local := Draft{Nodes: d.Nodes}
			b.linkBatch(ctx, &local, stats, pairs[start:min(start+batchSize, len(pairs))], report)
			return local.Edges, nil
		})
	// Optional linking can time out. Keep completed groups in input order.
	for _, edges := range batches {
		d.Edges = append(d.Edges, edges...)
	}
}

func (b *Builder) linkBatch(ctx context.Context, d *Draft, res *Result, pairs []nodePair, report func()) {
	var input strings.Builder
	indices := make(map[string]int)
	var ordered []int
	for _, pair := range pairs {
		first, second := d.Nodes[pair.first], d.Nodes[pair.second]
		fmt.Fprintf(&input, "%s ↔ %s\n", first.Slug, second.Slug)
		for _, index := range []int{pair.first, pair.second} {
			slug := d.Nodes[index].Slug
			if _, seen := indices[slug]; !seen {
				indices[slug] = index
				ordered = append(ordered, index)
			}
		}
	}
	input.WriteString("\nПонятия и выдержки:\n")
	for _, index := range ordered {
		node := d.Nodes[index]
		excerpt := linkExcerpt(node)
		if excerpt == "" {
			excerpt = sourceExcerpt(node.Summary, 180)
		}
		fmt.Fprintf(&input, "%s (%s): %s", node.Slug, node.Type, node.Title)
		if excerpt != "" {
			fmt.Fprintf(&input, " — %s", excerpt)
		}
		input.WriteByte('\n')
	}
	var out struct {
		Edges []DraftEdge `json:"edges"`
	}
	if err := b.ask(ctx, res, "link", linkPrompt, input.String(), nil, &out, report); err != nil {
		res.Fixes = append(res.Fixes, "связывание не удалось: "+err.Error())
		return
	}
	accepted := 0
	for _, edge := range out.Edges {
		from, fromOK := indices[edge.From]
		to, toOK := indices[edge.To]
		pair := orderedPair(from, to)
		kind := domain.EdgeType(strings.ToLower(strings.TrimSpace(edge.Type)))
		evidence := strings.TrimSpace(edge.Description + edge.Note)
		if !fromOK || !toOK || !slices.Contains(pairs, pair) || !kind.Valid() || evidence == "" {
			continue
		}
		// The extracted graph already contains direct edges. Accept at most one
		// new relation per proposed pair.
		if slices.ContainsFunc(d.Edges, func(other DraftEdge) bool {
			return (other.From == edge.From && other.To == edge.To) ||
				(other.From == edge.To && other.To == edge.From)
		}) {
			continue
		}
		edge.Origin = string(domain.OriginInferred)
		if strings.TrimSpace(edge.Quote) != "" {
			quote := squash(edge.Quote)
			for _, node := range []DraftNode{d.Nodes[from], d.Nodes[to]} {
				if len([]rune(quote)) >= 3 && strings.Contains(squash(linkExcerpt(node)), quote) {
					edge.Origin = string(domain.OriginExplicit)
					edge.location = node.SourceLocation
					if node.source != nil {
						edge.location = node.source.reference(edge.Quote)
					}
					edge.photo = len(node.sources) > 0 && node.sources[0].Unverified
					break
				}
			}
		}
		if (strings.EqualFold(d.Nodes[from].Kind, "person") || strings.EqualFold(d.Nodes[to].Kind, "person")) &&
			edge.Origin != string(domain.OriginExplicit) {
			continue
		}
		d.Edges = append(d.Edges, edge)
		accepted++
	}
	res.Fixes = append(res.Fixes, fmt.Sprintf("связывание: принято %d из %d предложенных связей", accepted, len(out.Edges)))
}

func linkExcerpt(node DraftNode) string {
	if node.source != nil {
		return sourceExcerpt(node.source.text, 180)
	}
	return sourceExcerpt(node.Quote, 180)
}
