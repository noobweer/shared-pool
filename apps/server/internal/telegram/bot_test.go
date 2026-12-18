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
	// Stripping only the matched space token keeps @channel_author intact in note!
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

func TestMockTelegramAPIAndSafety(t *testing.T) {
	var mu sync.Mutex
	var sent []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			_ = r.ParseForm()
			mu.Lock()
			sent = append(sent, r.FormValue("chat_id")+":"+r.FormValue("text"))
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			w.Header().Set("Content-Type", "application/json")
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

	// 1. Verify getUpdates parses retry_after cleanly
	_, retryAfter, err := b.getUpdates(context.Background(), 0)
	if err == nil || retryAfter != 7 {
		t.Fatalf("expected error with retry_after=7, got err=%v retryAfter=%d", err, retryAfter)
	}

	// 2. Group chat messages must be strictly ignored (zero replies)
	b.safeHandleMessage(context.Background(), &tgMessage{
		From: &tgUser{ID: 42},
		Chat: tgChat{ID: -100123, Type: "supergroup"},
		Text: "/help",
	})
	mu.Lock()
	if len(sent) != 0 {
		t.Fatalf("group chat should be ignored, got %v", sent)
	}
	mu.Unlock()

	// 3. Private /help responds cleanly via mock server
	b.safeHandleMessage(context.Background(), &tgMessage{
		From: &tgUser{ID: 42},
		Chat: tgChat{ID: 42, Type: "private"},
		Text: "/help",
	})
	mu.Lock()
	if len(sent) != 1 || !strings.Contains(sent[0], "Shared Pool Bot") {
		t.Fatalf("expected /help reply, got %v", sent)
	}
	mu.Unlock()

	// 4. Panic inside handleMessage (e.g. nil queries on unlinked user) is recovered safely without crashing
	b.safeHandleMessage(context.Background(), &tgMessage{
		From: &tgUser{ID: 42},
		Chat: tgChat{ID: 42, Type: "private"},
		Text: "https://example.com",
	})
}
