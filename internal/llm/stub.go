package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Stub — заглушка без сети для разработки и тестов пайплайна. Строит граф по
// простым правилам: пронумерованные заголовки конспекта становятся законами,
// строки с формулами под ними — формулами. Цитаты берутся из текста дословно.
type Stub struct{}

func (Stub) Name() string { return "stub" }

var (
	stubAction  = regexp.MustCompile(`(?m)^([^\n.]{2,64}?) (утверждает|отвечает за|регулирует|подчиняется) ([^\n.]+)`)
	stubSource  = regexp.MustCompile(`(?m)^\[(\d+)\]$`)
	stubHeading = regexp.MustCompile(`(?m)^\d+\.\s+(.+)$`)
	stubFormula = regexp.MustCompile(`[^.:\n]*\b[A-Za-zΑ-Ωα-ωℰ][\wℰ]*\s*=\s*[^.,;\n]+`)
)

func (Stub) Complete(_ context.Context, req Request) (Response, error) {
	if req.Task != "extract" {
		// Проверка формул и исправления: заглушке нечего исправлять.
		return Response{Text: `{"issues": []}`}, nil
	}
	text := ""
	for _, m := range req.Messages {
		if m.Role == "user" {
			text = m.Text
		}
	}
	type node struct {
		Source  int      `json:"source,omitempty"`
		Kind    string   `json:"kind,omitempty"`
		Scope   string   `json:"scope,omitempty"`
		Path    []string `json:"path,omitempty"`
		Slug    string   `json:"slug"`
		Type    string   `json:"type"`
		Title   string   `json:"title"`
		Summary string   `json:"summary"`
		Formula string   `json:"formula,omitempty"`
		Origin  string   `json:"origin"`
		Quote   string   `json:"quote"`
	}
	type edge struct {
		Source int    `json:"source,omitempty"`
		Quote  string `json:"quote,omitempty"`
		From   string `json:"from"`
		To     string `json:"to"`
		Type   string `json:"type"`
		Origin string `json:"origin"`
	}
	var nodes []node
	var edges []edge
	regulation := false
	markers := stubSource.FindAllStringSubmatchIndex(text, -1)
	source := 0
	sections := stubHeading.FindAllStringSubmatchIndex(text, -1)
	for i, loc := range sections {
		for len(markers) > 0 && markers[0][0] < loc[0] {
			source, _ = strconv.Atoi(text[markers[0][2]:markers[0][3]])
			markers = markers[1:]
		}
		title := strings.TrimSpace(text[loc[2]:loc[3]])
		end := len(text)
		if i+1 < len(sections) {
			end = sections[i+1][0]
		}
		law := fmt.Sprintf("topic-%d", i+1)
		formulas := stubFormula.FindAllString(text[loc[1]:end], 3)
		kind := "concept"
		if len(formulas) != 0 {
			kind = "law"
		}
		nodes = append(nodes, node{Source: source, Slug: law, Type: kind, Title: title, Summary: title, Origin: "explicit", Quote: title})
		for j, m := range stubAction.FindAllStringSubmatch(text[loc[1]:end], -1) {
			regulation = true
			action := map[string]string{"утверждает": "approves", "отвечает за": "responsible_for", "регулирует": "regulates", "подчиняется": "reports_to"}[m[2]]
			actor := fmt.Sprintf("actor-%d-%d", i, j)
			target := fmt.Sprintf("target-%d-%d", i, j)
			nodes = append(nodes, node{Source: source, Slug: actor, Type: "concept", Title: m[1], Kind: "role", Scope: title, Path: []string{title}, Quote: m[0], Origin: "explicit"},
				node{Source: source, Slug: target, Type: "concept", Title: m[3], Path: []string{title}, Quote: m[0], Origin: "explicit"})
			edges = append(edges, edge{Source: source, From: actor, To: target, Type: action, Quote: m[0], Origin: "explicit"})
		}
		if i > 0 && !regulation {
			edges = append(edges, edge{From: fmt.Sprintf("topic-%d", i), To: law, Type: "requires", Origin: "inferred"})
		}
		for j, f := range formulas {
			f = strings.TrimSpace(f)
			slug := fmt.Sprintf("formula-%d-%d", i+1, j+1)
			nodes = append(nodes, node{Source: source, Slug: slug, Type: "formula", Title: f, Summary: f, Formula: f, Origin: "explicit", Quote: f})
			edges = append(edges, edge{Source: source, From: law, To: slug, Type: "formulates", Origin: "explicit", Quote: f})
		}
	}
	title, section := "Конспект", "Физика"
	if regulation {
		title, section = "Регламент", "Организация"
	}
	out, err := json.Marshal(map[string]any{"title": title, "section": section, "nodes": nodes, "edges": edges})
	if err != nil {
		return Response{}, err
	}
	return Response{Text: string(out)}, nil
}
