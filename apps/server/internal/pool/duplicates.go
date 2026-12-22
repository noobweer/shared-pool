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
// Filtering by created_by happens in SQL before LIMIT so shared collaborators cannot crowd out results.
func (s *Service) FindNearDuplicates(ctx context.Context, userID, itemID uuid.UUID, kind string, limit int32) ([]SimilarItem, error) {
	if limit <= 0 {
		limit = 5
	}
	return s.findSimilarItemsFiltered(ctx, userID, itemID, &userID, limit, NearDuplicateThreshold(kind))
}
