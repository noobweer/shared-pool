package telegram

import (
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
	}
	list := formatSpacesList(spaces)
	if !strings.Contains(list, "Design &lt;Lab&gt;") {
		t.Fatalf("expected HTML-escaped space name, got %q", list)
	}
	if !strings.Contains(list, "@s1") || !strings.Contains(list, "@s2") {
		t.Fatalf("expected duplicate slugs to fall back to shortID, got %q", list)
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
