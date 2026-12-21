// Package storage реализует хранение графа в PostgreSQL.
package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"graph_of_physical_knowledge/internal/domain"
	"graph_of_physical_knowledge/migrations"
)

var ErrNotFound = errors.New("not found")

// ErrDemoGraph — демо-граф нельзя удалить: его загружает seed, он нужен для примера.
var ErrDemoGraph = errors.New("demo graph cannot be deleted")

// ErrNotOwner — граф принадлежит другому владельцу.
var ErrNotOwner = errors.New("graph belongs to another owner")

type Store struct {
	pool *pgxpool.Pool
}

func New(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Migrate применяет ещё не применённые SQL-миграции в лексикографическом порядке.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		var applied bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, name).Scan(&applied); err != nil {
			return err
		}
		if applied {
			continue
		}
		sqlText, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return err
		}
		err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, string(sqlText)); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, name)
			return err
		})
		if err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
	}
	return nil
}

// ReplaceGraph атомарно создаёт граф или полностью заменяет его содержимое.
// Другие графы не затрагиваются.
// Если содержимое не изменилось с прошлого раза, понятия не перезаписываются —
// так повторный seed не стирает рассказы ИИ по демо-графу.
func (s *Store) ReplaceGraph(ctx context.Context, meta domain.GraphMeta, g domain.Graph) error {
	raw, err := json.Marshal(g)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	hash := "content:" + hex.EncodeToString(sum[:])
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var prev string
		err := tx.QueryRow(ctx, `
			INSERT INTO graphs (id, title, section, source, is_demo) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (id) DO UPDATE
			SET title = EXCLUDED.title, section = EXCLUDED.section, source = EXCLUDED.source, is_demo = EXCLUDED.is_demo
			RETURNING coalesce((SELECT source_hash FROM graphs WHERE id = $1), '')`,
			meta.ID, meta.Title, meta.Section, meta.Source, meta.Demo).Scan(&prev)
		if err != nil {
			return fmt.Errorf("upsert graph %q: %w", meta.ID, err)
		}
		if prev == hash {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE graphs SET source_hash = $2 WHERE id = $1`, meta.ID, hash); err != nil {
			return err
		}
		return replaceContent(ctx, tx, meta.ID, g)
	})
}

// replaceContent заменяет узлы и связи графа внутри транзакции.
func replaceContent(ctx context.Context, tx pgx.Tx, graphID string, g domain.Graph) error {
	// Связи удалятся каскадно вместе с узлами; рассказы по старому графу больше не верны.
	if _, err := tx.Exec(ctx, `DELETE FROM nodes WHERE graph_id = $1`, graphID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM stories WHERE graph_id = $1`, graphID); err != nil {
		return err
	}
	ids := make(map[string]int64, len(g.Nodes))
	for _, n := range g.Nodes {
		var id int64
		err := tx.QueryRow(ctx, `
			INSERT INTO nodes (graph_id, slug, type, title, section, summary, formula, unit, body, example,
				origin, source_quote, source_page, note, warning, source_location, outline, citations)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
			RETURNING id`,
			graphID, n.Slug, n.Type, n.Title, n.Section, n.Summary, n.Formula, n.Unit, n.Body, n.Example,
			n.Origin, n.SourceQuote, n.SourcePage, n.Note, n.Warning, n.SourceLocation, n.Outline, n.Sources,
		).Scan(&id)
		if err != nil {
			return fmt.Errorf("insert node %q: %w", n.Slug, err)
		}
		ids[n.Slug] = id
	}
	batch := &pgx.Batch{}
	for _, e := range g.Edges {
		batch.Queue(`INSERT INTO edges (graph_id, from_id, to_id, type, description, origin, citations) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			graphID, ids[e.From], ids[e.To], e.Type, e.Description, e.Origin, e.Sources)
	}
	return tx.SendBatch(ctx, batch).Close()
}

// File — один загруженный файл: документ или фото страницы конспекта.
type File struct {
	Filename string
	MIME     string
	Data     []byte
}

// Upload — исходные файлы графа, ожидающего обработки, в порядке страниц.
type Upload struct {
	GraphID string
	Files   []File
}

// CreateFromUpload создаёт граф в статусе processing и сохраняет файлы до конца обработки.
func (s *Store) CreateFromUpload(ctx context.Context, meta domain.GraphMeta, sourceHash string, files []File) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO graphs (id, title, section, source, status, stage, source_hash, pages, owner)
			VALUES ($1, $2, '', $3, 'processing', 'reading', $4, $5, NULLIF($6, ''))`,
			meta.ID, meta.Title, meta.Source, sourceHash, photoPages(files), meta.Owner)
		if err != nil {
			return fmt.Errorf("insert graph: %w", err)
		}
		for i, f := range files {
			_, err = tx.Exec(ctx, `INSERT INTO uploads (graph_id, position, filename, mime, data) VALUES ($1, $2, $3, $4, $5)`,
				meta.ID, i, f.Filename, f.MIME, f.Data)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// photoPages — число страниц, известное сразу: у загрузки из нескольких фото это число файлов.
// Страницы документа становятся известны только после разбора.
func photoPages(files []File) int {
	if len(files) > 1 {
		return len(files)
	}
	return 0
}

// GraphBySourceHash возвращает id готового или ещё строящегося графа владельца owner из того же файла.
// Чужие графы не находятся: у каждого свой граф по своему конспекту.
func (s *Store) GraphBySourceHash(ctx context.Context, owner, hash string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		SELECT id FROM graphs WHERE source_hash = $1 AND status IN ('processing', 'ready')
			AND coalesce(owner, '') = $2
            AND EXISTS (SELECT 1 FROM uploads WHERE graph_id = graphs.id)
		ORDER BY created_at DESC LIMIT 1`, hash, owner).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}

// Параметры очереди обработки.
const (
	jobLease       = 10 * time.Minute // через сколько зависшее задание можно взять снова
	maxJobAttempts = 3
)

// ClaimJob берёт следующий граф на обработку и возвращает его файлы.
// Если заданий нет — ErrNotFound. Задание, которое не завершилось за jobLease
// (например, сервер перезапустился), берётся повторно, но не больше maxJobAttempts раз.
func (s *Store) ClaimJob(ctx context.Context) (Upload, error) {
	_, err := s.pool.Exec(ctx, `
		UPDATE graphs SET status = 'failed', batches = NULL, error = 'Не удалось обработать конспект. Попробуйте загрузить его ещё раз.', locked_at = NULL
		WHERE status = 'processing' AND attempts >= $1 AND locked_at < now() - make_interval(secs => $2)`,
		maxJobAttempts, jobLease.Seconds())
	if err != nil {
		return Upload{}, err
	}
	var up Upload
	missing := false
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			UPDATE graphs SET locked_at = now(), attempts = attempts + 1
			WHERE id = (
				SELECT id FROM graphs
				WHERE status = 'processing' AND attempts < $1
					AND (locked_at IS NULL OR locked_at < now() - make_interval(secs => $2))
				ORDER BY created_at
				LIMIT 1
				FOR UPDATE SKIP LOCKED
			)
			RETURNING id`, maxJobAttempts, jobLease.Seconds()).Scan(&up.GraphID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT filename, mime, data FROM uploads WHERE graph_id = $1 ORDER BY position`, up.GraphID)
		if err != nil {
			return err
		}
		up.Files, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (File, error) {
			var f File
			err := r.Scan(&f.Filename, &f.MIME, &f.Data)
			return f, err
		})
		if err != nil {
			return err
		}
		if len(up.Files) == 0 {
			// Файла нет — обработать нечего; помечаем ошибкой, чтобы задание не повторялось.
			missing = true
			_, err = tx.Exec(ctx, `UPDATE graphs SET status = 'failed', error = $2, locked_at = NULL WHERE id = $1`,
				up.GraphID, "Файл конспекта потерялся. Загрузите его ещё раз.")
		}
		return err
	})
	if err == nil && missing {
		return s.ClaimJob(ctx)
	}
	return up, err
}

// SetStage обновляет этап обработки, который видит пользователь.
func (s *Store) SetStage(ctx context.Context, graphID, stage, note string, batches *domain.BatchProgress) error {
	_, err := s.pool.Exec(ctx, `UPDATE graphs SET stage = $2, stage_note = $3, batches = $4, locked_at = now() WHERE id = $1`,
		graphID, stage, note, batches)
	return err
}

// CompleteGraph сохраняет граф и оставляет документы доступными владельцу.
func (s *Store) CompleteGraph(ctx context.Context, graphID, title, section string, pages int, g domain.Graph) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := replaceContent(ctx, tx, graphID, g); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE graphs SET status = 'ready', title = CASE WHEN $2 = '' THEN title ELSE $2 END,
				section = $3, pages = $4, stage = '', stage_note = '', batches = NULL, error = '', locked_at = NULL
			WHERE id = $1`, graphID, title, section, pages)
		return err
	})
}

