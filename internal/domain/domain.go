// Package domain описывает сущности графа физических знаний.
package domain

import "time"

// NodeType — тип узла графа.
type NodeType string

const (
	NodeConcept    NodeType = "concept"
	NodeLaw        NodeType = "law"        // фундаментальный закон или принцип
	NodeQuantity   NodeType = "quantity"   // физическая величина
	NodeFormula    NodeType = "formula"    // математическое соотношение
	NodePhenomenon NodeType = "phenomenon" // природное или техническое явление
)

func (t NodeType) Valid() bool {
	switch t {
	case NodeConcept, NodeLaw, NodeQuantity, NodeFormula, NodePhenomenon:
		return true
	}
	return false
}

// EdgeType — тип связи. Ребро всегда направлено от более фундаментального
// узла (основания) к зависимому (следствию).
type EdgeType string

const (
	EdgeResponsible EdgeType = "responsible_for"
	EdgeApproves    EdgeType = "approves"
	EdgeReports     EdgeType = "reports_to"
	EdgeRegulates   EdgeType = "regulates"
	EdgeDeadline    EdgeType = "deadline"
	EdgeCondition   EdgeType = "condition"
	EdgeRelated     EdgeType = "related"
	EdgeRequires    EdgeType = "requires"
	EdgePartOf      EdgeType = "part_of"
	EdgeFormulates  EdgeType = "formulates" // закон → формула: закон записывается формулой
	EdgeUsedIn      EdgeType = "used_in"    // величина → формула: величина входит в формулу
	EdgeDerives     EdgeType = "derives"    // формула → формула: одна выводится из другой
	EdgeExplains    EdgeType = "explains"   // закон/формула → явление: объясняет явление
	EdgeCauses      EdgeType = "causes"     // явление → явление: причинно-следственная связь
	EdgeDefines     EdgeType = "defines"    // закон/формула → величина: вводит величину
)

func (t EdgeType) Valid() bool {
	switch t {
	case EdgeDeadline, EdgeCondition, EdgeResponsible, EdgeApproves, EdgeReports, EdgeRegulates, EdgeRelated, EdgeRequires, EdgePartOf, EdgeFormulates, EdgeUsedIn, EdgeDerives, EdgeExplains, EdgeCauses, EdgeDefines:
		return true
	}
	return false
}

// Origin — откуда взят узел или связь.
type Origin string

const (
	OriginManual   Origin = ""         // граф собран вручную (демо-граф)
	OriginExplicit Origin = "explicit" // прямо написано в конспекте
	OriginInferred Origin = "inferred" // дополнено моделью из общих знаний
)

func (o Origin) Valid() bool {
	return o == OriginManual || o == OriginExplicit || o == OriginInferred
}

type SourceLocation struct {
	File int `json:"file"`
	Page int `json:"page,omitempty"`
	Line int `json:"line,omitempty"`
}

// Outline stores the reading path independently of semantic relations.
type Outline struct {
	Profile string   `json:"profile"`
	Kind    string   `json:"kind,omitempty"`
	Scope   string   `json:"scope,omitempty"`
	Path    []string `json:"path,omitempty"`
}

type Citation struct {
	SourceLocation
	Quote      string `json:"quote"`
	Unverified bool   `json:"unverified,omitempty"`
}

type Node struct {
	Outline *Outline   `json:"outline,omitempty" yaml:"-"`
	Sources []Citation `json:"sources,omitempty" yaml:"-"`
	Slug    string     `json:"slug"`
	Type    NodeType   `json:"type"`
	Title   string     `json:"title"`
	Section string     `json:"section"`
	Summary string     `json:"summary"`
	// Formula — запись в LaTeX (для формул, законов и величин).
	Formula string `json:"formula,omitempty"`
	// Unit — единица измерения в LaTeX (для величин).
	Unit string `json:"unit,omitempty"`
	// Body — подробное описание в Markdown с LaTeX-вставками.
	Body string `json:"body,omitempty"`
	// Example — числовой пример в Markdown с LaTeX-вставками.
	Example string `json:"example,omitempty"`

	// Поля графов, построенных по конспекту.
	Origin         Origin          `json:"origin,omitempty" yaml:"-"`
	SourceLocation *SourceLocation `json:"sourceLocation,omitempty" yaml:"-"`
	SourceQuote    string          `json:"sourceQuote,omitempty" yaml:"-"` // цитата из конспекта
	SourcePage     int             `json:"sourcePage,omitempty" yaml:"-"`  // страница цитаты, 0 — неизвестна
	Note           string          `json:"note,omitempty" yaml:"-"`        // пояснение к дополнению моделью
	Warning        string          `json:"warning,omitempty" yaml:"-"`     // возможная ошибка в конспекте
}

type Edge struct {
	Sources     []Citation `json:"sources,omitempty" yaml:"-"`
	From        string     `json:"from"`
	To          string     `json:"to"`
	Type        EdgeType   `json:"type"`
	Description string     `json:"description,omitempty"`
	Origin      Origin     `json:"origin,omitempty" yaml:"-"`
}

// GraphStatus — состояние построения графа.
type GraphStatus string

const (
	StatusProcessing GraphStatus = "processing"
	StatusReady      GraphStatus = "ready"
	StatusFailed     GraphStatus = "failed"
)

// GraphMeta — сведения о графе для библиотеки.
type GraphMeta struct {
	ID        string    `json:"id" yaml:"id"`
	Title     string    `json:"title" yaml:"title"`
	Section   string    `json:"section" yaml:"section"`
	Source    string    `json:"source" yaml:"source"`
	Demo      bool      `json:"demo" yaml:"demo"`
	CreatedAt time.Time `json:"createdAt" yaml:"-"`
	NodeCount int       `json:"nodeCount" yaml:"-"`
	EdgeCount int       `json:"edgeCount" yaml:"-"`
	// Preview — несколько самых связанных понятий графа для превью на карточке.
	Preview []string `json:"preview" yaml:"-"`

	Status    GraphStatus    `json:"status" yaml:"-"`
	Stage     string         `json:"stage,omitempty" yaml:"-"`     // текущий этап обработки
	StageNote string         `json:"stageNote,omitempty" yaml:"-"` // подробность этапа, например «найдено 9 понятий»
	Batches   *BatchProgress `json:"batches,omitempty" yaml:"-"`
	Error     string         `json:"error,omitempty" yaml:"-"` // причина ошибки для пользователя
	Pages     int            `json:"pages,omitempty" yaml:"-"`

	// Owner — хэш личного ключа владельца; пусто у демо-графа и старых графов.
	Owner string `json:"-" yaml:"-"`
	// Mine — спрашивающий может удалить граф.
	Mine bool `json:"mine" yaml:"-"`
	// CanRename — спрашивающий владеет готовым графом и может изменить его название.
	CanRename bool `json:"canRename,omitempty" yaml:"-"`
}

// Link — связь узла с соседом, вместе с краткими данными соседа.
type Link struct {
	Sources     []Citation `json:"sources,omitempty"`
	Origin      Origin     `json:"origin,omitempty"`
	Slug        string     `json:"slug"`
	Title       string     `json:"title"`
	NodeType    NodeType   `json:"nodeType"`
	EdgeType    EdgeType   `json:"edgeType"`
	Description string     `json:"description,omitempty"`
}

type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// BatchProgress counts original batches. Retries and split subparts do not increase Total.
type BatchProgress struct {
	Done    int `json:"done"`
	Total   int `json:"total"`
	Running int `json:"running"`
}
