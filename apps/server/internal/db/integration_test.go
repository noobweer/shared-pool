package db_test

import (
	"context"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shared-pool/server/internal/db"
	sqlc "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/pool"
	"github.com/shared-pool/server/internal/shortid"
)

func openTestPool(t *testing.T) (*pgxpool.Pool, *sqlc.Queries) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping PostgreSQL integration test")
	}
	ctx := context.Background()
	p, err := db.ConnectAndMigrate(ctx, dsn)
	if err != nil {
		t.Fatalf("ConnectAndMigrate failed: %v", err)
	}
	t.Cleanup(p.Close)
	return p, sqlc.New(p)
}

func TestMigrationsAndSQLOptimizationsLivePG(t *testing.T) {
	ctx := context.Background()
	p, q := openTestPool(t)

	// Create owner and viewer users with unique emails.
	ownerEmail := fmt.Sprintf("owner-%s@example.test", shortid.New(6))
	owner, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		Email:        ownerEmail,
		PasswordHash: "hash",
		DisplayName:  "Owner",
		Role:         "owner",
	})
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	viewer, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		Email:        fmt.Sprintf("viewer-%s@example.test", shortid.New(6)),
		PasswordHash: "hash",
		DisplayName:  "Viewer",
		Role:         "member",
	})
	if err != nil {
		t.Fatalf("create viewer: %v", err)
	}

	// Case-insensitive unique email index must reject duplicate casing.
	if _, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		Email:        strings.ToUpper(ownerEmail),
		PasswordHash: "hash",
		DisplayName:  "Dup",
		Role:         "member",
	}); err == nil {
		t.Fatal("expected unique violation for duplicate case-insensitive email")
	}

	// Create Inbox + Target space.
	inbox, err := q.CreateSpace(ctx, sqlc.CreateSpaceParams{
		ShortID:    shortid.New(6),
		OwnerID:    owner.ID,
		Name:       "Inbox",
		Icon:       "inbox",
		IsInbox:    true,
		Visibility: "private",
		SortOrder:  0,
	})
	if err != nil {
		t.Fatalf("create inbox: %v", err)
	}
	target, err := q.CreateSpace(ctx, sqlc.CreateSpaceParams{
		ShortID:    shortid.New(6),
		OwnerID:    owner.ID,
		Name:       "Design",
		Icon:       "layers",
		IsInbox:    false,
		Visibility: "private",
		SortOrder:  1,
	})
	if err != nil {
		t.Fatalf("create target: %v", err)
	}

	// Partial unique index must block a second inbox for the same owner.
	if _, err := q.CreateSpace(ctx, sqlc.CreateSpaceParams{
		ShortID:    shortid.New(6),
		OwnerID:    owner.ID,
		Name:       "Second Inbox",
		Icon:       "inbox",
		IsInbox:    true,
		Visibility: "private",
		SortOrder:  2,
	}); err == nil {
		t.Fatal("expected unique violation for second inbox space")
	}

	// Create section in target and item in inbox with 18 user tags (all starting with 'z').
	sec, err := q.CreateSection(ctx, sqlc.CreateSectionParams{
		ShortID: shortid.New(6),
		SpaceID: target.ID,
		Title:   "Hero",
		X:       0,
		Y:       0,
		Width:   400,
		Height:  300,
		Color:   "#fff",
		ZIndex:  0,
	})
	if err != nil {
		t.Fatalf("create section: %v", err)
	}

	userTags := make([]string, 18)
	for i := range userTags {
		userTags[i] = fmt.Sprintf("zzz-user-%02d", i)
	}
	item, err := q.CreateItem(ctx, sqlc.CreateItemParams{
		SpaceID:          inbox.ID,
		CreatedBy:        owner.ID,
		ShortID:          shortid.New(6),
		Kind:             "web",
		Domain:           "example.com",
		Title:            "100% Real Discount_Deal",
		UserNote:         "note",
		Tags:             userTags,
		CanvasPlaced:     true,
		CanvasX:          10,
		CanvasY:          20,
		CanvasW:          280,
		EnrichmentStatus: "pending",
		RawMeta:          []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	// UpdateSpace must return real item_count=1 and unplaced_count=0.
	newName := "Inbox Updated"
	updSp, err := q.UpdateSpace(ctx, sqlc.UpdateSpaceParams{
		ID:      inbox.ID,
		OwnerID: owner.ID,
		Name:    &newName,
	})
	if err != nil {
		t.Fatalf("UpdateSpace failed: %v", err)
	}
	if updSp.ItemCount != 1 || updSp.UnplacedCount != 0 {
		t.Fatalf("UpdateSpace counts = (%d, %d), want (1, 0)", updSp.ItemCount, updSp.UnplacedCount)
	}

	// MergeItemEnrichment must keep ALL 18 user tags and only fill remaining 2 slots with AI tags.
	aiTags := []string{"aaa-ai-0", "aaa-ai-1", "aaa-ai-2", "aaa-ai-3", "aaa-ai-4"}
	if err := q.MergeItemEnrichment(ctx, sqlc.MergeItemEnrichmentParams{
		ID:               item.ID,
		Title:            "",
		AiSummary:        "summary",
		UserNoteEn:       "note en",
		Tags:             aiTags,
		EnrichmentStatus: "done",
	}); err != nil {
		t.Fatalf("MergeItemEnrichment failed: %v", err)
	}
	gotItem, err := q.GetItemByIDForUser(ctx, sqlc.GetItemByIDForUserParams{ID: item.ID, UserID: owner.ID})
	if err != nil {
		t.Fatalf("GetItemByIDForUser failed: %v", err)
	}
	if len(gotItem.Item.Tags) != 20 {
		t.Fatalf("len(tags) = %d, want 20", len(gotItem.Item.Tags))
	}
	for _, ut := range userTags {
		found := false
		for _, gt := range gotItem.Item.Tags {
			if gt == ut {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("user tag %q was dropped by MergeItemEnrichment! got=%v", ut, gotItem.Item.Tags)
		}
	}

	// ILIKE escaping: query "%" matches literal "%" in "100% Real Discount_Deal", while "%%" and "__" must NOT match as wildcards.
	qMatch := "%"
	rows, err := q.ListItems(ctx, sqlc.ListItemsParams{
		UserID:      owner.ID,
		SpaceID:     uuid.NullUUID{UUID: inbox.ID, Valid: true},
		Query:       &qMatch,
		LimitCount:  20,
		OffsetCount: 0,
	})
	if err != nil || len(rows) != 1 {
		t.Fatalf("ILIKE '%%' got %d rows (err=%v), want 1", len(rows), err)
	}
	for _, wild := range []string{"%%", "__", "%_"} {
		w := wild
		rows, err = q.ListItems(ctx, sqlc.ListItemsParams{
			UserID:      owner.ID,
			SpaceID:     uuid.NullUUID{UUID: inbox.ID, Valid: true},
			Query:       &w,
			LimitCount:  20,
			OffsetCount: 0,
		})
		if err != nil || len(rows) != 0 {
			t.Fatalf("ILIKE %q wildcard leaked! got %d rows (err=%v), want 0", wild, len(rows), err)
		}
	}

	// MoveItemToSpaceForUser must reject moving item into its OWN space (leaving canvas_placed=true).
	if _, err := q.MoveItemToSpaceForUser(ctx, sqlc.MoveItemToSpaceForUserParams{
		ID:            item.ID,
		TargetSpaceID: inbox.ID,
		UserID:        owner.ID,
	}); err == nil {
		t.Fatal("expected same-space MoveItemToSpaceForUser to return no rows")
	}

	// MoveItemToSpaceForUser must reject unauthorized viewer.
	if _, err := q.MoveItemToSpaceForUser(ctx, sqlc.MoveItemToSpaceForUserParams{
		ID:            item.ID,
		TargetSpaceID: target.ID,
		UserID:        viewer.ID,
	}); err == nil {
		t.Fatal("expected viewer MoveItemToSpaceForUser to be rejected")
	}

	// Moving inbox -> target succeeds and resets canvas_placed=false.
	moved, err := q.MoveItemToSpaceForUser(ctx, sqlc.MoveItemToSpaceForUserParams{
		ID:            item.ID,
		TargetSpaceID: target.ID,
		UserID:        owner.ID,
	})
	if err != nil || moved.OldSpaceID != inbox.ID || moved.NewSpaceID != target.ID {
		t.Fatalf("MoveItemToSpaceForUser = %+v, err=%v", moved, err)
	}

	// UpdateItemCanvasPlacementForUser accepts same-space section, rejects cross-space section.
	if _, err := q.UpdateItemCanvasPlacementForUser(ctx, sqlc.UpdateItemCanvasPlacementForUserParams{
		ID:           item.ID,
		UserID:       owner.ID,
		SectionID:    uuid.NullUUID{UUID: sec.ID, Valid: true},
		CanvasPlaced: true,
		CanvasX:      42,
		CanvasY:      84,
		CanvasW:      280,
	}); err != nil {
		t.Fatalf("UpdateItemCanvasPlacementForUser valid section failed: %v", err)
	}
	otherSec, _ := q.CreateSection(ctx, sqlc.CreateSectionParams{
		ShortID: shortid.New(6), SpaceID: inbox.ID, Title: "Other", Width: 300, Height: 200, Color: "#000",
	})
	if _, err := q.UpdateItemCanvasPlacementForUser(ctx, sqlc.UpdateItemCanvasPlacementForUserParams{
		ID:           item.ID,
		UserID:       owner.ID,
		SectionID:    uuid.NullUUID{UUID: otherSec.ID, Valid: true},
		CanvasPlaced: true,
		CanvasX:      0,
		CanvasY:      0,
		CanvasW:      280,
	}); err == nil {
		t.Fatal("expected cross-space section placement to be rejected")
	}

	// Pool service integration checks on the live PG pool.
	svc := pool.NewService(p, q, nil, nil, nil)
	if _, err := svc.IngestURL(ctx, pool.IngestURLInput{UserID: owner.ID, SpaceID: inbox.ID, RawURL: "https://example.com"}); err == nil {
		t.Fatal("expected ErrUnavailable when Extractor is nil")
	}
	blankTitle := "   "
	if _, err := svc.UpdateItem(ctx, pool.UpdateItemInput{UserID: owner.ID, ItemID: item.ID, Title: &blankTitle}); err == nil {
		t.Fatal("expected UpdateItem to reject blank title")
	}
	if _, err := svc.BatchUpdateCanvas(ctx, owner.ID, []pool.CanvasItemMove{{ID: item.ID, CanvasPlaced: true, CanvasX: math.Inf(1)}}, nil); err == nil {
		t.Fatal("expected BatchUpdateCanvas to reject +Inf coordinate")
	}
	if err := svc.DeleteSpace(ctx, owner.ID, inbox.ID); err == nil {
		t.Fatal("expected DeleteSpace to refuse deleting Inbox")
	}
	if err := svc.DeleteSpace(ctx, viewer.ID, target.ID); err == nil {
		t.Fatal("expected DeleteSpace to refuse viewer")
	}
	if err := svc.DeleteSpace(ctx, owner.ID, target.ID); err != nil {
		t.Fatalf("owner DeleteSpace(target) failed: %v", err)
	}
}
