package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

func TestParseCommand(t *testing.T) {
	tests := []struct {
		in      string
		wantCmd string
		wantArg int
	}{
		{"/start", "/start", 0},
		{"/help@SharedPoolBot", "/help", 0},
		{"/recent", "/recent", 0},
		{"/link sp_live_abc123", "/link", 1},
		{"/links https://example.com", "/links", 1},
		{"hello /link", "", 0},
	}
	for _, tc := range tests {
		cmd, args := parseCommand(tc.in)
		if cmd != tc.wantCmd || len(args) != tc.wantArg {
			t.Errorf("parseCommand(%q) = (%q, %v), want (%q, len=%d)", tc.in, cmd, args, tc.wantCmd, tc.wantArg)
		}
	}
}

func TestExtractMessageURL(t *testing.T) {
	// 1. Forwarded channel post with hidden text_link hyperlink
	msgForwarded := &tgMessage{
		Text: "Крутая дизайн-система от Pond",
		Entities: []tgEntity{
			{Type: "text_link", Offset: 0, Length: 6, URL: "https://pond.raphaelsalaja.com/"},
		},
	}
	if got := extractMessageURL(msgForwarded, msgForwarded.Text); got != "https://pond.raphaelsalaja.com/" {
		t.Fatalf("forwarded text_link = %q, want https://pond.raphaelsalaja.com/", got)
	}

	// 2. UTF-16 entity offset after surrogate-pair emoji (🔥 is 2 UTF-16 code units!)
	msgEmoji := &tgMessage{
		Text: "🔥 Check https://freym.design/install now",
		Entities: []tgEntity{
			{Type: "url", Offset: 9, Length: 28},
		},
	}
	if got := extractMessageURL(msgEmoji, msgEmoji.Text); got != "https://freym.design/install" {
		t.Fatalf("utf16 url entity = %q, want https://freym.design/install", got)
	}

	// 3. Regex fallback trimming unmatched trailing punctuation while keeping balanced Wikipedia parens
	if got := extractMessageURL(nil, "Look at (https://linear.app/features)."); got != "https://linear.app/features" {
		t.Fatalf("trailing punct = %q", got)
	}
	if got := extractMessageURL(nil, "Read https://en.wikipedia.org/wiki/Go_(programming_language)."); got != "https://en.wikipedia.org/wiki/Go_(programming_language)" {
		t.Fatalf("balanced parens = %q", got)
	}
}

func TestParseMetadataUnicodeAndSpaces(t *testing.T) {
	tags, cands, rawNote := parseMetadata(`Крутой реф #дизайн #UI_Kit @"Desktop Design" от @channel_author`)
	if !slices.Equal(tags, []string{"дизайн", "ui_kit"}) {
		t.Fatalf("tags = %v, want [дизайн ui_kit]", tags)
	}
	if len(cands) < 2 || cands[0].value != "Desktop Design" || cands[0].rawToken != `@"Desktop Design"` {
		t.Fatalf("space candidates = %+v", cands)
	}
	finalNote := stripMatchedSpaceToken(rawNote, cands[0].rawToken)
	if finalNote != "Крутой реф от @channel_author" {
		t.Fatalf("finalNote = %q, want %q", finalNote, "Крутой реф от @channel_author")
	}
	if normalizeSpaceHint("desktop-design") != normalizeSpaceHint("Desktop Design") {
		t.Fatalf("slug normalization mismatch")
	}
}

func TestSanitizeErr(t *testing.T) {
	b := New("123456:SECRET_TOKEN", nil, nil, nil, nil)
	got := b.sanitizeErr(errors.New("Get https://api.telegram.org/bot123456:SECRET_TOKEN/getUpdates: dial tcp timeout"))
	if strings.Contains(got, "SECRET_TOKEN") {
		t.Fatalf("token leaked in sanitized error: %s", got)
	}
}

func TestFormatSavedCardAndKeyboard(t *testing.T) {
	card := formatSavedCard("Saved to", "Desktop <Design>", "monitor", false, "abc123", "Title <script>", "example.com", "Note & more", []string{"ui", "tokens"})
	if strings.Contains(card, "<script>") || strings.Contains(card, "<Design>") {
		t.Fatalf("HTML not escaped properly: %s", card)
	}
	if !strings.Contains(card, "<code>pool:abc123</code>") {
		t.Fatalf("expected tap-to-copy code block: %s", card)
	}

	id1 := uuid.New()
	id2 := uuid.New()
	spaces := []db.ListWritableSpacesForUserRow{
		{ID: id1, ShortID: "sp1", Name: "Inbox", IsInbox: true},
		{ID: id2, ShortID: "sp2", Name: "Desktop Design", Icon: "monitor"},
	}

	// Localhost public URL must NOT emit an invalid inline URL button
	bLocal := New("tok", nil, nil, nil, nil)
	bLocal.SetPublicBaseURL("http://localhost:5173")
	kbLocal := buildItemKeyboard("abc123", id1, spaces, bLocal.itemWebURL("abc123"))
	if len(kbLocal.InlineKeyboard) != 2 {
		t.Fatalf("expected 2 keyboard rows, got %d", len(kbLocal.InlineKeyboard))
	}
	if !strings.HasPrefix(kbLocal.InlineKeyboard[0][0].Text, "✓ ") {
		t.Fatalf("active space button should have checkmark, got %q", kbLocal.InlineKeyboard[0][0].Text)
	}
	if len(kbLocal.InlineKeyboard[1]) != 1 || kbLocal.InlineKeyboard[1][0].CallbackData != "del:abc123" {
		t.Fatalf("expected only Delete button on localhost, got %+v", kbLocal.InlineKeyboard[1])
	}

	// HTTPS public URL includes "Open in Pool" button alongside Delete
	bProd := New("tok", nil, nil, nil, nil)
	bProd.SetPublicBaseURL("https://pool.example.com/")
	kbProd := buildItemKeyboard("abc123", id1, spaces, bProd.itemWebURL("abc123"))
	if len(kbProd.InlineKeyboard[1]) != 2 || kbProd.InlineKeyboard[1][0].URL != "https://pool.example.com/?item=abc123" {
		t.Fatalf("expected HTTPS Open button + Delete, got %+v", kbProd.InlineKeyboard[1])
	}
}

