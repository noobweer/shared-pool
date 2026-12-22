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
)

func TestParseCommand(t *testing.T) {
	tests := []struct {
		in      string
		wantCmd string
		wantArg int
	}{
		{"/start", "/start", 0},
		{"/help@SharedPoolBot", "/help", 0},
		{"/spaces", "/spaces", 0},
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
	msgForwarded := &tgMessage{
		Text: "Design system from Pond",
		Entities: []tgEntity{
			{Type: "text_link", Offset: 0, Length: 6, URL: "https://pond.raphaelsalaja.com/"},
		},
	}
	if got := extractMessageURL(msgForwarded, msgForwarded.Text); got != "https://pond.raphaelsalaja.com/" {
		t.Fatalf("forwarded text_link = %q", got)
	}

	// UTF-16 entity offset after surrogate-pair emoji (2 UTF-16 code units).
	msgEmoji := &tgMessage{
		Text: "🔥 Check https://freym.design/install now",
		Entities: []tgEntity{
			{Type: "url", Offset: 9, Length: 28},
		},
	}
	if got := extractMessageURL(msgEmoji, msgEmoji.Text); got != "https://freym.design/install" {
		t.Fatalf("utf16 url entity = %q", got)
	}

	if got := extractMessageURL(nil, "Look at (https://linear.app/features)."); got != "https://linear.app/features" {
		t.Fatalf("trailing punct = %q", got)
	}
	if got := extractMessageURL(nil, "Read https://en.wikipedia.org/wiki/Go_(programming_language)."); got != "https://en.wikipedia.org/wiki/Go_(programming_language)" {
		t.Fatalf("balanced parens = %q", got)
	}
}

func TestParseMetadataUnicodeAndSpaces(t *testing.T) {
	tags, cands, rawNote := parseMetadata(`Крутой реф #дизайн #UI_Kit @"Desktop Design" https://medium.com/@author/post#anchor от @channel_author`)
	if !slices.Equal(tags, []string{"ui-kit"}) {
		t.Fatalf("tags = %v, want [ui-kit]", tags)
	}
	if len(cands) < 2 || cands[0].value != "Desktop Design" || cands[0].rawToken != `@"Desktop Design"` {
		t.Fatalf("space candidates = %+v", cands)
	}
	for _, c := range cands {
		if c.value == "author" {
			t.Fatalf("URL @author leaked into space candidates: %+v", cands)
		}
	}
	finalNote := stripMatchedSpaceToken(rawNote, cands[0].rawToken)
	if !strings.Contains(finalNote, "#дизайн") {
		t.Fatalf("expected non-ASCII hashtag preserved in note, got %q", finalNote)
	}
	if !strings.Contains(finalNote, "https://medium.com/@author/post#anchor") {
		t.Fatalf("expected URL fragment preserved in note, got %q", finalNote)
	}
	if normalizeSpaceHint("desktop-design") != normalizeSpaceHint("Desktop Design") {
		t.Fatalf("slug normalization mismatch")
	}
}

func TestSanitizeErr(t *testing.T) {
	b := New("123456:SECRET_TOKEN", nil, nil)
	got := b.sanitizeErr(errors.New("Get https://api.telegram.org/bot123456:SECRET_TOKEN/getUpdates: dial tcp timeout"))
	if strings.Contains(got, "SECRET_TOKEN") {
		t.Fatalf("token leaked in sanitized error: %s", got)
	}
}

func TestFormatSavedCardAndMinimalKeyboard(t *testing.T) {
	card := formatSavedCard("Saved to", "Desktop <Design>", "abc123", "Title <script>", "example.com")
	if strings.Contains(card, "<script>") || strings.Contains(card, "<Design>") {
		t.Fatalf("HTML not escaped properly: %s", card)
	}
	if !strings.Contains(card, "<code>pool:abc123</code>") {
		t.Fatalf("expected tap-to-copy code block: %s", card)
	}

	bLocal := New("tok", nil, nil)
	bLocal.SetPublicBaseURL("http://localhost:5173")
	kbLocal := buildItemKeyboard("abc123", bLocal.itemWebURL("abc123"), true)
	if len(kbLocal.InlineKeyboard) != 1 || len(kbLocal.InlineKeyboard[0]) != 1 || kbLocal.InlineKeyboard[0][0].Text != "Undo" {
		t.Fatalf("expected single Undo button on localhost, got %+v", kbLocal.InlineKeyboard)
	}
	if dupKB := buildItemKeyboard("abc123", bLocal.itemWebURL("abc123"), false); dupKB != nil {
		t.Fatalf("expected nil keyboard on localhost duplicate, got %+v", dupKB)
	}

	bProd := New("tok", nil, nil)
	bProd.SetPublicBaseURL("https://pool.example.com/")
	kbProd := buildItemKeyboard("abc123", bProd.itemWebURL("abc123"), true)
	if len(kbProd.InlineKeyboard) != 1 || len(kbProd.InlineKeyboard[0]) != 2 || kbProd.InlineKeyboard[0][0].URL != "https://pool.example.com/?item=abc123" {
		t.Fatalf("expected Open + Undo buttons on HTTPS, got %+v", kbProd.InlineKeyboard)
	}
	dupProdKB := buildItemKeyboard("abc123", bProd.itemWebURL("abc123"), false)
	if len(dupProdKB.InlineKeyboard) != 1 || len(dupProdKB.InlineKeyboard[0]) != 1 || dupProdKB.InlineKeyboard[0][0].Text != "Open" {
		t.Fatalf("expected only Open button on HTTPS duplicate, got %+v", dupProdKB.InlineKeyboard)
	}
}

func TestUserRateLimiterMultiUserIsolation(t *testing.T) {
	b := New("tok", nil, nil)
	for i := range 20 {
		if !b.allowUser(1001) {
			t.Fatalf("user 1001 should be allowed on call %d", i+1)
		}
	}
	if b.allowUser(1001) {
		t.Fatalf("user 1001 should be throttled after burst")
	}
	if !b.allowUser(1002) {
		t.Fatalf("user 1002 should NOT be throttled by user 1001")
	}
}

func TestPostJSONNonJSONErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html>Bad Gateway</html>"))
	}))
	defer srv.Close()

	b := New("tok", nil, nil)
	b.apiBase = srv.URL
	ok, err := b.postJSON(context.Background(), "sendMessage", map[string]any{"chat_id": 1, "text": "hi"})
	if ok || err == nil {
		t.Fatalf("expected error on 502 non-JSON response, got ok=%v err=%v", ok, err)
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

	b := New("test-token", nil, nil)
	b.apiBase = srv.URL

	// 1. Minimal 3-command menu registration
	b.registerCommands(context.Background())
	mu.Lock()
	if registeredCmdCount != 3 || !menuButtonSet {
		t.Fatalf("expected 3 registered commands and menu button, got cmds=%d menu=%v", registeredCmdCount, menuButtonSet)
	}
	mu.Unlock()

	// 2. Retry-after handling
	_, retryAfter, err := b.getUpdates(context.Background(), 0)
	if err == nil || retryAfter != 7 {
		t.Fatalf("expected error with retry_after=7, got err=%v retryAfter=%d", err, retryAfter)
	}

	// 3. Group chats ignored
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

	// 4. Clean HTML /help reply
	b.safeHandleMessage(context.Background(), &tgMessage{
		MessageID: 11,
		From:      &tgUser{ID: 42},
		Chat:      tgChat{ID: 42, Type: "private"},
		Text:      "/help",
	})
	mu.Lock()
	if len(sent) != 1 || sent[0]["parse_mode"] != "HTML" || !strings.Contains(sent[0]["text"].(string), "Shared Pool") {
		t.Fatalf("expected HTML /help reply, got %+v", sent)
	}
	mu.Unlock()

	// 5. /link auto-deletes secret message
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

	// 6. Panic safety in workers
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
		Data:    "del:abc123",
	})
}