// FailGraph помечает обработку неудачной с понятной пользователю причиной и удаляет файл.
func (s *Store) FailGraph(ctx context.Context, graphID, reason string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE graphs SET status = 'failed', error = $2, stage_note = '', batches = NULL, locked_at = NULL WHERE id = $1`,
			graphID, reason)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM uploads WHERE graph_id = $1`, graphID)
		return err
	})
}

// previewSize — сколько понятий показывать в превью графа.
const previewSize = 4

// ListGraphs возвращает графы владельца owner, демо-граф и старые графы без владельца,
// начиная с самых новых. Если query не пуст, остаются графы, в названии или понятиях
// которых встречается query.
func (s *Store) ListGraphs(ctx context.Context, owner, query string) ([]domain.GraphMeta, error) {
	pattern := "%" + escapeLike(strings.ToLower(strings.TrimSpace(query))) + "%"
	rows, err := s.pool.Query(ctx, `
		SELECT `+metaColumns+`,
			ARRAY(
				SELECT n.title FROM nodes n
				LEFT JOIN edges e ON e.from_id = n.id OR e.to_id = n.id
				WHERE n.graph_id = g.id
				GROUP BY n.id
				ORDER BY count(e.id) DESC, n.id
				LIMIT $2
			)
		FROM graphs g
		WHERE (g.is_demo OR g.owner IS NULL OR g.owner = $3)
			AND ($1 = '%%'
				OR lower(g.title) LIKE $1
				OR EXISTS (SELECT 1 FROM nodes n WHERE n.graph_id = g.id AND lower(n.title) LIKE $1))
		ORDER BY g.created_at DESC, g.id`, pattern, previewSize, owner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.GraphMeta, error) {
		var m domain.GraphMeta
		err := r.Scan(append(metaDest(&m), &m.Preview)...)
		return m, err
	})
}

