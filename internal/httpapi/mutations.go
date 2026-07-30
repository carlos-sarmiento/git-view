package httpapi

import (
	"net/http"

	"github.com/carlos-sarmiento/git-view/internal/gitservice"
)

func (s *Server) stage(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	var request gitservice.ChangeSelection
	if !decodeMutation(w, r, &request) {
		return
	}
	record, err := s.Git.Stage(repo, request)
	writeOperation(w, record, err)
}

func (s *Server) unstage(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	var request gitservice.ChangeSelection
	if !decodeMutation(w, r, &request) {
		return
	}
	record, err := s.Git.Unstage(repo, request)
	writeOperation(w, record, err)
}

func (s *Server) discardPreview(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	var request struct {
		Mode  string   `json:"mode"`
		Paths []string `json:"paths"`
	}
	if !decodeMutation(w, r, &request) {
		return
	}
	token, err := s.Git.DiscardStateToken(r.Context(), repo, request.Mode, request.Paths)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mode": request.Mode, "paths": request.Paths, "stateToken": token})
}

func (s *Server) discard(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	var request struct {
		Mode         string   `json:"mode"`
		Paths        []string `json:"paths"`
		Confirmation struct {
			Confirmed          bool   `json:"confirmed"`
			ExpectedStateToken string `json:"expectedStateToken"`
		} `json:"confirmation"`
	}
	if !decodeMutation(w, r, &request) {
		return
	}
	record, err := s.Git.Discard(r.Context(), repo, gitservice.DiscardRequest{
		Mode: request.Mode, Paths: request.Paths, Confirmed: request.Confirmation.Confirmed,
		ExpectedStateToken: request.Confirmation.ExpectedStateToken,
	})
	writeOperation(w, record, err)
}

func (s *Server) createCommit(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	var request struct {
		Mode    string `json:"mode"`
		Message struct {
			Summary string `json:"summary"`
			Body    string `json:"body"`
		} `json:"message"`
		AcknowledgePublishedAmend bool `json:"acknowledgePublishedAmend"`
	}
	if !decodeMutation(w, r, &request) {
		return
	}
	record, err := s.Git.Commit(r.Context(), repo, gitservice.CommitRequest{
		Mode: request.Mode, Summary: request.Message.Summary, Body: request.Message.Body,
		AcknowledgePublishedAmend: request.AcknowledgePublishedAmend,
	})
	writeOperation(w, record, err)
}

func (s *Server) commitDetail(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	detail, err := s.Git.CommitDetail(r.Context(), repo, r.PathValue("sha"))
	if err != nil {
		writeReadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) commitDiff(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	diff, err := s.Git.CommitDiff(r.Context(), repo, r.PathValue("sha"), r.URL.Query().Get("path"))
	if err != nil {
		writeReadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.boundedDiff(diff))
}

func (s *Server) fetch(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	var request struct {
		Remote string `json:"remote"`
	}
	if !decodeOptionalMutation(w, r, &request) {
		return
	}
	record, err := s.Git.Fetch(r.Context(), repo, request.Remote)
	writeOperation(w, record, err)
}

func (s *Server) pull(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	var request gitservice.PullRequest
	if !decodeMutation(w, r, &request) {
		return
	}
	record, err := s.Git.Pull(repo, request)
	writeOperation(w, record, err)
}

func (s *Server) push(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	record, err := s.Git.Push(repo)
	writeOperation(w, record, err)
}

func (s *Server) publish(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	var request gitservice.PublishRequest
	if !decodeMutation(w, r, &request) {
		return
	}
	record, err := s.Git.Publish(r.Context(), repo, request)
	writeOperation(w, record, err)
}

func (s *Server) syncRepository(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	var request struct {
		PullMode string `json:"pullMode"`
	}
	if !decodeMutation(w, r, &request) {
		return
	}
	records, err := s.Git.Sync(repo, gitservice.PullRequest{Mode: request.PullMode})
	if err != nil {
		writeMutationError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, records)
}

func (s *Server) createBranch(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	var request gitservice.CreateBranchRequest
	if !decodeMutation(w, r, &request) {
		return
	}
	record, err := s.Git.CreateBranch(r.Context(), repo, request)
	writeOperation(w, record, err)
}

func (s *Server) checkout(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	var request struct {
		Branch string `json:"branch"`
	}
	if !decodeMutation(w, r, &request) {
		return
	}
	record, err := s.Git.Checkout(r.Context(), repo, request.Branch)
	writeOperation(w, record, err)
}

func (s *Server) operationState(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	status, err := s.cachedRepositoryStatus(r.Context(), repo)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err)
		return
	}
	var token string
	if status.Operation.InProgress {
		token, _ = s.Git.OperationStateToken(r.Context(), repo)
	}
	conflicts := make([]string, 0)
	for _, file := range status.Files {
		if file.Status == "conflicted" {
			conflicts = append(conflicts, file.Path)
		}
	}
	var active any
	if status.Operation.InProgress {
		active = status.Operation.Type
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active": active, "canContinue": status.Operation.ContinueReady,
		"canAbort": status.Operation.AbortAvailable, "conflicts": conflicts, "stateToken": token,
	})
}

func (s *Server) continueOperation(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	record, err := s.Git.ContinueOperation(r.Context(), repo)
	writeOperation(w, record, err)
}

func (s *Server) abortOperation(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.loadRepo(w, r)
	if !ok {
		return
	}
	var request struct {
		Confirmed          bool   `json:"confirmed"`
		ExpectedStateToken string `json:"expectedStateToken"`
	}
	if !decodeMutation(w, r, &request) {
		return
	}
	record, err := s.Git.AbortOperation(r.Context(), repo, request.Confirmed, request.ExpectedStateToken)
	writeOperation(w, record, err)
}

func decodeMutation(w http.ResponseWriter, r *http.Request, destination any) bool {
	if err := decodeJSON(r, destination); err != nil {
		writeProblem(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

// decodeOptionalMutation decodes a mutation body that may be omitted entirely.
func decodeOptionalMutation(w http.ResponseWriter, r *http.Request, destination any) bool {
	if err := decodeOptionalJSON(r, destination); err != nil {
		writeProblem(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

func writeOperation(w http.ResponseWriter, record any, err error) {
	if err != nil {
		writeMutationError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, record)
}
