package api

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"fuda/internal/domain"
)

func (s *Server) handleStorageStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.storage.Stats(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleStorageList(w http.ResponseWriter, r *http.Request) {
	dir := r.URL.Query().Get("path")
	files, err := s.storage.ListFiles(r.Context(), dir)
	if err != nil {
		writeError(w, err)
		return
	}
	stats, err := s.storage.Stats(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"files": files,
		"stats": stats,
	})
}

func (s *Server) handleStorageRead(w http.ResponseWriter, r *http.Request) {
	filePath := r.URL.Query().Get("path")
	data, err := s.storage.ReadFile(r.Context(), filePath)
	if err != nil {
		writeError(w, err)
		return
	}

	if r.URL.Query().Get("download") == "1" {
		name := filepath.Base(filePath)
		ct := mime.TypeByExtension(filepath.Ext(name))
		if ct == "" {
			ct = http.DetectContentType(data)
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}

	isText := utf8.Valid(data)
	resp := map[string]any{
		"path":    filePath,
		"size":    len(data),
		"is_text": isText,
	}
	if isText {
		resp["content"] = string(data)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleStorageWrite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	entry, err := s.storage.WriteFile(r.Context(), body.Path, []byte(body.Content))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleStorageUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		writeError(w, err)
		return
	}

	dir := strings.TrimSpace(r.FormValue("dir"))
	targetPath := strings.TrimSpace(r.FormValue("path"))
	if targetPath == "" {
		name := filepath.Base(header.Filename)
		if dir != "" && dir != "." && dir != "/" {
			targetPath = path.Join(strings.ReplaceAll(dir, "\\", "/"), name)
		} else {
			targetPath = name
		}
	}

	entry, err := s.storage.WriteFile(r.Context(), targetPath, data)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, entry)
}

func (s *Server) handleStorageDelete(w http.ResponseWriter, r *http.Request) {
	filePath := r.URL.Query().Get("path")
	if err := s.storage.DeleteFile(r.Context(), filePath); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": filePath})
}
