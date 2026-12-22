package ai

import (
	"math"
	"sort"

	"github.com/google/uuid"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

const (
	minClusterItems        = 10
	minClusterCoverage     = 0.70
	defaultClusterThresh   = 0.72
	maxAutoClusters        = 5
	minCentroidTriageScore = 0.45
)

// SpaceCentroid holds the averaged embedding vector for a non-inbox writable space.
type SpaceCentroid struct {
	SpaceID   uuid.UUID
	SpaceName string
	ItemCount int32
	Centroid  []float32
}

// CandidateSpace pairs a space with its cosine similarity to an item vector.
type CandidateSpace struct {
	SpaceID    uuid.UUID
	SpaceName  string
	Similarity float64
}

// CosineSimilarity computes the cosine similarity between two equal-length float32 vectors.
func CosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		fa := float64(a[i])
		fb := float64(b[i])
		dot += fa * fb
		normA += fa * fa
		normB += fb * fb
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	sim := dot / (math.Sqrt(normA) * math.Sqrt(normB))
	if math.IsNaN(sim) || math.IsInf(sim, 0) {
		return 0
	}
	return sim
}

// RankCandidateSpaces returns up to topK spaces ordered by cosine similarity descending.
func RankCandidateSpaces(itemVec []float32, centroids []SpaceCentroid, topK int) []CandidateSpace {
	if len(itemVec) == 0 || len(centroids) == 0 || topK <= 0 {
		return nil
	}
	scored := make([]CandidateSpace, 0, len(centroids))
	for _, c := range centroids {
		if len(c.Centroid) != len(itemVec) {
			continue
		}
		scored = append(scored, CandidateSpace{
			SpaceID:    c.SpaceID,
			SpaceName:  c.SpaceName,
			Similarity: CosineSimilarity(itemVec, c.Centroid),
		})
	}
	sort.Slice(scored, func(i, j int) bool {
		if scored[i].Similarity != scored[j].Similarity {
			return scored[i].Similarity > scored[j].Similarity
		}
		if scored[i].SpaceName != scored[j].SpaceName {
			return scored[i].SpaceName < scored[j].SpaceName
		}
		return scored[i].SpaceID.String() < scored[j].SpaceID.String()
	})
	if len(scored) > topK {
		scored = scored[:topK]
	}
	return scored
}

// ClusterByCosine performs deterministic single-pass greedy centroid clustering.
// Returns clusters of embedded items and any remaining unembedded items separately.
func ClusterByCosine(items []db.Item, embeddingModel string, threshold float64, maxClusters int) ([][]db.Item, []db.Item) {
	if maxClusters <= 0 {
		maxClusters = maxAutoClusters
	}
	if threshold <= 0 || threshold > 1 {
		threshold = defaultClusterThresh
	}

	sorted := make([]db.Item, len(items))
	copy(sorted, items)
	sort.Slice(sorted, func(i, j int) bool {
		if !sorted[i].CreatedAt.Equal(sorted[j].CreatedAt) {
			return sorted[i].CreatedAt.Before(sorted[j].CreatedAt)
		}
		return sorted[i].ID.String() < sorted[j].ID.String()
	})

	type cluster struct {
		items    []db.Item
		sum      []float64
		centroid []float32
	}
	var clusters []*cluster
	var unembedded []db.Item

	for _, it := range sorted {
		if !itemHasValidEmbedding(it, embeddingModel) {
			unembedded = append(unembedded, it)
			continue
		}
		vec := it.Embedding.Slice()
		bestIdx := -1
		bestSim := -2.0
		for i, cl := range clusters {
			sim := CosineSimilarity(vec, cl.centroid)
			if sim > bestSim {
				bestSim = sim
				bestIdx = i
			}
		}

		if bestIdx >= 0 && (bestSim >= threshold || len(clusters) >= maxClusters) {
			cl := clusters[bestIdx]
			cl.items = append(cl.items, it)
			n := float32(len(cl.items))
			for d := range vec {
				cl.sum[d] += float64(vec[d])
				cl.centroid[d] = float32(cl.sum[d]) / n
			}
			continue
		}

		sum := make([]float64, len(vec))
		cent := make([]float32, len(vec))
		for d := range vec {
			sum[d] = float64(vec[d])
			cent[d] = vec[d]
		}
		clusters = append(clusters, &cluster{
			items:    []db.Item{it},
			sum:      sum,
			centroid: cent,
		})
	}

	out := make([][]db.Item, len(clusters))
	for i, cl := range clusters {
		out[i] = cl.items
	}
	return out, unembedded
}

func itemHasValidEmbedding(it db.Item, embeddingModel string) bool {
	if it.EmbeddingStatus != "done" || it.Embedding == nil {
		return false
	}
	if len(it.Embedding.Slice()) != EmbeddingDim {
		return false
	}
	if embeddingModel != "" && it.EmbeddingModel != embeddingModel {
		return false
	}
	return true
}
