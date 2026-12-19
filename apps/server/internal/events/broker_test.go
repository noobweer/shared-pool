package events

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBrokerPublishesOnlyToTargetUsersAndDeduplicates(t *testing.T) {
	b := NewBroker()
	defer b.Close()

	u1 := uuid.New()
	u2 := uuid.New()

	ch1, unsub1, err := b.Subscribe(u1)
	if err != nil {
		t.Fatalf("subscribe u1: %v", err)
	}
	defer unsub1()

	ch2, unsub2, err := b.Subscribe(u2)
	if err != nil {
		t.Fatalf("subscribe u2: %v", err)
	}
	defer unsub2()

	want := Event{Topic: TopicItemsChanged, SpaceID: "sp-1", ItemID: "it-1"}
	b.Publish([]uuid.UUID{u1, u1}, want)

	select {
	case got := <-ch1:
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for u1 event")
	}

	// Ensure duplicate userID in Publish only delivered once.
	select {
	case extra := <-ch1:
		t.Fatalf("unexpected duplicate event for u1: %+v", extra)
	default:
	}

	// Ensure u2 received nothing.
	select {
	case leaked := <-ch2:
		t.Fatalf("unexpected cross-user event for u2: %+v", leaked)
	default:
	}
}

func TestBrokerNonBlockingOnFullBufferAndConnectionLimit(t *testing.T) {
	b := NewBroker()
	defer b.Close()

	uid := uuid.New()
	unsubs := make([]func(), 0, maxSubscribersPerUser)
	for i := 0; i < maxSubscribersPerUser; i++ {
		_, unsub, err := b.Subscribe(uid)
		if err != nil {
			t.Fatalf("subscribe #%d failed: %v", i, err)
		}
		unsubs = append(unsubs, unsub)
	}

	if _, _, err := b.Subscribe(uid); !errors.Is(err, ErrTooManyConnections) {
		t.Fatalf("expected ErrTooManyConnections, got %v", err)
	}

	// Overfill subscriber buffers concurrently to verify Publish never deadlocks.
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 64; i++ {
				b.Publish([]uuid.UUID{uid}, Event{Topic: TopicItemsChanged})
			}
		}()
	}
	wg.Wait()

	// Unsubscribing frees a slot.
	unsubs[0]()
	unsubs[0]() // idempotent
	_, unsubNew, err := b.Subscribe(uid)
	if err != nil {
		t.Fatalf("expected subscribe after unsubscribe to succeed, got %v", err)
	}
	defer unsubNew()
	for _, fn := range unsubs[1:] {
		fn()
	}
}

func TestBrokerCloseSignalsDoneAndRejectsNewSubscriptions(t *testing.T) {
	b := NewBroker()
	b.Close()
	b.Close() // idempotent

	select {
	case <-b.Done():
	default:
		t.Fatal("expected Done channel to be closed")
	}

	if _, _, err := b.Subscribe(uuid.New()); !errors.Is(err, ErrBrokerClosed) {
		t.Fatalf("expected ErrBrokerClosed, got %v", err)
	}
}

type stubAudienceResolver struct {
	ids []uuid.UUID
	err error
}

func (s stubAudienceResolver) ListSpaceAudience(_ context.Context, _ uuid.UUID) ([]uuid.UUID, error) {
	return s.ids, s.err
}

func TestPublishToSpaceResolvesAudienceAndFallsBack(t *testing.T) {
	b := NewBroker()
	defer b.Close()

	owner := uuid.New()
	member := uuid.New()
	spaceID := uuid.New()

	chOwner, u1, _ := b.Subscribe(owner)
	defer u1()
	chMember, u2, _ := b.Subscribe(member)
	defer u2()

	PublishToSpace(context.Background(), stubAudienceResolver{ids: []uuid.UUID{owner, member}}, b, spaceID, owner, Event{
		Topic: TopicItemsChanged,
	})

	for name, ch := range map[string]<-chan Event{"owner": chOwner, "member": chMember} {
		select {
		case ev := <-ch:
			if ev.SpaceID != spaceID.String() {
				t.Fatalf("%s got space_id=%q, want %q", name, ev.SpaceID, spaceID.String())
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for %s event", name)
		}
	}

	// Fallback when space is already deleted (empty audience).
	PublishToSpace(context.Background(), stubAudienceResolver{ids: nil}, b, spaceID, owner, Event{
		Topic: TopicSpacesChanged,
	})
	select {
	case ev := <-chOwner:
		if ev.Topic != TopicSpacesChanged {
			t.Fatalf("got topic %q, want %q", ev.Topic, TopicSpacesChanged)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for fallback owner event")
	}
}
