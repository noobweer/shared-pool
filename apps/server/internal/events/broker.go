package events

import (
	"context"
	"errors"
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
		if ids, err := resolver.ListSpaceAudience(lookupCtx, spaceID); err == nil && len(ids) > 0 {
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

type Broker struct {
	mu        sync.RWMutex
	subs      map[uuid.UUID]map[chan Event]struct{}
	done      chan struct{}
	closeOnce sync.Once
	closed    bool
}

func NewBroker() *Broker {
	return &Broker{
		subs: make(map[uuid.UUID]map[chan Event]struct{}),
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
		clear(b.subs)
		b.mu.Unlock()
		close(b.done)
	})
}

func (b *Broker) Subscribe(userID uuid.UUID) (<-chan Event, func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return nil, nil, ErrBrokerClosed
	}

	set := b.subs[userID]
	if len(set) >= maxSubscribersPerUser {
		return nil, nil, ErrTooManyConnections
	}
	if set == nil {
		set = make(map[chan Event]struct{})
		b.subs[userID] = set
	}

	ch := make(chan Event, defaultSubscriberBuffer)
	set[ch] = struct{}{}

	var unsubOnce sync.Once
	unsub := func() {
		unsubOnce.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			if cur, ok := b.subs[userID]; ok {
				delete(cur, ch)
				if len(cur) == 0 {
					delete(b.subs, userID)
				}
			}
		})
	}
	return ch, unsub, nil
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

		for ch := range b.subs[uid] {
			select {
			case ch <- ev:
			default:
				// Drop if subscriber buffer is full so slow tabs never stall writes.
			}
		}
	}
}
