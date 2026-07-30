package httpapi

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/store"
)

func (s *Server) listExclusions(w http.ResponseWriter, r *http.Request) {
	exclusions, err := s.Store.ListExclusions(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"exclusions": exclusions})
}

func (s *Server) createExclusion(w http.ResponseWriter, r *http.Request) {
	var request struct {
		RootID       string `json:"rootId"`
		RelativePath string `json:"relativePath"`
		Reason       string `json:"reason"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeProblem(w, http.StatusBadRequest, err)
		return
	}
	root, ok := s.root(request.RootID)
	if !ok {
		writeProblem(w, http.StatusBadRequest, errors.New("unknown configured root"))
		return
	}
	relativePath, err := exclusionRelativePath(root.Path, request.RelativePath)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err)
		return
	}
	reason := strings.TrimSpace(request.Reason)
	if reason == "" {
		writeProblem(w, http.StatusBadRequest, errors.New("exclusion reason is required"))
		return
	}
	if len(reason) > 500 {
		writeProblem(w, http.StatusBadRequest, errors.New("exclusion reason exceeds 500 characters"))
		return
	}
	now := time.Now().UTC()
	exclusion, err := s.Store.CreateExclusion(r.Context(), store.Exclusion{
		ID: fmt.Sprintf("ex_%d", now.UnixNano()), RootID: root.ID,
		RelativePath: relativePath, Reason: reason, CreatedAt: now,
	})
	if errors.Is(err, store.ErrExclusionExists) {
		writeProblem(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, exclusion)
}

func (s *Server) deleteExclusion(w http.ResponseWriter, r *http.Request) {
	err := s.Store.DeleteExclusion(r.Context(), r.PathValue("exclusionId"))
	if errors.Is(err, sql.ErrNoRows) {
		writeProblem(w, http.StatusNotFound, errors.New("exclusion not found"))
		return
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func exclusionRelativePath(rootPath, raw string) (string, error) {
	if strings.TrimSpace(raw) == "" || filepath.IsAbs(raw) || strings.IndexByte(raw, 0) >= 0 {
		return "", errors.New("a non-empty relative exclusion path is required")
	}
	cleaned := filepath.Clean(filepath.FromSlash(raw))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", errors.New("exclusion path must remain inside its configured root")
	}
	candidate := filepath.Join(rootPath, cleaned)
	relative, err := filepath.Rel(rootPath, candidate)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", errors.New("exclusion path must remain inside its configured root")
	}
	return filepath.ToSlash(relative), nil
}
