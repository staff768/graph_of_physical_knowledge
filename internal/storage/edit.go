package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"graph_of_physical_knowledge/internal/domain"
)

var ErrGraphChanged = errors.New("graph content changed")

// GraphRevision identifies the exact content the editor loaded.
func GraphRevision(graph domain.Graph) string {
	data, _ := json.Marshal(graph) // Nodes and edges contain only JSON primitives.
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SaveGraphEdit updates a personal graph or saves the edited draft as a personal copy.
func (s *Store) SaveGraphEdit(ctx context.Context, graphID, owner, revision, copyID string, graph domain.Graph) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var title, section string
		var canEdit bool
		err := tx.QueryRow(ctx, `
			SELECT title, section, coalesce(owner = $2, false) AND NOT is_demo
			FROM graphs WHERE id = $1 AND status = 'ready' FOR UPDATE
		`, graphID, owner).Scan(&title, &section, &canEdit)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if owner == "" || (copyID == "" && !canEdit) {
			return ErrNotOwner
		}
		current, err := readGraph(ctx, tx, graphID)
		if err != nil {
			return err
		}
		if GraphRevision(current) != revision {
			return ErrGraphChanged
		}
		sources := make(map[string]domain.Node, len(current.Nodes))
		for _, node := range current.Nodes {
			sources[node.Slug] = node
		}
		for i := range graph.Nodes {
			node := &graph.Nodes[i]
			original := sources[node.Slug]
			node.SourceLocation = nil
			if copyID == "" && node.Origin == original.Origin && node.SourceQuote == original.SourceQuote {
				node.SourceLocation = original.SourceLocation
			}
		}
		if copyID != "" {
			_, err = tx.Exec(ctx, `
				INSERT INTO graphs (id, title, section, source, owner)
				VALUES ($1, $2, $3, 'Копия графа', $4)
			`, copyID, title+" (копия)", section, owner)
			if err != nil {
				return err
			}
			graphID = copyID
		} else if GraphRevision(graph) == revision {
			return nil
		}
		return replaceContent(ctx, tx, graphID, graph)
	})
}