const metaColumns = `g.id, g.title, g.section, g.source, g.is_demo, g.created_at,
	(SELECT count(*) FROM nodes n WHERE n.graph_id = g.id),
	(SELECT count(*) FROM edges e WHERE e.graph_id = g.id),
	g.status, g.stage, g.stage_note, g.batches, g.error, g.pages, coalesce(g.owner, '')`

func metaDest(m *domain.GraphMeta) []any {
	return []any{&m.ID, &m.Title, &m.Section, &m.Source, &m.Demo, &m.CreatedAt, &m.NodeCount, &m.EdgeCount,
		&m.Status, &m.Stage, &m.StageNote, &m.Batches, &m.Error, &m.Pages, &m.Owner}
}

// RenameGraph меняет название готового графа владельца.
func (s *Store) RenameGraph(ctx context.Context, graphID, owner, title string) error {
	result, err := s.pool.Exec(ctx, `
		UPDATE graphs SET title = $2
		WHERE id = $1 AND owner = $3 AND owner <> '' AND NOT is_demo AND status = 'ready'`, graphID, title, owner)
	if err == nil && result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// DeleteGraph удаляет граф вместе с понятиями, связями и файлами (каскадом).
// Удалить можно только свой граф или старый граф без владельца.
func (s *Store) DeleteGraph(ctx context.Context, graphID, owner string) error {
	var demo bool
	var graphOwner string
	err := s.pool.QueryRow(ctx, `SELECT is_demo, coalesce(owner, '') FROM graphs WHERE id = $1`, graphID).Scan(&demo, &graphOwner)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if demo {
		return ErrDemoGraph
	}
	if graphOwner != "" && graphOwner != owner {
		return ErrNotOwner
	}
	_, err = s.pool.Exec(ctx, `DELETE FROM graphs WHERE id = $1`, graphID)
	return err
}

// GraphMeta возвращает сведения об одном графе.
func (s *Store) GraphMeta(ctx context.Context, graphID string) (domain.GraphMeta, error) {
	var m domain.GraphMeta
	err := s.pool.QueryRow(ctx, `SELECT `+metaColumns+` FROM graphs g WHERE g.id = $1`, graphID).Scan(metaDest(&m)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.GraphMeta{}, ErrNotFound
	}
	return m, err
}

const nodeColumns = `n.slug, n.type, n.title, n.section, n.summary, n.formula, n.unit, n.body, n.example,
	n.origin, n.source_quote, n.source_page, n.note, n.warning, n.source_location, n.outline, n.citations`

const edgeSelect = `
	SELECT f.slug, t.slug, e.type, e.description, e.origin, e.citations
	FROM edges e
	JOIN nodes f ON f.id = e.from_id
	JOIN nodes t ON t.id = e.to_id`

func scanNodes(rows pgx.Rows) ([]domain.Node, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Node, error) {
		var n domain.Node
		err := r.Scan(&n.Slug, &n.Type, &n.Title, &n.Section, &n.Summary, &n.Formula, &n.Unit, &n.Body, &n.Example,
			&n.Origin, &n.SourceQuote, &n.SourcePage, &n.Note, &n.Warning, &n.SourceLocation, &n.Outline, &n.Sources)
		return n, err
	})
}

