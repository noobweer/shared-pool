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

func buildImageMultipart(t *testing.T, fields map[string]string, fileMIME string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, "file", "test.png"))
	hdr.Set("Content-Type", fileMIME)
	fw, err := mw.CreatePart(hdr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	_ = mw.Close()
	return &buf, mw.FormDataContentType()
}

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
			req = req.WithContext(auth.WithUser(req.Context(), bearerUser, auth.SourceBearer))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("bearer request got %d, want 401 (body: %s)", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestUploadValidationAndAuth(t *testing.T) {
	mux := http.NewServeMux()
	NewHumaAPI(mux, &Server{})
	user := &db.User{ID: uuid.New(), Role: "member"}

	// Unauthenticated upload with valid image multipart must strictly return 401 (not 422).
	buf, ct := buildImageMultipart(t, nil, "image/png")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/items/upload", buf)
	req.Header.Set("Content-Type", ct)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth upload status = %d, want strictly 401 (body: %s)", rec.Code, rec.Body.String())
	}

	// Authenticated upload omitting optional fields (title, user_note, tags) accepts form and validates space_id -> 400.
	buf, ct = buildImageMultipart(t, map[string]string{"space_id": "not-a-uuid"}, "image/png")
	req = httptest.NewRequest(http.MethodPost, "/api/v1/items/upload", buf)
	req.Header.Set("Content-Type", ct)
	req = req.WithContext(auth.WithUser(req.Context(), user, auth.SourceSession))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid space_id status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
	}

	// Non-image MIME type is rejected with 422.
	buf, ct = buildImageMultipart(t, nil, "application/octet-stream")
	req = httptest.NewRequest(http.MethodPost, "/api/v1/items/upload", buf)
	req.Header.Set("Content-Type", ct)
	req = req.WithContext(auth.WithUser(req.Context(), user, auth.SourceSession))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("non-image upload status = %d, want 422 (body: %s)", rec.Code, rec.Body.String())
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

func TestOpenAPIInputValidationBounds(t *testing.T) {
	mux := http.NewServeMux()
	NewHumaAPI(mux, &Server{})
	user := &db.User{ID: uuid.New(), Role: "owner"}

	// list-items rejects limit > 200 and negative offset with 422, invalid space_id with 400.
	for _, tc := range []struct {
		name string
		url  string
		want int
	}{
		{"limit over max", "/api/v1/items?limit=201", http.StatusUnprocessableEntity},
		{"negative offset", "/api/v1/items?offset=-1", http.StatusUnprocessableEntity},
		{"invalid space_id", "/api/v1/items?space_id=not-a-uuid", http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.url, nil)
			req = req.WithContext(auth.WithUser(req.Context(), user, auth.SourceSession))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("GET %s status = %d, want %d (body: %s)", tc.url, rec.Code, tc.want, rec.Body.String())
			}
		})
	}

	// apply-auto-organize rejects > 50 sections at OpenAPI validation layer (422).
	var buf bytes.Buffer
	buf.WriteString(`{"plan":{"mode":"heuristic","sections":[`)
	for i := range 51 {
		if i > 0 {
			buf.WriteByte(',')
		}
		fmt.Fprintf(&buf, `{"title":"S%d","color":"neutral","x":0,"y":0,"width":640,"height":420,"item_ids":[]}`, i)
	}
	buf.WriteString(`],"placements":[]}}`)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/spaces/"+uuid.NewString()+"/auto-organize/apply", &buf)
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.WithUser(req.Context(), user, auth.SourceSession))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("apply-auto-organize 51 sections status = %d, want 422 (body: %s)", rec.Code, rec.Body.String())
	}
}
