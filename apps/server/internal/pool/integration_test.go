package pool_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shared-pool/server/internal/ai"
	"github.com/shared-pool/server/internal/db"
	sqlc "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/pool"
	"github.com/shared-pool/server/internal/shortid"
)

type capturePublisher struct {
	mu     sync.Mutex
	events []events.Event
}

func (c *capturePublisher) Publish(_ []uuid.UUID, ev events.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, ev)
}

func openTestPoolService(t *testing.T) (*pgxpool.Pool, *sqlc.Queries, *pool.Service, *capturePublisher) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping pool PostgreSQL integration tests")
	}
	ctx := context.Background()
	p, err := db.ConnectAndMigrate(ctx, dsn)
	if err != nil {
		t.Fatalf("ConnectAndMigrate: %v", err)
	}
	t.Cleanup(p.Close)
	q := sqlc.New(p)
	svc := pool.NewService(p, q, nil, nil, nil)
	pub := &capturePublisher{}
	svc.SetEvents(pub)
	return p, q, svc, pub
}

func mustCreateUser(t *testing.T, ctx context.Context, q *sqlc.Queries, prefix, role string) sqlc.User {
	t.Helper()
	u, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		Email:        fmt.Sprintf("%s-%s@example.test", prefix, shortid.New(6)),
		PasswordHash: "hash",
		DisplayName:  prefix,
		Role:         role,
	})
	if err != nil {
		t.Fatalf("create user %s: %v", prefix, err)
	}
	return u
}

func strPtr(s string) *string { return &s }

func TestPoolGuardsWithoutDeps(t *testing.T) {
	svc := pool.NewService(nil, nil, nil, nil, nil)
	if err := svc.Ping(context.Background()); err != nil {
		t.Fatalf("Ping with nil pool = %v, want nil", err)
	}
	if _, err := svc.IngestURL(context.Background(), pool.IngestURLInput{RawURL: "https://example.com"}); !errors.Is(err, pool.ErrUnavailable) {
		t.Fatalf("IngestURL nil extractor err = %v, want ErrUnavailable", err)
	}
	if _, err := svc.IngestImage(context.Background(), pool.IngestImageInput{}); !errors.Is(err, pool.ErrUnavailable) {
		t.Fatalf("IngestImage nil media err = %v, want ErrUnavailable", err)
	}
}

