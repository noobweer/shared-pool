package api

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"testing"

	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

func TestAccessManagementEndpointsRequireSessionAuth(t *testing.T) {
	mux := http.NewServeMux()
	NewHumaAPI(mux, &Server{})

	bearerUser := &db.User{ID: uuid.New(), Role: "owner"}
	endpoints := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/auth/tokens", ""},
		{http.MethodPost, "/api/v1/auth/tokens", `{"name":"cli"}`},
		{http.MethodDelete, "/api/v1/auth/tokens/" + uuid.NewString(), ""},
		{http.MethodDelete, "/api/v1/auth/telegram", ""},
		{http.MethodGet, "/api/v1/auth/invites", ""},
		{http.MethodPost, "/api/v1/auth/invites", ""},
		{http.MethodDelete, "/api/v1/auth/invites/abc123", ""},
	}

	for _, ep := range endpoints {
		t.Run(ep.method+" "+ep.path, func(t *testing.T) {
			req := httptest.NewRequest(ep.method, ep.path, bytes.NewBufferString(ep.body))
			if ep.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			// Bearer API token MUST NOT be allowed to manage tokens, invites, or Telegram link.
			req = req.WithContext(auth.WithUser(req.Context(), bearerUser, auth.SourceBearer))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("bearer request got %d, want 401 (body: %s)", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestUploadRejectsInvalidSpaceIDAndNonImageMIME(t *testing.T) {
	mux := http.NewServeMux()
	NewHumaAPI(mux, &Server{})
	user := &db.User{ID: uuid.New(), Role: "member"}

	// Valid image/png MIME with invalid space_id returns 400.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("space_id", "not-a-uuid"); err != nil {
		t.Fatal(err)
	}
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, "file", "test.png"))
	hdr.Set("Content-Type", "image/png")
	fw, err := mw.CreatePart(hdr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/items/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req = req.WithContext(auth.WithUser(req.Context(), user, auth.SourceSession))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid space_id status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
	}

	// Non-image MIME type (default application/octet-stream from CreateFormFile) is rejected with 422.
	var badBuf bytes.Buffer
	badMW := multipart.NewWriter(&badBuf)
	badFW, err := badMW.CreateFormFile("file", "payload.bin")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = badFW.Write([]byte("not an image"))
	_ = badMW.Close()

	req = httptest.NewRequest(http.MethodPost, "/api/v1/items/upload", &badBuf)
	req.Header.Set("Content-Type", badMW.FormDataContentType())
	req = req.WithContext(auth.WithUser(req.Context(), user, auth.SourceSession))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("non-image upload status = %d, want 422 (body: %s)", rec.Code, rec.Body.String())
	}

	// Unauthenticated upload returns 401.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/items/upload", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unauth upload status = %d, want 401/422", rec.Code)
	}
}

func TestHealthEndpoint(t *testing.T) {
	mux := http.NewServeMux()
	NewHumaAPI(mux, &Server{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", rec.Code)
	}
}
