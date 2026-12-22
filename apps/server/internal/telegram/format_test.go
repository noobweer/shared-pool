package telegram

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	db "github.com/shared-pool/server/internal/db/sqlc"
)

func TestFormatSpacesListAndHelpCard(t *testing.T) {
	empty := formatSpacesList(nil)
	if !strings.Contains(empty, "No spaces yet.") {
		t.Fatalf("unexpected empty list: %q", empty)
	}

	spaces := []db.ListSpacesForUserRow{
		{Name: "Design <Lab>", ShortID: "s1", ItemCount: 4},
		{Name: "Design <Lab>", ShortID: "s2", ItemCount: 2},
		{Name: "Unique Board", ShortID: "s3", ItemCount: 1},
	}
	list := formatSpacesList(spaces)
	if !strings.Contains(list, "Design &lt;Lab&gt;") {
		t.Fatalf("expected HTML-escaped space name, got %q", list)
	}
	if !strings.Contains(list, "@s1") || !strings.Contains(list, "@s2") {
		t.Fatalf("expected duplicate slugs to fall back to shortID, got %q", list)
	}
	if !strings.Contains(list, "@unique-board") {
		t.Fatalf("expected unique slug @unique-board, got %q", list)
	}

	many := make([]db.ListSpacesForUserRow, 200)
	for i := range many {
		many[i] = db.ListSpacesForUserRow{Name: fmt.Sprintf("Long Space Name Number %d", i), ShortID: fmt.Sprintf("id%d", i), ItemCount: int32(i)}
	}
	trunc := formatSpacesList(many)
	if !strings.Contains(trunc, "…and ") {
		t.Fatalf("expected truncated spaces list marker")
	}

	anonHelp := formatHelpCard("")
	if !strings.Contains(anonHelp, "/link sp_live_...") {
		t.Fatalf("expected link instructions for unlinked user, got %q", anonHelp)
	}
	linkedHelp := formatHelpCard("Ada <Admin>")
	if !strings.Contains(linkedHelp, "Ada &lt;Admin&gt;") {
		t.Fatalf("expected escaped display name, got %q", linkedHelp)
	}
}

func TestStripMatchedSpaceTokenPreservesURLAndOver26URLs(t *testing.T) {
	note := "https://medium.com/@design/great-post #ui @design"
	cleaned := stripMatchedSpaceToken(note, "@design")
	if !strings.Contains(cleaned, "https://medium.com/@design/great-post") {
		t.Fatalf("URL was corrupted by stripMatchedSpaceToken: %q", cleaned)
	}
	if strings.HasSuffix(cleaned, "@design") {
		t.Fatalf("trailing @design token was not removed: %q", cleaned)
	}

	var urls []string
	for i := range 30 {
		urls = append(urls, fmt.Sprintf("https://example.com/p/%d", i))
	}
	input := strings.Join(urls, " ") + " #tag @board"
	_, _, out := parseMetadata(input)
	for _, u := range urls {
		if !strings.Contains(out, u) {
			t.Fatalf("URL %s lost when >26 URLs present in note", u)
		}
	}
}

func TestSanitizeErrRedactsURLEscapedToken(t *testing.T) {
	const tok = "12345:ABC_secret"
	b := &Bot{token: tok}
	err := errors.New("failed GET https://api.telegram.org/bot" + url.QueryEscape(tok) + "/getUpdates")
	got := b.sanitizeErr(err)
	if strings.Contains(got, tok) || strings.Contains(got, url.QueryEscape(tok)) {
		t.Fatalf("token leaked in sanitized error: %q", got)
	}
}
