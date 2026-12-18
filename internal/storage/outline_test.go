package storage

import (
	"context"
	"testing"

	"graph_of_physical_knowledge/internal/domain"
)

func TestOutlineEvidenceRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	refs := []domain.Citation{
		{SourceLocation: domain.SourceLocation{File: 0, Page: 8, Line: 4}, Quote: "Утверждает план"},
		{SourceLocation: domain.SourceLocation{File: 1, Line: 6}, Quote: "Декан утверждает план"},
	}
	graph := domain.Graph{
		Nodes: []domain.Node{
			{Slug: "dean", Title: "Декан", Type: domain.NodeConcept, Outline: &domain.Outline{Profile: "regulation", Kind: "role", Path: []string{"Учебный процесс"}}, Sources: refs},
			{Slug: "plan", Title: "План", Type: domain.NodeConcept},
		},
		Edges: []domain.Edge{{From: "dean", To: "plan", Type: domain.EdgeApproves, Origin: domain.OriginExplicit, Sources: refs}},
	}
	const id = "test-outline"
	if err := s.ReplaceGraph(ctx, domain.GraphMeta{ID: id, Title: "Регламент"}, graph); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Graph(ctx, id)
	if err != nil || GraphRevision(loaded) != GraphRevision(graph) {
		t.Fatalf("round trip: %+v %v", loaded, err)
	}
	incoming, _, err := s.Neighbors(ctx, id, "plan")
	if err != nil || len(incoming) != 1 || len(incoming[0].Sources) != 2 || incoming[0].Sources[1] != refs[1] {
		t.Fatalf("neighbors: %+v %v", incoming, err)
	}
	nodes, err := s.Search(ctx, id, "учебный", 10)
	if err != nil || len(nodes) != 1 || nodes[0].Slug != "dean" {
		t.Fatalf("outline search: %+v %v", nodes, err)
	}
}