func scanEdges(rows pgx.Rows) ([]domain.Edge, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (domain.Edge, error) {
		var e domain.Edge
		err := r.Scan(&e.From, &e.To, &e.Type, &e.Description, &e.Origin, &e.Sources)
		return e, err
	})
}

// Graph возвращает все узлы и связи графа.
func (s *Store) Graph(ctx context.Context, graphID string) (domain.Graph, error) {
	var graph domain.Graph
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		graph, err = readGraph(ctx, tx, graphID)
		return err
	})
	return graph, err
}

func readGraph(ctx context.Context, tx pgx.Tx, graphID string) (domain.Graph, error) {
	rows, err := tx.Query(ctx, `SELECT `+nodeColumns+` FROM nodes n WHERE n.graph_id = $1 ORDER BY n.id`, graphID)
	if err != nil {
		return domain.Graph{}, err
	}
	nodes, err := scanNodes(rows)
	if err != nil {
		return domain.Graph{}, err
	}
	rows, err = tx.Query(ctx, edgeSelect+` WHERE e.graph_id = $1 ORDER BY e.id`, graphID)
	if err != nil {
		return domain.Graph{}, err
	}
	edges, err := scanEdges(rows)
	if err != nil {
		return domain.Graph{}, err
	}
	return domain.Graph{Nodes: nodes, Edges: edges}, nil
}

