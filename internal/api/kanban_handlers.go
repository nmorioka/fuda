package api

import (
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"

	"fuda/internal/domain"
	"fuda/internal/service"
)

func (s *Server) handleListBoards(w http.ResponseWriter, r *http.Request) {
	boards, err := s.kanban.ListBoards(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"boards": boards})
}

func (s *Server) handleCreateBoard(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	board, err := s.kanban.CreateBoard(r.Context(), service.CreateBoardInput{
		ID:          body.ID,
		Name:        body.Name,
		Description: body.Description,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, board)
}

func (s *Server) handleUpdateBoard(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	board, err := s.kanban.UpdateBoard(r.Context(), service.UpdateBoardInput{
		ID:          id,
		Name:        body.Name,
		Description: body.Description,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, board)
}

func (s *Server) handleDeleteBoard(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.kanban.DeleteBoard(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	boardID := r.URL.Query().Get("board_id")
	status := domain.TaskStatus(r.URL.Query().Get("status"))
	tasks, err := s.kanban.ListTasks(r.Context(), boardID, status)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	task, err := s.kanban.GetTask(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BoardID     string              `json:"board_id"`
		Title       string              `json:"title"`
		Description string              `json:"description"`
		Status      domain.TaskStatus   `json:"status"`
		Priority    domain.TaskPriority `json:"priority"`
		Assignee    string              `json:"assignee"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	task, err := s.kanban.CreateTask(r.Context(), service.CreateTaskInput{
		BoardID:     body.BoardID,
		Title:       body.Title,
		Description: body.Description,
		Status:      body.Status,
		Priority:    body.Priority,
		Assignee:    body.Assignee,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

func (s *Server) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Title       *string              `json:"title"`
		Description *string              `json:"description"`
		Status      *domain.TaskStatus   `json:"status"`
		Priority    *domain.TaskPriority `json:"priority"`
		Assignee    *string              `json:"assignee"`
		Position    *int                 `json:"position"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	task, err := s.kanban.UpdateTask(r.Context(), service.UpdateTaskInput{
		ID:          id,
		Title:       body.Title,
		Description: body.Description,
		Status:      body.Status,
		Priority:    body.Priority,
		Assignee:    body.Assignee,
		Position:    body.Position,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleMoveTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Status   domain.TaskStatus `json:"status"`
		Position int               `json:"position"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	task, err := s.kanban.MoveTask(r.Context(), id, body.Status, body.Position)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.kanban.DeleteTask(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (s *Server) handleAddComment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	comment, err := s.kanban.AddComment(r.Context(), id, body.Content)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, comment)
}

func (s *Server) handleAddAttachment(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}

	var headers []*multipart.FileHeader
	if r.MultipartForm != nil {
		headers = append(headers, r.MultipartForm.File["file"]...)
		headers = append(headers, r.MultipartForm.File["files"]...)
	}
	if len(headers) == 0 {
		writeError(w, domain.ErrInvalidInput)
		return
	}

	created := make([]*domain.Attachment, 0, len(headers))
	for _, fh := range headers {
		f, err := fh.Open()
		if err != nil {
			writeError(w, err)
			return
		}
		data, readErr := io.ReadAll(f)
		_ = f.Close()
		if readErr != nil {
			writeError(w, readErr)
			return
		}

		att, err := s.kanban.AttachFile(r.Context(), taskID, fh.Filename, fh.Header.Get("Content-Type"), data)
		if err != nil {
			writeError(w, err)
			return
		}
		created = append(created, att)
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"attachments": created,
	})
}

func (s *Server) handleDeleteAttachment(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	attachmentID := r.PathValue("attachmentId")
	if err := s.kanban.DeleteAttachment(r.Context(), taskID, attachmentID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": attachmentID})
}

func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	filter := domain.AuditFilter{
		BoardID:    q.Get("board_id"),
		ActorType:  domain.ActorType(q.Get("actor_type")),
		TargetType: q.Get("target_type"),
		Limit:      limit,
		Offset:     offset,
	}
	logs, err := s.kanban.ListAuditLogs(r.Context(), filter)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}
