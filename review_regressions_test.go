package audiobook

import (
	"strings"
	"testing"
)

func TestParsePeopleInvertedNamesStayOnePerson(t *testing.T) {
	for raw, want := range map[string]string{
		"Le Guin, Ursula":         "Ursula Le Guin",
		"García Márquez, Gabriel": "Gabriel García Márquez",
		"Tolkien, John Ronald":    "John Ronald Tolkien",
		"Smith, John Paul":        "John Paul Smith",
		"Le Carré, John":          "John Le Carré",
		"Homer, Winslow":          "Winslow Homer",
	} {
		if got := parsePeople(raw, RoleAuthor); len(got) != 1 || got[0].name != want {
			t.Errorf("parsePeople(%q) = %+v, want one person %q", raw, got, want)
		}
	}
}

func TestDiscMarkerBeforeTrackNumberKeepsDisc(t *testing.T) {
	for _, stem := range []string{"Dune CD1 - 01", "Book - Disc 1 - 01", "Book - Disc 1 - 01 - Intro"} {
		if _, disc := stripAndExtractDisc(stem); disc != 1 {
			t.Errorf("stripAndExtractDisc(%q) disc = %d, want 1", stem, disc)
		}
	}
}

func TestSidecarOPFEscapedHTMLDescription(t *testing.T) {
	got, err := parseOPF([]byte(`<metadata><description>&lt;div&gt;&lt;p&gt;Tom &amp;amp; Jerry&amp;nbsp;&amp;mdash; a &amp;lt;3 tale&lt;/p&gt;&lt;p&gt;Two&lt;/p&gt;&lt;/div&gt;</description></metadata>`))
	if want := "Tom & Jerry — a <3 tale\n\nTwo"; err != nil || got.summary != want {
		t.Fatalf("summary = %q, %v; want %q", got.summary, err, want)
	}
}

func TestNormalizeDocumentMarkdownFenceInsideScript(t *testing.T) {
	source := "<script>\n```\n</script>\n\nProse <em>after</em> script."
	doc, err := NormalizeDocument(DocumentFormatMarkdown, []byte(source), "Book", DocumentLimits{})
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, sec := range doc.Sections {
		for _, p := range sec.Paragraphs {
			all.WriteString(p.Text + "\n")
		}
	}
	if !strings.Contains(all.String(), "Prose after script.") {
		t.Fatalf("prose after script was lost: %q", all.String())
	}
}

func TestDiscNumberKeptBeforeTrailingText(t *testing.T) {
	for _, stem := range []string{
		"Dune - Disc 2 - Intro", "Dune - CD2 - Chapter One", "Book - Disc 2 - 01 Intro",
		"Book Disc 2 01 Intro", "Dune CD2 Intro", "Book - Tape 2 - Side A",
		"Dune - Disc 2 (Unabridged)", "Dune Disc 2 of 2", "Dune - CD2 - The Desert",
	} {
		if _, disc := stripAndExtractDisc(stem); disc != 2 {
			t.Errorf("stripAndExtractDisc(%q) disc = %d, want 2", stem, disc)
		}
	}
	for _, pair := range [][2]string{
		{"Dune Disc 1 of 2", "Dune Disc 2 of 2"},
		{"Dune - CD1 - The Desert", "Dune - CD2 - The Desert"},
	} {
		first, _ := cleanAlbumAndDisc(pair[0], "", "")
		second, _ := cleanAlbumAndDisc(pair[1], "", "")
		if first != second {
			t.Errorf("per-disc albums do not group: %q and %q", first, second)
		}
	}
}
