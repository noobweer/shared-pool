package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

func TestIsUniqueViolation(t *testing.T) {
	if !IsUniqueViolation(&pgconn.PgError{Code: "23505"}) {
		t.Fatal("expected 23505 to be recognized as unique violation")
	}
	if IsUniqueViolation(&pgconn.PgError{Code: "23503"}) {
		t.Fatal("did not expect 23503 to be recognized as unique violation")
	}
	if IsUniqueViolation(errors.New("other error")) {
		t.Fatal("did not expect plain error to be recognized as unique violation")
	}
}

func TestServiceValidationAndOwnerRBAC(t *testing.T) {
	svc := NewService(nil, nil, nil)
	ctx := context.Background()
	member := &db.User{ID: uuid.New(), Role: "member"}

	if _, err := svc.UpdateDisplayName(ctx, member.ID, "   "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty display name err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.CreateAPIToken(ctx, member.ID, "  "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty token name err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.ListInvites(ctx, member); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member ListInvites err = %v, want ErrForbidden", err)
	}
	if _, err := svc.CreateInvite(ctx, member); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member CreateInvite err = %v, want ErrForbidden", err)
	}
	if err := svc.DeleteInvite(ctx, member, "code"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member DeleteInvite err = %v, want ErrForbidden", err)
	}
}
