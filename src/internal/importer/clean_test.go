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

// Only the cut is moved back to a character boundary: an invalid byte earlier in the title (a Latin-1 export) stays
// where it is and does not shorten the title to almost nothing.
func TestAnInvalidByteEarlierDoesNotShortenTheCut(t *testing.T) {
	s := "caf\xe9 " + strings.Repeat("a", 1200)
	if got := clean(s); len(got) != 1000 {
		t.Fatalf("cut to %d bytes; want 1000", len(got))
	}
}
