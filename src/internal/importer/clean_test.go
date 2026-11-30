package importer

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A title over 1000 bytes is cut to 1000 at most, never through a character: a cut through "é" left a title that is
// not valid text, which a browser then rejects or shows as a replacement character.
func TestALongTitleIsCutBetweenCharacters(t *testing.T) {
	s := strings.Repeat("a", 999) + "éé"
	got := clean(s)
	if !utf8.ValidString(got) || len(got) > 1000 || !strings.HasPrefix(got, strings.Repeat("a", 999)) {
		t.Fatalf("cut to %d bytes, valid text %v", len(got), utf8.ValidString(got))
	}
}