// Node возвращает узел графа по slug.
func (s *Store) Node(ctx context.Context, graphID, slug string) (domain.Node, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+nodeColumns+` FROM nodes n WHERE n.graph_id = $1 AND n.slug = $2`, graphID, slug)
	if err != nil {
		return domain.Node{}, err
	}
	nodes, err := scanNodes(rows)
	if err != nil {
		return domain.Node{}, err
	}
	if len(nodes) == 0 {
		return domain.Node{}, ErrNotFound
	}
	return nodes[0], nil
}

// Neighbors возвращает входящие (основания) и исходящие (следствия) связи узла.
func (s *Store) Neighbors(ctx context.Context, graphID, slug string) (incoming, outgoing []domain.Link, err error) {
	rows, err := s.pool.Query(ctx, `
		SELECT true, f.slug, f.title, f.type, e.type, e.description, e.origin, e.citations
		FROM edges e JOIN nodes f ON f.id = e.from_id JOIN nodes t ON t.id = e.to_id
		WHERE t.graph_id = $1 AND t.slug = $2
		UNION ALL
		SELECT false, t.slug, t.title, t.type, e.type, e.description, e.origin, e.citations
		FROM edges e JOIN nodes f ON f.id = e.from_id JOIN nodes t ON t.id = e.to_id
		WHERE f.graph_id = $1 AND f.slug = $2`, graphID, slug)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	incoming, outgoing = []domain.Link{}, []domain.Link{}
	for rows.Next() {
		var in bool
		var l domain.Link
		if err := rows.Scan(&in, &l.Slug, &l.Title, &l.NodeType, &l.EdgeType, &l.Description, &l.Origin, &l.Sources); err != nil {
			return nil, nil, err
		}
		if in {
			incoming = append(incoming, l)
		} else {
			outgoing = append(outgoing, l)
		}
	}
	return incoming, outgoing, rows.Err()
}

// Ancestors возвращает подграф, состоящий из узла и всех его предков
// (узлов, из которых он достижим), вместе с рёбрами между ними.
// Связи существуют только внутри графа, поэтому обход не выходит за его пределы.
func (s *Store) Ancestors(ctx context.Context, graphID, slug string) (domain.Graph, error) {
	const ancestorsCTE = `
		WITH RECURSIVE anc(id) AS (
			SELECT id FROM nodes WHERE graph_id = $1 AND slug = $2
			UNION
			SELECT e.from_id FROM edges e JOIN anc ON e.to_id = anc.id
		)`
	rows, err := s.pool.Query(ctx, ancestorsCTE+`
		SELECT `+nodeColumns+` FROM nodes n JOIN anc ON anc.id = n.id ORDER BY n.id`, graphID, slug)
	if err != nil {
		return domain.Graph{}, err
	}
	nodes, err := scanNodes(rows)
	if err != nil {
		return domain.Graph{}, err
	}
	if len(nodes) == 0 {
		return domain.Graph{}, ErrNotFound
	}
	rows, err = s.pool.Query(ctx, ancestorsCTE+edgeSelect+`
		WHERE e.from_id IN (SELECT id FROM anc) AND e.to_id IN (SELECT id FROM anc)
		ORDER BY e.id`, graphID, slug)
	if err != nil {
		return domain.Graph{}, err
	}
	edges, err := scanEdges(rows)
	if err != nil {
		return domain.Graph{}, err
	}
	return domain.Graph{Nodes: nodes, Edges: edges}, nil
}

