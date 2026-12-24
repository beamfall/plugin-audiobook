package audiobook

import (
	"slices"
	"strings"
	"testing"

	sdk "github.com/beamfall/plugin-sdk"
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

// The naming presets (CORE-5042) and directory evidence (CORE-5054) read the
// same folder: a tagless preset folder keeps its whole title and still yields
// its year and series position, and a tagged ISBN on any part suppresses the
// folder's direct lookup.
func TestPresetFolderDirectoryEvidence(t *testing.T) {
	dir := "/Books/Frank Herbert/Series - Dune/02 - Frank Herbert - Dune - Messiah (1969) (Read by Scott Brick)"
	first, second := dir+"/Dune - Messiah - Part 01.mp3", dir+"/Dune - Messiah - Part 02.mp3"
	parsed, refusal, handled := New().ParseDirectory(dir, map[string]sdk.ParseProbe{
		first:  {HasAudio: true},
		second: {HasAudio: true, Tags: map[string]string{"isbn": "9780441172696"}},
	}, false)
	if !handled || refusal != "" {
		t.Fatalf("ParseDirectory = %v, %q", handled, refusal)
	}
	for i, path := range []string{first, second} {
		got := parsed[path]
		if got.Title != "Dune - Messiah" || got.Sequence != "02" || got.Year != 1969 || got.Index != i+1 {
			t.Errorf("part %d = %+v", i+1, got)
		}
		if got.Hints["isbn"] != "9780441172696" || got.ProviderIDs != nil {
			t.Errorf("part %d hints = %v, provider IDs = %v", i+1, got.Hints, got.ProviderIDs)
		}
	}
}

// A folder author who also narrates stays in the persisted author field when
// only the composer tag names the narrator.
func TestFolderAuthorWhoNarratesStaysAuthor(t *testing.T) {
	path := "/Books/Neil Gaiman; Terry Pratchett/Neil Gaiman; Terry Pratchett - Good Omens/Good Omens.m4b"
	fields := New().ParseMediaFields(path, sdk.ParseProbe{Tags: map[string]string{"composer": "Neil Gaiman"}})
	want := []sdk.ParsedTextField{{Name: "narrator", Text: "Neil Gaiman"}, {Name: "author", Text: "Neil Gaiman; Terry Pratchett"}}
	if !slices.Equal(fields, want) {
		t.Errorf("fields = %+v, want %+v", fields, want)
	}
}

// One OPF supplies both the marked-up description and the writeback fields.
func TestOPFMarkupBesideWritebackFields(t *testing.T) {
	values, err := parseOPF([]byte(`<package xmlns:dc="d"><metadata><dc:description><p>One</p><p>Two</p></dc:description><dc:language>en</dc:language><dc:identifier scheme="ASIN">B0160EWT8K</dc:identifier><dc:date>1969-10-15</dc:date><meta name="abridged" content="false"/></metadata></package>`))
	if err != nil {
		t.Fatal(err)
	}
	if values.summary != "One\n\nTwo" || values.language != "en" || values.asin != "B0160EWT8K" || values.releaseDate != "1969-10-15" || values.abridged != "false" {
		t.Errorf("values = %+v", values)
	}
}