func TestPoolSpacesItemsCanvasAndAutoOrganizeLivePG(t *testing.T) {
	ctx := context.Background()
	p, q, svc, pub := openTestPoolService(t)

	owner := mustCreateUser(t, ctx, q, "owner", "member")
	editor := mustCreateUser(t, ctx, q, "editor", "member")
	viewer := mustCreateUser(t, ctx, q, "viewer", "member")
	outsider := mustCreateUser(t, ctx, q, "outsider", "member")
	t.Cleanup(func() {
		_, _ = p.Exec(context.Background(), `DELETE FROM users WHERE id = ANY($1)`, []uuid.UUID{owner.ID, editor.ID, viewer.ID, outsider.ID})
	})

	// Create inbox + two spaces.
	inbox, err := q.CreateSpace(ctx, sqlc.CreateSpaceParams{
		ShortID: shortid.New(6), OwnerID: owner.ID, Name: "Inbox", Icon: "inbox", IsInbox: true, Visibility: "private", SortOrder: 0,
	})
	if err != nil {
		t.Fatalf("create inbox: %v", err)
	}
	spA, err := svc.CreateSpace(ctx, pool.CreateSpaceInput{UserID: owner.ID, Name: "Space A", Visibility: "shared"})
	if err != nil {
		t.Fatalf("CreateSpace A: %v", err)
	}
	spB, err := svc.CreateSpace(ctx, pool.CreateSpaceInput{UserID: owner.ID, Name: "Space B", Visibility: "private"})
	if err != nil {
		t.Fatalf("CreateSpace B: %v", err)
	}

	// Grant editor & viewer roles on spA.
	if _, err := p.Exec(ctx, `INSERT INTO space_members (space_id, user_id, role) VALUES ($1, $2, 'editor'), ($1, $3, 'viewer')`, spA.ID, editor.ID, viewer.ID); err != nil {
		t.Fatalf("add space members: %v", err)
	}

	// UpdateSpace: empty name -> ErrInvalidInput, editor -> ErrForbidden, outsider -> ErrNotFound, owner -> ok.
	if _, err := svc.UpdateSpace(ctx, pool.UpdateSpaceInput{UserID: owner.ID, SpaceID: spA.ID, Name: strPtr("   ")}); !errors.Is(err, pool.ErrInvalidInput) {
		t.Fatalf("empty UpdateSpace err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.UpdateSpace(ctx, pool.UpdateSpaceInput{UserID: editor.ID, SpaceID: spA.ID, Name: strPtr("Hacked")}); !errors.Is(err, pool.ErrForbidden) {
		t.Fatalf("editor UpdateSpace err = %v, want ErrForbidden", err)
	}
	if _, err := svc.UpdateSpace(ctx, pool.UpdateSpaceInput{UserID: outsider.ID, SpaceID: spA.ID, Name: strPtr("Hacked")}); !errors.Is(err, pool.ErrNotFound) {
		t.Fatalf("outsider UpdateSpace err = %v, want ErrNotFound", err)
	}
	updatedSp, err := svc.UpdateSpace(ctx, pool.UpdateSpaceInput{UserID: owner.ID, SpaceID: spA.ID, Name: strPtr("  Renamed A  ")})
	if err != nil || updatedSp.Name != "Renamed A" {
		t.Fatalf("owner UpdateSpace got name=%q err=%v", updatedSp.Name, err)
	}

	// DeleteSpace: inbox -> ErrInvalidInput, editor -> ErrForbidden.
	if err := svc.DeleteSpace(ctx, owner.ID, inbox.ID); !errors.Is(err, pool.ErrInvalidInput) {
		t.Fatalf("delete inbox err = %v, want ErrInvalidInput", err)
	}
	if err := svc.DeleteSpace(ctx, editor.ID, spA.ID); !errors.Is(err, pool.ErrForbidden) {
		t.Fatalf("editor DeleteSpace err = %v, want ErrForbidden", err)
	}

	// ResolveWritableSpace / ByRef.
	if ref, err := svc.ResolveWritableSpace(ctx, owner.ID, nil); err != nil || ref.ID != inbox.ID {
		t.Fatalf("ResolveWritableSpace(nil) got %v err=%v, want inbox", ref, err)
	}
	if _, err := svc.ResolveWritableSpace(ctx, viewer.ID, &spA.ID); !errors.Is(err, pool.ErrNotFound) {
		t.Fatalf("viewer ResolveWritableSpace err = %v, want ErrNotFound", err)
	}
	if _, err := svc.ResolveWritableSpaceByRef(ctx, viewer.ID, spA.ShortID); !errors.Is(err, pool.ErrForbidden) {
		t.Fatalf("viewer ResolveWritableSpaceByRef err = %v, want ErrForbidden", err)
	}

	// Seed an item in spA and a section in spA + spB.
	uStr := "https://example.test/design-ref"
	item, err := q.CreateItem(ctx, sqlc.CreateItemParams{
		ShortID: shortid.New(6), SpaceID: spA.ID, CreatedBy: owner.ID, Kind: "web",
		Url: &uStr, CanonicalUrl: &uStr, Domain: "example.test", Title: "Design Ref",
		Tags: []string{"ui"}, CanvasW: 280, EnrichmentStatus: "done", RawMeta: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	secA, err := svc.CreateSection(ctx, pool.CreateSectionInput{UserID: owner.ID, SpaceID: spA.ID, Title: "Hero", X: 10, Y: 20, Width: 100, Height: 100})
	if err != nil || secA.Width != 640 || secA.Height != 420 {
		t.Fatalf("CreateSection defaults got w=%v h=%v err=%v", secA.Width, secA.Height, err)
	}
	secB, err := svc.CreateSection(ctx, pool.CreateSectionInput{UserID: owner.ID, SpaceID: spB.ID, Title: "Other", X: 0, Y: 0, Width: 500, Height: 300})
	if err != nil {
		t.Fatalf("CreateSection B: %v", err)
	}

	// GetItemByRef supports UUID, pool:short_id, short_id for readable members, and canonical URL for creator.
	for _, ref := range []string{item.ID.String(), "pool:" + item.ShortID, item.ShortID} {
		rec, err := svc.GetItemByRef(ctx, viewer.ID, ref)
		if err != nil || rec.Item.ID != item.ID {
			t.Fatalf("GetItemByRef(%q) as viewer got err=%v", ref, err)
		}
	}
	if rec, err := svc.GetItemByRef(ctx, owner.ID, uStr); err != nil || rec.Item.ID != item.ID {
		t.Fatalf("GetItemByRef(%q) as owner got err=%v", uStr, err)
	}
	if _, err := svc.GetItemByRef(ctx, viewer.ID, uStr); !errors.Is(err, pool.ErrNotFound) {
		t.Fatalf("GetItemByRef(%q) as viewer err = %v, want ErrNotFound", uStr, err)
	}

	// BatchUpdateCanvas rejects NaN/Inf and cross-space section ID, succeeds on valid move.
	if _, err := svc.BatchUpdateCanvas(ctx, owner.ID, []pool.CanvasItemMove{{ID: item.ID, CanvasPlaced: true, CanvasX: math.NaN(), CanvasY: 0, CanvasW: 280}}, nil); !errors.Is(err, pool.ErrInvalidInput) {
		t.Fatalf("NaN BatchUpdateCanvas err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.BatchUpdateCanvas(ctx, owner.ID, []pool.CanvasItemMove{{ID: item.ID, SectionID: &secB.ID, CanvasPlaced: true, CanvasX: 10, CanvasY: 10, CanvasW: 280}}, nil); !errors.Is(err, pool.ErrInvalidInput) {
		t.Fatalf("cross-space section BatchUpdateCanvas err = %v, want ErrInvalidInput", err)
	}
	bres, err := svc.BatchUpdateCanvas(ctx, editor.ID, []pool.CanvasItemMove{{ID: item.ID, SectionID: &secA.ID, CanvasPlaced: true, CanvasX: 30, CanvasY: 40, CanvasW: 100}}, nil)
	if err != nil || bres.UpdatedItems != 1 {
		t.Fatalf("valid BatchUpdateCanvas got %+v err=%v", bres, err)
	}

	// viewer can read item in shared spA -> DeleteItemByShortID must return ErrForbidden.
	if _, err := svc.DeleteItemByShortID(ctx, viewer.ID, item.ShortID); !errors.Is(err, pool.ErrForbidden) {
		t.Fatalf("viewer DeleteItemByShortID in shared spA err = %v, want ErrForbidden", err)
	}

	// UpdateItem inside tx: empty title -> ErrInvalidInput; moving to spB resets section & canvas_placed.
	if _, err := svc.UpdateItem(ctx, pool.UpdateItemInput{UserID: owner.ID, ItemID: item.ID, Title: strPtr("  ")}); !errors.Is(err, pool.ErrInvalidInput) {
		t.Fatalf("empty title UpdateItem err = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.UpdateItem(ctx, pool.UpdateItemInput{UserID: editor.ID, ItemID: item.ID, SpaceID: &spB.ID}); !errors.Is(err, pool.ErrNotFound) {
		t.Fatalf("editor move to private spB err = %v, want ErrNotFound", err)
	}
	movedRec, err := svc.UpdateItem(ctx, pool.UpdateItemInput{UserID: owner.ID, ItemID: item.ID, SpaceID: &spB.ID, Title: strPtr("  Moved Title  "), Tags: []string{"#New Tag", "new-tag"}})
	if err != nil {
		t.Fatalf("owner UpdateItem move: %v", err)
	}
	if movedRec.Item.SpaceID != spB.ID || movedRec.Item.CanvasPlaced || movedRec.Item.SectionID.Valid || movedRec.Item.Title != "Moved Title" {
		t.Fatalf("unexpected moved item state: %+v", movedRec.Item)
	}

	// ApplyAutoOrganize rejects cross-space existing section, applies valid plan cleanly.
	if _, err := svc.ApplyAutoOrganize(ctx, owner.ID, spB.ID, ai.AutoOrganizePlan{
		Sections: []ai.ProposedSection{{ExistingID: &secA.ID, Title: "Wrong"}},
	}); !errors.Is(err, pool.ErrInvalidInput) {
		t.Fatalf("ApplyAutoOrganize cross-space section err = %v, want ErrInvalidInput", err)
	}
	orgRes, err := svc.ApplyAutoOrganize(ctx, owner.ID, spB.ID, ai.AutoOrganizePlan{
		Sections:   []ai.ProposedSection{{Title: "Organized", X: 50, Y: 60, Width: 600, Height: 400}},
		Placements: []ai.ProposedItemPlacement{{ItemID: item.ID, SectionTitle: "organized", X: 80, Y: 100, Width: 280}},
	})
	if err != nil || len(orgRes.CreatedSectionIDs) != 1 || orgRes.UpdatedItems != 1 {
		t.Fatalf("ApplyAutoOrganize got %+v err=%v", orgRes, err)
	}

	// After moving to private spB, viewer gets ErrNotFound; owner deletes cleanly.
	if _, err := svc.DeleteItemByShortID(ctx, viewer.ID, item.ShortID); !errors.Is(err, pool.ErrNotFound) {
		t.Fatalf("viewer DeleteItemByShortID in private spB err = %v, want ErrNotFound", err)
	}
	if gotSID, err := svc.DeleteItemByShortID(ctx, owner.ID, "pool:"+item.ShortID); err != nil || gotSID != item.ShortID {
		t.Fatalf("owner DeleteItemByShortID got %q err=%v", gotSID, err)
	}

	// UpdateSection rejects empty title, DeleteSection works.
	if _, err := svc.UpdateSection(ctx, pool.UpdateSectionInput{UserID: owner.ID, SectionID: secA.ID, Title: strPtr("")}); !errors.Is(err, pool.ErrInvalidInput) {
		t.Fatalf("empty UpdateSection err = %v, want ErrInvalidInput", err)
	}
	if err := svc.DeleteSection(ctx, owner.ID, secA.ID); err != nil {
		t.Fatalf("DeleteSection: %v", err)
	}

	// Cascade delete spA and spB.
	if err := svc.DeleteSpace(ctx, owner.ID, spA.ID); err != nil {
		t.Fatalf("DeleteSpace A: %v", err)
	}
	if err := svc.DeleteSpace(ctx, owner.ID, spB.ID); err != nil {
		t.Fatalf("DeleteSpace B: %v", err)
	}

	pub.mu.Lock()
	defer pub.mu.Unlock()
	if len(pub.events) == 0 {
		t.Fatal("expected domain operations to publish SSE events")
	}
}
