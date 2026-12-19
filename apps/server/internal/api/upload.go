package api

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/pool"
)

// registerUploadHandler handles multipart image/screenshot uploads (Ctrl+V, drag-and-drop).
func (s *Server) registerUploadHandler(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/items/upload", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		u, err := auth.RequireUser(ctx)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"detail": "authentication required"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 26<<20)
		if err := r.ParseMultipartForm(25 << 20); err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"detail": "file too large or invalid multipart form"})
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()

		file, header, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "missing file field"})
			return
		}
		defer file.Close()

		var spacePtr *uuid.UUID
		if sidStr := strings.TrimSpace(r.FormValue("space_id")); sidStr != "" {
			if parsed, err := uuid.Parse(sidStr); err == nil {
				spacePtr = &parsed
			}
		}
		spaceID, spaceName, spaceShortID, err := s.resolveWritableSpace(ctx, u.ID, spacePtr)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"detail": "target space not found"})
			return
		}

		var tags []string
		if rawTags := strings.TrimSpace(r.FormValue("tags")); rawTags != "" {
			tags = strings.Split(rawTags, ",")
		}

		res, err := s.PoolSvc.IngestImage(ctx, pool.IngestImageInput{
			UserID:        u.ID,
			SpaceID:       spaceID,
			SpaceName:     spaceName,
			SpaceShortID:  spaceShortID,
			Domain:        "upload",
			Title:         r.FormValue("title"),
			FallbackTitle: header.Filename,
			UserNote:      r.FormValue("user_note"),
			Tags:          tags,
			Body:          file,
		})
		if err != nil {
			status := http.StatusInternalServerError
			detail := "failed to save item"
			if strings.HasPrefix(err.Error(), "invalid image:") {
				status = http.StatusBadRequest
				detail = "unsupported or invalid image"
			}
			writeJSON(w, status, map[string]string{"detail": detail})
			return
		}

		writeJSON(w, http.StatusCreated, map[string]any{
			"item": toItemDTO(res.Item, res.SpaceName, res.SpaceShortID),
		})
	})
}
