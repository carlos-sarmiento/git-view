package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/carlos-sarmiento/git-view/internal/store"
)

const uiPreferenceKey = "ui"

func (s *Server) getUIPreference(w http.ResponseWriter, r *http.Request) {
	preference, err := s.Store.GetPreference(r.Context(), uiPreferenceKey)
	if errors.Is(err, sql.ErrNoRows) {
		writeProblem(w, http.StatusNotFound, errors.New("UI preference not found"))
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, preference)
}

func (s *Server) putUIPreference(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Value json.RawMessage `json:"value"`
	}
	if !decodeMutation(w, r, &request) {
		return
	}
	preference, err := s.Store.UpsertPreference(r.Context(), uiPreferenceKey, request.Value)
	if errors.Is(err, store.ErrPreferenceValueNotObject) {
		writeProblem(w, http.StatusBadRequest, err)
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, preference)
}
