package events

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

type Topic string

const (
	TopicItemsChanged    Topic = "items.changed"
	TopicSpacesChanged   Topic = "spaces.changed"
	TopicSectionsChanged Topic = "sections.changed"
)

const (
	defaultSubscriberBuffer = 16
	maxSubscribersPerUser   = 10
	maxGlobalSubscribers    = 500
)

var (
	ErrBrokerClosed       = errors.New("event broker closed")
	ErrTooManyConnections = errors.New("too many active event streams")
)

type Event struct {
	Topic   Topic  `json:"topic"`
	SpaceID string `json:"space_id,omitempty"`
	ItemID  string `json:"item_id,omitempty"`
}

// Publisher broadcasts lightweight invalidation signals to target user IDs.
// Backed by an in-memory Broker for single-instance deployments; swap for
// PostgreSQL LISTEN/NOTIFY or Redis Pub/Sub if running multiple replicas.
type Publisher interface {
	Publish(userIDs []uuid.UUID, ev Event)
}

// SpaceAudienceResolver resolves all user IDs (owner + members) with read access to a space.
type SpaceAudienceResolver interface {
	ListSpaceAudience(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error)
}

// PublishToSpace notifies all users who can view spaceID, falling back to fallbackUserID
// if the space was just deleted or audience lookup fails.
func PublishToSpace(
	ctx context.Context,
	resolver SpaceAudienceResolver,
	pub Publisher,
	spaceID uuid.UUID,
	fallbackUserID uuid.UUID,
	ev Event,
) {
	if pub == nil {
		return
	}
	if ev.SpaceID == "" && spaceID != uuid.Nil {
		ev.SpaceID = spaceID.String()
	}

	var recipients []uuid.UUID
	if resolver != nil && spaceID != uuid.Nil {
		lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		ids, err := resolver.ListSpaceAudience(lookupCtx, spaceID)
		if err != nil {
			slog.Warn("space audience lookup failed", "space_id", spaceID, "err", err)
		} else if len(ids) > 0 {
			recipients = ids
		}
	}
	if len(recipients) == 0 && fallbackUserID != uuid.Nil {
		recipients = []uuid.UUID{fallbackUserID}
	}
	if len(recipients) > 0 {
		pub.Publish(recipients, ev)
	}
}

type subscriber struct {
	ch        chan Event
	done      chan struct{}
	closeOnce sync.Once
	credHash  string
}

func (s *subscriber) cancel() {
	s.closeOnce.Do(func() {
		close(s.done)
	})
}

// Subscription represents one active SSE stream subscription.
type Subscription struct {
	Events      <-chan Event
	Done        <-chan struct{}
	Unsubscribe func()
}

type Broker struct {
	mu        sync.RWMutex
	subs      map[uuid.UUID]map[*subscriber]struct{}
	total     int
	done      chan struct{}
	closeOnce sync.Once
	closed    bool
}

func NewBroker() *Broker {
	return &Broker{
		subs: make(map[uuid.UUID]map[*subscriber]struct{}),
		done: make(chan struct{}),
	}
}

func (b *Broker) Done() <-chan struct{} {
	return b.done
}

func (b *Broker) Close() {
	b.closeOnce.Do(func() {
		b.mu.Lock()
		b.closed = true
		for _, set := range b.subs {
			for sub := range set {
				sub.cancel()
			}
		}
		clear(b.subs)
		b.total = 0
		b.mu.Unlock()
		close(b.done)
	})
}

// Subscribe registers a new subscriber for userID, optionally tagged with credHash
// (session or API token hash) so revoking that credential immediately closes its streams.
func (b *Broker) Subscribe(userID uuid.UUID, credHash string) (*Subscription, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return nil, ErrBrokerClosed
	}

	set := b.subs[userID]
	if len(set) >= maxSubscribersPerUser || b.total >= maxGlobalSubscribers {
		return nil, ErrTooManyConnections
	}
	if set == nil {
		set = make(map[*subscriber]struct{})
		b.subs[userID] = set
	}

	sub := &subscriber{
		ch:       make(chan Event, defaultSubscriberBuffer),
		done:     make(chan struct{}),
		credHash: credHash,
	}
	set[sub] = struct{}{}
	b.total++

	var unsubOnce sync.Once
	unsub := func() {
		unsubOnce.Do(func() {
			sub.cancel()
			b.mu.Lock()
			defer b.mu.Unlock()
			if cur, ok := b.subs[userID]; ok {
				if _, exists := cur[sub]; exists {
					delete(cur, sub)
					b.total--
				}
				if len(cur) == 0 {
					delete(b.subs, userID)
				}
			}
		})
	}
	return &Subscription{
		Events:      sub.ch,
		Done:        sub.done,
		Unsubscribe: unsub,
	}, nil
}

// DisconnectCredential immediately closes all open streams authenticated with credHash.
func (b *Broker) DisconnectCredential(userID uuid.UUID, credHash string) {
	if credHash == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	if userID != uuid.Nil {
		b.disconnectFromSetLocked(userID, credHash)
		return
	}
	for uid := range b.subs {
		b.disconnectFromSetLocked(uid, credHash)
	}
}

func (b *Broker) disconnectFromSetLocked(uid uuid.UUID, credHash string) {
	set := b.subs[uid]
	for sub := range set {
		if sub.credHash == credHash {
			sub.cancel()
			delete(set, sub)
			b.total--
		}
	}
	if len(set) == 0 {
		delete(b.subs, uid)
	}
}

// DisconnectUser immediately closes all active streams for userID.
func (b *Broker) DisconnectUser(userID uuid.UUID) {
	if userID == uuid.Nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	set := b.subs[userID]
	for sub := range set {
		sub.cancel()
		b.total--
	}
	delete(b.subs, userID)
}

func (b *Broker) Publish(userIDs []uuid.UUID, ev Event) {
	if len(userIDs) == 0 {
		return
	}

	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return
	}

	seen := make(map[uuid.UUID]struct{}, len(userIDs))
	for _, uid := range userIDs {
		if uid == uuid.Nil {
			continue
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}

		for sub := range b.subs[uid] {
			select {
			case sub.ch <- ev:
			default:
				// Drop if subscriber buffer is full so slow tabs never stall writes.
			}
		}
	}
}
