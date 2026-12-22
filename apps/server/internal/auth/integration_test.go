package auth_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/db"
	sqlc "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/shortid"
)

func openAuthTestServiceWithPool(t *testing.T) (*pgxpool.Pool, *sqlc.Queries) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping auth PostgreSQL integration tests")
	}
	ctx := context.Background()
	p, err := db.ConnectAndMigrate(ctx, dsn)
	if err != nil {
		t.Fatalf("ConnectAndMigrate: %v", err)
	}
	t.Cleanup(p.Close)
	return p, sqlc.New(p)
}

func TestAuthTokenInviteCapsAndConcurrentTelegramLinkLivePG(t *testing.T) {
	ctx := context.Background()
	p, q := openAuthTestServiceWithPool(t)
	svc := auth.NewService(p, q, nil)

	owner, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		Email:        fmt.Sprintf("auth-owner-%s@example.test", shortid.New(6)),
		PasswordHash: "hash",
		DisplayName:  "Auth Owner",
		Role:         "owner",
	})
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	t.Cleanup(func() {
		_, _ = p.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, owner.ID)
	})

	// Concurrent CreateAPIToken calls must strictly honor maxAPITokensPerUser (25).
	var okTokens atomic.Int32
	var wg sync.WaitGroup
	var firstRawToken atomic.Value
	for i := range 32 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, err := svc.CreateAPIToken(ctx, owner.ID, fmt.Sprintf("tok-%d", idx))
			if err == nil {
				okTokens.Add(1)
				firstRawToken.CompareAndSwap(nil, res.RawToken)
			} else if !errors.Is(err, auth.ErrInvalidInput) {
				t.Errorf("unexpected CreateAPIToken error: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if got := okTokens.Load(); got != 25 {
		t.Fatalf("concurrent CreateAPIToken succeeded %d times, want strictly 25", got)
	}

	// Concurrent CreateInvite calls must strictly honor maxActiveInvitesOwner (20).
	var okInvites atomic.Int32
	for range 26 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.CreateInvite(ctx, &owner)
			if err == nil {
				okInvites.Add(1)
			} else if !errors.Is(err, auth.ErrInvalidInput) {
				t.Errorf("unexpected CreateInvite error: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := okInvites.Load(); got != 20 {
		t.Fatalf("concurrent CreateInvite succeeded %d times, want strictly 20", got)
	}

	// Concurrent LinkTelegramByToken with different telegram IDs binds strictly one ID.
	rawTok := firstRawToken.Load().(string)
	baseTG := int64(900000000) + int64(shortid.New(4)[0])
	var linkOK atomic.Int32
	var boundID atomic.Int64
	for i := range 6 {
		wg.Add(1)
		go func(offset int64) {
			defer wg.Done()
			u, err := svc.LinkTelegramByToken(ctx, rawTok, baseTG+offset)
			if err == nil {
				linkOK.Add(1)
				boundID.Store(*u.TelegramUserID)
			} else if !errors.Is(err, auth.ErrTelegramAlreadyUsed) {
				t.Errorf("unexpected LinkTelegramByToken error: %v", err)
			}
		}(int64(i))
	}
	wg.Wait()
	if linkOK.Load() != 1 {
		t.Fatalf("expected strictly 1 concurrent Telegram link to succeed, got %d", linkOK.Load())
	}

	// Re-linking the SAME telegram ID is idempotent (re-fetches fresh user row).
	winnerID := boundID.Load()
	if u, err := svc.LinkTelegramByToken(ctx, rawTok, winnerID); err != nil || u.TelegramUserID == nil || *u.TelegramUserID != winnerID {
		t.Fatalf("idempotent re-link got u=%+v err=%v", u, err)
	}
	// Re-linking a DIFFERENT telegram ID fails with ErrTelegramAlreadyUsed.
	if _, err := svc.LinkTelegramByToken(ctx, rawTok, winnerID+999); !errors.Is(err, auth.ErrTelegramAlreadyUsed) {
		t.Fatalf("different tgID link err = %v, want ErrTelegramAlreadyUsed", err)
	}
}
