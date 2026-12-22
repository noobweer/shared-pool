package pool

import (
	"context"

	"github.com/google/uuid"
)

const (
	// NearDuplicateImageThreshold is the cosine similarity cutoff for soft duplicate image hints.
	NearDuplicateImageThreshold = 0.94
	// NearDuplicateLinkThreshold is the cosine similarity cutoff for soft duplicate link/text hints.
	NearDuplicateLinkThreshold = 0.96
)

// NearDuplicateThreshold returns the soft cosine similarity cutoff for the given item kind.
func NearDuplicateThreshold(kind string) float64 {
	if kind == "image" {
		return NearDuplicateImageThreshold
	}
	return NearDuplicateLinkThreshold
}

// FindNearDuplicates returns items created by the same user in readable spaces
// whose embedding similarity meets or exceeds the soft threshold for kind.
func (s *Service) FindNearDuplicates(ctx context.Context, userID, itemID uuid.UUID, kind string, limit int32) ([]SimilarItem, error) {
	if limit <= 0 {
		limit = 5
	}
	threshold := NearDuplicateThreshold(kind)
	// Over-fetch slightly before filtering to same CreatedBy so shared collaborators'
	// items do not crowd out the user's own near-duplicates.
	candidates, err := s.FindSimilarItems(ctx, userID, itemID, min(limit*3, maxSimilarLimit), threshold)
	if err != nil {
		return nil, err
	}
	out := make([]SimilarItem, 0, min(len(candidates), int(limit)))
	for _, c := range candidates {
		if c.Item.CreatedBy != userID {
			continue
		}
		out = append(out, c)
		if int32(len(out)) >= limit {
			break
		}
	}
	return out, nil
}