func TestUserRateLimiterMultiUserIsolation(t *testing.T) {
	lim := newUserRateLimiter(2, 60_000_000_000)
	if !lim.Allow(1001) || !lim.Allow(1001) {
		t.Fatalf("user 1001 should be allowed twice")
	}
	if lim.Allow(1001) {
		t.Fatalf("user 1001 should be throttled on 3rd call")
	}
	// Another user (e.g. among 20 concurrent users) must remain completely unaffected!
	if !lim.Allow(1002) {
		t.Fatalf("user 1002 should NOT be throttled by user 1001")
	}
}

func TestMockTelegramAPIAndSafety(t *testing.T) {
	var mu sync.Mutex
	var sent []map[string]any
	var deletedMsgIDs []float64
	var registeredCmdCount int
	var menuButtonSet bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			sent = append(sent, body)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
		case strings.HasSuffix(r.URL.Path, "/deleteMessage"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			if id, ok := body["message_id"].(float64); ok {
				deletedMsgIDs = append(deletedMsgIDs, id)
			}
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case strings.HasSuffix(r.URL.Path, "/setMyCommands"):
			var body struct {
				Commands []tgBotCommand `json:"commands"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			registeredCmdCount = len(body.Commands)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case strings.HasSuffix(r.URL.Path, "/setChatMenuButton"):
			mu.Lock()
			menuButtonSet = true
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case strings.HasSuffix(r.URL.Path, "/answerCallbackQuery"):
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":          false,
				"error_code":  429,
				"description": "Too Many Requests",
				"parameters":  map[string]any{"retry_after": 7},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	b := New("test-token", nil, nil, nil, nil)
	b.apiBase = srv.URL

	// 1. Verify startup command menu registration
	b.registerCommands(context.Background())
	mu.Lock()
	if registeredCmdCount < 4 || !menuButtonSet {
		t.Fatalf("expected >=4 registered commands and menu button, got cmds=%d menu=%v", registeredCmdCount, menuButtonSet)
	}
	mu.Unlock()

	// 2. Verify getUpdates parses retry_after cleanly
	_, retryAfter, err := b.getUpdates(context.Background(), 0)
	if err == nil || retryAfter != 7 {
		t.Fatalf("expected error with retry_after=7, got err=%v retryAfter=%d", err, retryAfter)
	}

	// 3. Group chat messages must be strictly ignored (zero replies)
	b.safeHandleMessage(context.Background(), &tgMessage{
		MessageID: 10,
		From:      &tgUser{ID: 42},
		Chat:      tgChat{ID: -100123, Type: "supergroup"},
		Text:      "/help",
	})
	mu.Lock()
	if len(sent) != 0 {
		t.Fatalf("group chat should be ignored, got %v", sent)
	}
	mu.Unlock()

	// 4. Private /help responds cleanly in HTML via mock server
	b.safeHandleMessage(context.Background(), &tgMessage{
		MessageID: 11,
		From:      &tgUser{ID: 42},
		Chat:      tgChat{ID: 42, Type: "private"},
		Text:      "/help",
	})
	mu.Lock()
	if len(sent) != 1 || sent[0]["parse_mode"] != "HTML" || !strings.Contains(sent[0]["text"].(string), "Shared Pool Bot") {
		t.Fatalf("expected HTML /help reply, got %+v", sent)
	}
	mu.Unlock()

	// 5. /link automatically deletes the user's message so tokens never linger in chat
	b.safeHandleMessage(context.Background(), &tgMessage{
		MessageID: 99,
		From:      &tgUser{ID: 42},
		Chat:      tgChat{ID: 42, Type: "private"},
		Text:      "/link",
	})
	mu.Lock()
	if len(deletedMsgIDs) != 1 || deletedMsgIDs[0] != 99 {
		t.Fatalf("expected /link message 99 to be deleted, got %v", deletedMsgIDs)
	}
	mu.Unlock()

	// 6. Callback query and message panics (e.g. nil queries) are recovered safely
	b.safeHandleMessage(context.Background(), &tgMessage{
		MessageID: 12,
		From:      &tgUser{ID: 42},
		Chat:      tgChat{ID: 42, Type: "private"},
		Text:      "https://example.com",
	})
	b.safeHandleCallback(context.Background(), &tgCallbackQuery{
		ID:      "cb1",
		From:    &tgUser{ID: 42},
		Message: &tgMessage{MessageID: 12, Chat: tgChat{ID: 42, Type: "private"}},
		Data:    "nav:spaces",
	})
}
