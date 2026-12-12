package httpapi

import (
	"bytes"
	"context"
	"errors"
	"html/template"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"graph_of_physical_knowledge/internal/document"
	"graph_of_physical_knowledge/internal/domain"
	"graph_of_physical_knowledge/internal/storage"
)

type sourceStore interface {
	SourceFile(context.Context, string, string, int) (storage.File, error)
}

var sourceTemplate = template.Must(template.New("source").Parse(`<!doctype html>
<html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Name}}</title><style>
body{font:16px system-ui,sans-serif;max-width:100rem;margin:2rem auto;padding:0 1rem;color-scheme:light dark}
li{white-space:pre-wrap;overflow-wrap:anywhere;padding:.15rem .5rem;scroll-margin-top:2rem}
li:target{background:#ffe291;color:#222}img{max-width:100%}a{overflow-wrap:anywhere}

.pdf-source{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr);gap:1.5rem;align-items:start}
.pdf-preview{position:sticky;top:1rem;width:100%;height:calc(100dvh - 2rem);border:1px solid #8885}
@media(max-width:760px){.pdf-source{display:block}.pdf-preview{position:static;height:48dvh}}
</style><main>
<h1>{{.Name}}</h1>
{{if .Page}}<p>Страница {{.Page}}</p>{{end}}
<p><a href="{{.Original}}" target="_blank" rel="noopener">Открыть исходный файл</a></p>
{{if .Image}}
<img src="{{.Original}}" alt="Исходная страница">
{{else}}
<div{{if .PDF}} class="pdf-source"{{end}}>
{{if .PDF}}<iframe class="pdf-preview" src="{{.Original}}" title="Исходный PDF"></iframe>{{end}}
<section aria-label="Текст страницы">
{{if .PDF}}<h2>Текст страницы</h2>{{end}}
<ol>{{range .Lines}}<li id="line-{{.Number}}">{{.Text}}</li>{{end}}</ol>
</section>
</div>
{{end}}
</main></html>`))

func (h *handler) source(w http.ResponseWriter, r *http.Request) {
	meta := graphFrom(r)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if meta.Owner == "" || meta.Owner != ownerFrom(r) || meta.Status != domain.StatusReady {
		writeError(w, http.StatusNotFound, "Источник недоступен.")
		return
	}
	position, err := strconv.Atoi(chi.URLParam(r, "position"))
	store, ok := h.store.(sourceStore)
	if err != nil || position < 0 || !ok {
		writeError(w, http.StatusNotFound, "Источник не найден.")
		return
	}
	file, err := store.SourceFile(r.Context(), meta.ID, ownerFrom(r), position)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Источник не найден.")
		return
	}
	if err != nil {
		h.internalError(w, err)
		return
	}

	if r.URL.Query().Get("original") == "1" {
		disposition := "attachment"
		if file.MIME == "application/pdf" || file.MIME == "image/jpeg" || file.MIME == "image/png" {
			disposition = "inline"
		}
		w.Header().Set("Content-Type", file.MIME)
		w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": file.Filename}))
		http.ServeContent(w, r, file.Filename, time.Time{}, bytes.NewReader(file.Data))
		return
	}

	type line struct {
		Number int
		Text   string
	}
	view := struct {
		Name, Original string
		Page           int
		Image, PDF     bool
		Lines          []line
	}{Name: file.Filename, Original: "?original=1", Image: strings.HasPrefix(file.MIME, "image/"), PDF: file.MIME == "application/pdf"}
	view.Page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	if !view.Image {
		doc, err := document.Parse(file.MIME, file.Data)
		if err != nil {
			h.internalError(w, err)
			return
		}
		for _, p := range doc.Pages {
			if p.Number != view.Page {
				continue
			}
			for i, text := range p.Lines() {
				view.Lines = append(view.Lines, line{i + 1, text})
			}
			break
		}
		if len(view.Lines) == 0 {
			writeError(w, http.StatusNotFound, "Страница не найдена.")
			return
		}
		if view.PDF {
			view.Original += "#page=" + strconv.Itoa(view.Page)
		}
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; frame-src 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := sourceTemplate.Execute(w, view); err != nil {
		h.log.Warn("render source", "err", err)
	}
}
