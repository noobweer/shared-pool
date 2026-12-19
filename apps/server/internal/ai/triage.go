package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"google.golang.org/genai"
)

type TriageSuggestion struct {
	ItemID          uuid.UUID `json:"item_id"`
	ItemTitle       string    `json:"item_title"`
	TargetSpaceID   uuid.UUID `json:"target_space_id"`
	TargetSpaceName string    `json:"target_space_name"`
	Reason          string    `json:"reason"`
}

func (s *Service) SuggestInboxTriage(ctx context.Context, inboxItems []db.Item, spaces []db.ListWritableSpacesForUserRow) ([]TriageSuggestion, string, error) {
	targets := make([]db.ListWritableSpacesForUserRow, 0, len(spaces))
	spaceByID := make(map[string]db.ListWritableSpacesForUserRow, len(spaces))
	for _, sp := range spaces {
		if sp.IsInbox {
			continue
		}
		targets = append(targets, sp)
		spaceByID[sp.ID.String()] = sp
	}
	if len(inboxItems) == 0 || len(targets) == 0 {
		return []TriageSuggestion{}, "none", nil
	}

	if s.Configured() {
		if suggestions, err := s.triageWithGemini(ctx, inboxItems, targets, spaceByID); err == nil && len(suggestions) > 0 {
			return suggestions, "gemini", nil
		}
	}

	return triageHeuristic(inboxItems, targets), "heuristic", nil
}

func (s *Service) triageWithGemini(
	ctx context.Context,
	inboxItems []db.Item,
	targets []db.ListWritableSpacesForUserRow,
	spaceByID map[string]db.ListWritableSpacesForUserRow,
) ([]TriageSuggestion, error) {
	client, err := s.getClient(ctx)
	if err != nil {
		return nil, err
	}

	var sb strings.Builder
	sb.WriteString("Assign each Inbox item to the single best destination Space. Return a JSON array of objects: {\"item_id\": \"...\", \"target_space_id\": \"...\", \"reason\": \"short 4-8 word reason\"}.\n\nDestination Spaces:\n")
	for _, sp := range targets {
		sb.WriteString(fmt.Sprintf("- id=%s | name=%q\n", sp.ID.String(), sp.Name))
	}
	sb.WriteString("\nInbox Items:\n")
	for _, it := range inboxItems {
		sb.WriteString(fmt.Sprintf("- id=%s | kind=%s | domain=%q | title=%q | tags=%v | note=%q\n",
			it.ID.String(), it.Kind, it.Domain, it.Title, it.Tags, it.UserNote))
	}

	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := client.Models.GenerateContent(callCtx, s.model, []*genai.Content{
		genai.NewContentFromText(sb.String(), genai.RoleUser),
	}, &genai.GenerateContentConfig{
		ResponseMIMEType: "application/json",
		Temperature:      ptrFloat32(0.1),
	})
	if err != nil {
		return nil, err
	}

	var raw []struct {
		ItemID        string `json:"item_id"`
		TargetSpaceID string `json:"target_space_id"`
		Reason        string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(stripJSONFences(resp.Text())), &raw); err != nil {
		return nil, err
	}

	itemByID := make(map[string]db.Item, len(inboxItems))
	for _, it := range inboxItems {
		itemByID[it.ID.String()] = it
	}

	out := make([]TriageSuggestion, 0, len(raw))
	for _, r := range raw {
		it, ok1 := itemByID[r.ItemID]
		sp, ok2 := spaceByID[r.TargetSpaceID]
		if !ok1 || !ok2 {
			continue
		}
		out = append(out, TriageSuggestion{
			ItemID:          it.ID,
			ItemTitle:       it.Title,
			TargetSpaceID:   sp.ID,
			TargetSpaceName: sp.Name,
			Reason:          r.Reason,
		})
	}
	return out, nil
}

func triageHeuristic(inboxItems []db.Item, targets []db.ListWritableSpacesForUserRow) []TriageSuggestion {
	findSpace := func(keywords ...string) db.ListWritableSpacesForUserRow {
		for _, sp := range targets {
			lower := strings.ToLower(sp.Name)
			for _, kw := range keywords {
				if strings.Contains(lower, kw) {
					return sp
				}
			}
		}
		return targets[0]
	}

	out := make([]TriageSuggestion, 0, len(inboxItems))
	for _, it := range inboxItems {
		haystack := strings.ToLower(it.Title + " " + it.UserNote + " " + strings.Join(it.Tags, " ") + " " + it.Domain)
		var sp db.ListWritableSpacesForUserRow
		var reason string
		switch {
		case strings.Contains(haystack, "ios") || strings.Contains(haystack, "mobile") || strings.Contains(haystack, "android") || strings.Contains(haystack, "app"):
			sp = findSpace("mobile", "ios", "app")
			reason = "Matches mobile UI keywords"
		case it.Kind == "pinterest" || it.Kind == "image" || strings.Contains(haystack, "design") || strings.Contains(haystack, "ui") || strings.Contains(haystack, "landing"):
			sp = findSpace("desktop", "design", "ui")
			reason = "Visual design reference"
		default:
			sp = findSpace("ref", "study", "learn", "read")
			reason = "Reference / resource to explore"
		}
		out = append(out, TriageSuggestion{
			ItemID:          it.ID,
			ItemTitle:       it.Title,
			TargetSpaceID:   sp.ID,
			TargetSpaceName: sp.Name,
			Reason:          reason,
		})
	}
	return out
}
