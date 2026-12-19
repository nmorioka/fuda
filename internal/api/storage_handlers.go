package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"fuda/internal/domain"
)

func (s *Server) handleStorageStats(w http.ResponseWriter, r *http.Request) {
	boardID := r.URL.Query().Get("board_id")
	stats, err := s.storage.Stats(r.Context(), boardID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleStorageList(w http.ResponseWriter, r *http.Request) {
	boardID := r.URL.Query().Get("board_id")
	dir := r.URL.Query().Get("path")
	files, err := s.storage.ListFiles(r.Context(), boardID, dir)
	if err != nil {
		writeError(w, err)
		return
	}
	stats, err := s.storage.Stats(r.Context(), boardID)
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
	boardID := r.URL.Query().Get("board_id")
	filePath := r.URL.Query().Get("path")
	isDownload := r.URL.Query().Get("download") == "1"
	isInline := r.URL.Query().Get("inline") == "1"

	if isDownload || isInline {
		rc, entry, err := s.storage.OpenFile(r.Context(), boardID, filePath)
		if err != nil {
			writeError(w, err)
			return
		}
		defer rc.Close()

		// Sniff up to 512 bytes for content-type detection without buffering the whole file.
		var sniffBuf [512]byte
		n, readErr := io.ReadFull(rc, sniffBuf[:])
		if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
			writeError(w, readErr)
			return
		}
		head := sniffBuf[:n]

		ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(entry.Name)))
		if ct == "" {
			if len(head) > 0 {
				ct = http.DetectContentType(head)
			} else {
				ct = "application/octet-stream"
			}
		}

		disposition := "attachment"
		if isInline && isSafeInlineContentType(ct) {
			disposition = "inline"
		}

		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Length", strconv.FormatInt(entry.Size, 10))
		w.Header().Set("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, entry.Name))
		w.WriteHeader(http.StatusOK)

		reader := io.MultiReader(bytes.NewReader(head), rc)
		_, _ = io.Copy(w, reader)
		return
	}

	data, err := s.storage.ReadFile(r.Context(), boardID, filePath)
	if err != nil {
		writeError(w, err)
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

func isSafeInlineContentType(ct string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	switch base {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "image/bmp",
		"application/pdf", "text/plain", "text/csv", "application/json":
		return true
	}
	return strings.HasPrefix(base, "audio/") || strings.HasPrefix(base, "video/")
}

func (s *Server) handleStorageWrite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BoardID string `json:"board_id"`
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, domain.ErrInvalidInput)
		return
	}
	boardID := body.BoardID
	if boardID == "" {
		boardID = r.URL.Query().Get("board_id")
	}
	entry, err := s.storage.WriteFile(r.Context(), boardID, body.Path, []byte(body.Content))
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

	boardID := strings.TrimSpace(r.FormValue("board_id"))
	if boardID == "" {
		boardID = r.URL.Query().Get("board_id")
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

	entry, err := s.storage.WriteFile(r.Context(), boardID, targetPath, data)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, entry)
}

func (s *Server) handleStorageDelete(w http.ResponseWriter, r *http.Request) {
	boardID := r.URL.Query().Get("board_id")
	filePath := r.URL.Query().Get("path")
	if err := s.storage.DeleteFile(r.Context(), boardID, filePath); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": filePath})
}