// Search ищет узлы графа по подстроке в названии или кратком описании.
// Совпадения в названии идут первыми.
func (s *Store) Search(ctx context.Context, graphID, query string, limit int) ([]domain.Node, error) {
	pattern := "%" + escapeLike(strings.ToLower(query)) + "%"
	rows, err := s.pool.Query(ctx, `
		SELECT `+nodeColumns+` FROM nodes n
		WHERE n.graph_id = $1 AND (lower(n.title) LIKE $2 OR lower(n.summary) LIKE $2 OR lower(n.slug) LIKE $2
			OR lower(n.outline->>'scope') LIKE $2 OR lower(n.outline->>'path') LIKE $2)
		ORDER BY (lower(n.title) LIKE $2) DESC, length(n.title), n.title
		LIMIT $3`, graphID, pattern, limit)
	if err != nil {
		return nil, err
	}
	return scanNodes(rows)
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// Story возвращает сохранённый рассказ по цепочке узла или ErrNotFound.
func (s *Store) Story(ctx context.Context, graphID, slug string) (string, error) {
	var text string
	err := s.pool.QueryRow(ctx, `SELECT text FROM stories WHERE graph_id = $1 AND slug = $2`, graphID, slug).Scan(&text)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return text, err
}

// SaveStory сохраняет рассказ по цепочке узла (заменяя прежний).
func (s *Store) SaveStory(ctx context.Context, graphID, slug, text, model, revision string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var lockedID string
		if err := tx.QueryRow(ctx, `SELECT id FROM graphs WHERE id = $1 FOR UPDATE`, graphID).Scan(&lockedID); err != nil {
			return err
		}
		graph, err := readGraph(ctx, tx, graphID)
		if err != nil {
			return err
		}
		if GraphRevision(graph) != revision {
			return ErrGraphChanged
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO stories (graph_id, slug, text, model) VALUES ($1, $2, $3, $4)
			ON CONFLICT (graph_id, slug) DO UPDATE SET text = EXCLUDED.text, model = EXCLUDED.model, created_at = now()`,
			graphID, slug, text, model)
		return err
	})
}

// OwnerStats — сводка личного пространства для профиля.
type OwnerStats struct {
	Graphs   int `json:"graphs"`
	Concepts int `json:"concepts"`
	Links    int `json:"links"`
	Stories  int `json:"stories"`
	// Sections — сколько графов по каждому разделу физики, самые частые первыми.
	Sections []SectionCount `json:"sections"`
}

type SectionCount struct {
	Section string `json:"section"`
	Graphs  int    `json:"graphs"`
}

// OwnerStats считает готовые графы владельца, их понятия, связи и рассказы ИИ.
func (s *Store) OwnerStats(ctx context.Context, owner string) (OwnerStats, error) {
	st := OwnerStats{Sections: []SectionCount{}}
	if owner == "" {
		return st, nil
	}
	err := s.pool.QueryRow(ctx, `
		SELECT count(*),
			coalesce(sum((SELECT count(*) FROM nodes n WHERE n.graph_id = g.id)), 0),
			coalesce(sum((SELECT count(*) FROM edges e WHERE e.graph_id = g.id)), 0),
			coalesce(sum((SELECT count(*) FROM stories st WHERE st.graph_id = g.id)), 0)
		FROM graphs g WHERE g.owner = $1 AND g.status = 'ready'`, owner).Scan(&st.Graphs, &st.Concepts, &st.Links, &st.Stories)
	if err != nil {
		return st, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT section, count(*) FROM graphs
		WHERE owner = $1 AND status = 'ready' AND section <> ''
		GROUP BY section ORDER BY count(*) DESC, section`, owner)
	if err != nil {
		return st, err
	}
	st.Sections, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (SectionCount, error) {
		var c SectionCount
		return c, r.Scan(&c.Section, &c.Graphs)
	})
	return st, err
}

// SourceFile returns a retained document to the owner of its completed graph.
func (s *Store) SourceFile(ctx context.Context, graphID, owner string, position int) (File, error) {
	var f File
	err := s.pool.QueryRow(ctx, `
		SELECT u.filename, u.mime, u.data FROM uploads u JOIN graphs g ON g.id = u.graph_id
		WHERE g.id = $1 AND g.owner = $2 AND g.status = 'ready' AND u.position = $3`,
		graphID, owner, position).Scan(&f.Filename, &f.MIME, &f.Data)
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, ErrNotFound
	}
	return f, err
}
