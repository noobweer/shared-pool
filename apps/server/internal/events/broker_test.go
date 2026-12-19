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

	sub1, err := b.Subscribe(u1, "sess-1")
	if err != nil {
		t.Fatalf("subscribe u1: %v", err)
	}
	defer sub1.Unsubscribe()

	sub2, err := b.Subscribe(u2, "sess-2")
	if err != nil {
		t.Fatalf("subscribe u2: %v", err)
	}
	defer sub2.Unsubscribe()

	want := Event{Topic: TopicItemsChanged, SpaceID: "sp-1", ItemID: "it-1"}
	b.Publish([]uuid.UUID{u1, u1}, want)

	select {
	case got := <-sub1.Events:
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for u1 event")
	}

	select {
	case extra := <-sub1.Events:
		t.Fatalf("unexpected duplicate event for u1: %+v", extra)
	default:
	}

	select {
	case leaked := <-sub2.Events:
		t.Fatalf("unexpected cross-user event for u2: %+v", leaked)
	default:
	}
}

func TestBrokerNonBlockingOnFullBufferAndConnectionLimit(t *testing.T) {
	b := NewBroker()
	defer b.Close()

	uid := uuid.New()
	subs := make([]*Subscription, 0, maxSubscribersPerUser)
	for i := 0; i < maxSubscribersPerUser; i++ {
		sub, err := b.Subscribe(uid, "sess-a")
		if err != nil {
			t.Fatalf("subscribe #%d failed: %v", i, err)
		}
		subs = append(subs, sub)
	}

	if _, err := b.Subscribe(uid, "sess-a"); !errors.Is(err, ErrTooManyConnections) {
		t.Fatalf("expected ErrTooManyConnections, got %v", err)
	}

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

	subs[0].Unsubscribe()
	subs[0].Unsubscribe() // idempotent
	subNew, err := b.Subscribe(uid, "sess-a")
	if err != nil {
		t.Fatalf("expected subscribe after unsubscribe to succeed, got %v", err)
	}
	defer subNew.Unsubscribe()
	for _, s := range subs[1:] {
		s.Unsubscribe()
	}
}

func TestBrokerDisconnectCredentialClosesOnlyMatchingStreams(t *testing.T) {
	b := NewBroker()
	defer b.Close()

	uid := uuid.New()
	subA, err := b.Subscribe(uid, "hash-a")
	if err != nil {
		t.Fatalf("subscribe A: %v", err)
	}
	defer subA.Unsubscribe()

	subB, err := b.Subscribe(uid, "hash-b")
	if err != nil {
		t.Fatalf("subscribe B: %v", err)
	}
	defer subB.Unsubscribe()

	b.DisconnectCredential(uid, "hash-a")

	select {
	case <-subA.Done:
	default:
		t.Fatal("expected subA.Done to be closed")
	}

	select {
	case <-subB.Done:
		t.Fatal("expected subB to stay open when only hash-a was revoked")
	default:
	}

	b.DisconnectUser(uid)
	select {
	case <-subB.Done:
	default:
		t.Fatal("expected subB.Done to be closed after DisconnectUser")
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

	if _, err := b.Subscribe(uuid.New(), ""); !errors.Is(err, ErrBrokerClosed) {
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

	subOwner, _ := b.Subscribe(owner, "")
	defer subOwner.Unsubscribe()
	subMember, _ := b.Subscribe(member, "")
	defer subMember.Unsubscribe()

	PublishToSpace(context.Background(), stubAudienceResolver{ids: []uuid.UUID{owner, member}}, b, spaceID, owner, Event{
		Topic: TopicItemsChanged,
	})

	for name, ch := range map[string]<-chan Event{"owner": subOwner.Events, "member": subMember.Events} {
		select {
		case ev := <-ch:
			if ev.SpaceID != spaceID.String() {
				t.Fatalf("%s got space_id=%q, want %q", name, ev.SpaceID, spaceID.String())
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for %s event", name)
		}
	}

	PublishToSpace(context.Background(), stubAudienceResolver{ids: nil}, b, spaceID, owner, Event{
		Topic: TopicSpacesChanged,
	})
	select {
	case ev := <-subOwner.Events:
		if ev.Topic != TopicSpacesChanged {
			t.Fatalf("got topic %q, want %q", ev.Topic, TopicSpacesChanged)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for fallback owner event")
	}
}
