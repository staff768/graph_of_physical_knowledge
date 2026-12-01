package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"graph_of_physical_knowledge/internal/content"
	"graph_of_physical_knowledge/internal/domain"
	"graph_of_physical_knowledge/internal/storage"
)

func (h *handler) editGraph(copyGraph bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		meta := graphFrom(r)
		switch {
		case !copyGraph && (meta.Demo || meta.Owner == "" || meta.Owner != ownerFrom(r)):
			writeError(w, http.StatusForbidden, "Редактировать можно только свой граф.")
			return
		case meta.Status != domain.StatusReady:
			writeError(w, http.StatusConflict, "Редактировать можно только готовый граф.")
			return
		}

		var input struct {
			Revision string `json:"revision"`
			domain.Graph
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
		if err != nil || json.Unmarshal(body, &input) != nil || len(input.Revision) != 64 || input.Nodes == nil || input.Edges == nil {
			writeError(w, http.StatusBadRequest, "Не удалось прочитать изменения графа.")
			return
		}
		if err := content.Validate(input.Graph); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "Проверьте названия, типы и направление связей. "+err.Error())
			return
		}
		for _, node := range input.Nodes {
			if !node.Origin.Valid() || node.SourcePage < 0 || strings.ContainsRune(
				node.Title+node.Section+node.Summary+node.Formula+node.Unit+node.Body+node.Example+node.SourceQuote+node.Note+node.Warning, 0) {
				writeError(w, http.StatusUnprocessableEntity, "В понятии есть недопустимые данные.")
				return
			}
		}
		for _, edge := range input.Edges {
			if !edge.Origin.Valid() || strings.ContainsRune(edge.Description, 0) {
				writeError(w, http.StatusUnprocessableEntity, "В связи есть недопустимые данные.")
				return
			}
		}

		id := ""
		if copyGraph {
			id = newGraphID()
		}
		err = h.store.SaveGraphEdit(r.Context(), meta.ID, ownerFrom(r), input.Revision, id, input.Graph)
		switch {
		case errors.Is(err, storage.ErrGraphChanged):
			writeError(w, http.StatusConflict, "Граф уже изменился. Откройте свежую версию перед сохранением.")
		case errors.Is(err, storage.ErrNotFound):
			writeError(w, http.StatusNotFound, "Граф не найден.")
		case errors.Is(err, storage.ErrNotOwner):
			writeError(w, http.StatusForbidden, "Редактировать можно только свой граф.")
		case err != nil:
			h.internalError(w, err)
		case copyGraph:
			writeJSON(w, http.StatusCreated, struct {
				ID string `json:"id"`
			}{ID: id})
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}
}
