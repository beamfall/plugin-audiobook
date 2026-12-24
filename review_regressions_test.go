package audiobook

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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

// An album_artist that lists the narrator beside the author credits the
// narrator once, whether or not a narrator tag repeats the composer. Only a
// source that names the person as an author keeps the author credit.
func TestCreditsDropNarratorListedAsAuthor(t *testing.T) {
	const preset = "/Books/Neil Gaiman; Terry Pratchett/Neil Gaiman; Terry Pratchett - Good Omens/Good Omens.m4b"
	for _, tc := range []struct {
		name, path string
		tags       map[string]string
		want       string
	}{
		{"narrator tag repeats composer", flatPath, map[string]string{
			"album_artist": "Andy Weir, Ray Porter", "composer": "Ray Porter", "narrator": "Ray Porter",
		}, "Andy Weir"},
		{"artist repeats the list", flatPath, map[string]string{
			"artist": "Andy Weir, Ray Porter", "composer": "Ray Porter", "narrator": "Ray Porter",
		}, "Andy Weir"},
		{"author tag confirms", flatPath, map[string]string{
			"album_artist": "Neil Gaiman; Terry Pratchett", "author": "Neil Gaiman; Terry Pratchett",
			"composer": "Neil Gaiman", "narrator": "Neil Gaiman",
		}, "Neil Gaiman; Terry Pratchett"},
		{"preset folder confirms", preset, map[string]string{
			"album_artist": "Neil Gaiman; Terry Pratchett", "artist": "Neil Gaiman; Terry Pratchett",
			"composer": "Neil Gaiman", "narrator": "Neil Gaiman",
		}, "Neil Gaiman; Terry Pratchett"},
		{"sole author narrates", flatPath, map[string]string{
			"album_artist": "Tina Fey", "composer": "Tina Fey", "narrator": "Tina Fey",
		}, "Tina Fey"},
	} {
		if got := authorNames(MapHydration(tc.tags, tc.path).Relations); got != tc.want {
			t.Errorf("%s: authors = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// An edition folder inside its title folder is its own book, and still reads
// the series, year and identifiers that only the outer folders carry.
func TestEditionFolderKeepsOuterEvidence(t *testing.T) {
	const root = "/lib/Brandon Sanderson/"
	for _, tc := range []struct {
		dir, sequence, asin string
		year                int
	}{
		{root + "Mistborn 1/The Final Empire/The Final Empire (Unabridged)", "1", "", 0},
		{root + "Mistborn 1/The Final Empire/The Final Empire Unabridged", "1", "", 0},
		{root + "The Final Empire [B002UZN4GK] (2006)/The Final Empire (Unabridged)", "", "B002UZN4GK", 2006},
		{root + "The Final Empire [B002UZN4GK] (2006)/The Final Empire (Unabridged) (2009)", "", "B002UZN4GK", 2009},
	} {
		check := func(got sdk.ParsedMedia) {
			t.Helper()
			if got.Title != "The Final Empire" || got.PartGroup != tc.dir || got.Sequence != tc.sequence ||
				got.Year != tc.year || got.ProviderIDs["asin"] != tc.asin || got.Hints["asin"] != tc.asin {
				t.Errorf("%s: %+v", tc.dir, got)
			}
		}
		first, second := tc.dir+"/01.mp3", tc.dir+"/02.mp3"
		one, _ := New().Parse(first, sdk.ParseProbe{})
		check(one)
		all, _, _ := New().ParseDirectory(tc.dir, map[string]sdk.ParseProbe{first: {}, second: {}}, false)
		check(all[second])
	}
	relations := MapHydration(nil, root+"Mistborn 1/The Final Empire/The Final Empire (Unabridged)/01.mp3").Relations
	assertCredit(t, relations, KindSeries, "Mistborn", AttributeSequence, "1")

	for path, want := range map[string]string{
		// The outer folder already names the edition.
		"/lib/A/Dune (Unabridged)/Dune/01.mp3": "/lib/A/Dune (Unabridged)",
		"/lib/A/Dune/Dune Abridged/01.mp3":     "/lib/A/Dune/Dune Abridged",
		"/lib/A/Dune/Dune Unabridged/01.mp3":   "/lib/A/Dune/Dune Unabridged",
	} {
		if got, _ := bookDir(path); got != want {
			t.Errorf("bookDir(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestEditionFolderReadsOuterSidecar(t *testing.T) {
	title := filepath.Join(t.TempDir(), "Author", "Dune")
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	full, short := filepath.Join(title, "Dune (Unabridged)"), filepath.Join(title, "Dune (Abridged)")
	media := filepath.Join(full, "01.mp3")
	write(title, sidecarMetadataJSON, `{"title":"Outer"}`)
	write(full, "01.mp3", "")
	if got := LocalSidecar(media); got.Title != "Outer" {
		t.Errorf("lone edition: %+v, want the outer sidecar", got)
	}
	// Beside a second edition the outer sidecar could describe either one.
	write(short, "01.mp3", "")
	if got := LocalSidecar(media); got.Signature != "" {
		t.Errorf("two editions: %+v, want no sidecar", got)
	}
	write(full, sidecarMetadataJSON, `{"title":"Inner"}`)
	if got := LocalSidecar(media); got.Title != "Inner" {
		t.Errorf("own sidecar: %+v", got)
	}
}

func TestTapeNumbersGroupOneBook(t *testing.T) {
	const dir = "/lib/Frank Herbert/Dune"
	for _, albums := range [][3]string{
		{"Dune Tape 1 Side A", "Dune Tape 2 Side A", "Dune Side A"},
		{"Dune Tape 1 of 2", "Dune Tape 2 of 2", "Dune of 2"},
		{"Dune Tape 1 The Desert", "Dune Tape 2 The Desert", "Dune The Desert"},
		{"Dune (Tape 1)", "Dune (Tape 2)", "Dune"},
		{"Dune [Tape 1] Desert", "Dune [Tape 2] Desert", "Dune Desert"},
		{"Dune Tape 1", "Dune Tape 2", "Dune"},
	} {
		// The names sort against the tapes, so only the tape orders them.
		first, second := dir+"/b.mp3", dir+"/a.mp3"
		got, refusal, handled := New().ParseDirectory(dir, map[string]sdk.ParseProbe{
			first:  {Tags: map[string]string{"album": albums[0]}},
			second: {Tags: map[string]string{"album": albums[1]}},
		}, false)
		if !handled || refusal != "" || got[first].Index != 1 || got[second].Index != 2 || got[first].Title != albums[2] || got[second].Title != albums[2] {
			t.Errorf("%q: refusal %q, %+v", albums, refusal, got)
		}
	}
	// Different books stay in conflict.
	_, refusal, _ := New().ParseDirectory(dir, map[string]sdk.ParseProbe{
		dir + "/a.mp3": {Tags: map[string]string{"album": "The Tape 1 Mystery"}},
		dir + "/b.mp3": {Tags: map[string]string{"album": "The Tape 2 Murders"}},
	}, false)
	if refusal != RefusalConflictingAlbumTags {
		t.Errorf("different titles: refusal = %q", refusal)
	}
}

// One file with a preset name identifies the folder for its other files.
func TestPresetFolderWithOtherFile(t *testing.T) {
	const dir = "/Books/Voltaire/Voltaire - Candide (1999)"
	got, _, _ := New().ParseDirectory(dir, map[string]sdk.ParseProbe{
		dir + "/00.mp3": {}, dir + "/Candide - Part 01.mp3": {},
	}, false)
	for _, name := range []string{"/00.mp3", "/Candide - Part 01.mp3"} {
		if file := got[dir+name]; file.Title != "Candide" || file.Year != 1999 || file.PartGroup != dir {
			t.Errorf("%s: %+v", name, file)
		}
	}
}

func TestTapeTitleProtectsOnlyItsOwnSpan(t *testing.T) {
	for raw, want := range map[string]struct {
		title string
		disc  int
	}{
		"The Tape 1 Mystery":                 {"The Tape 1 Mystery", 0},
		"The Tape 1 Mystery CD2 Intro":       {"The Tape 1 Mystery Intro", 2},
		"CD2 The Tape 1 Mystery":             {"The Tape 1 Mystery", 2},
		"The Tape 1 Mystery - Disc 3 - Side": {"The Tape 1 Mystery Side", 3},
		"Dune Tape 2 Side A":                 {"Dune Side A", 2},
	} {
		if title, disc := stripAndExtractDisc(raw); title != want.title || disc != want.disc {
			t.Errorf("stripAndExtractDisc(%q) = %q, %d; want %q, %d", raw, title, disc, want.title, want.disc)
		}
	}
}

func TestSidecarDescriptionDropsActiveMarkup(t *testing.T) {
	for name, inner := range map[string]string{
		"script element":      `<p>Intro</p><script>alert(1)</script><p>Body</p>`,
		"style element":       `<p>Intro</p><STYLE type="a">p { color: red }</STYLE><p>Body</p>`,
		"escaped script":      `<p>Intro</p>&lt;script&gt;alert(1)&lt;/script&gt;<p>Body</p>`,
		"escaped document":    `&lt;p&gt;Intro&lt;/p&gt;&lt;script&gt;alert(1)&lt;/script&gt;&lt;p&gt;Body&lt;/p&gt;`,
		"twice-escaped":       `&lt;p&gt;Intro&lt;/p&gt;&amp;lt;script&amp;gt;alert(1)&amp;lt;/script&amp;gt;&lt;p&gt;Body&lt;/p&gt;`,
		"comment":             `<p>Intro</p><!-- a > b --><p>Body</p>`,
		"escaped comment":     `&lt;p&gt;Intro&lt;/p&gt;&lt;!-- a &gt; &lt;script&gt; b --&gt;&lt;p&gt;Body&lt;/p&gt;`,
		"quoted angle":        `<p title="a > b">Intro</p><p>Body</p>`,
		"cdata beside child":  `<![CDATA[Intro]]><p>Body</p>`,
		"cdata markup":        `<![CDATA[<p>Intro</p><script>alert(1)</script>]]><p>Body</p>`,
		"cdata open script":   `<![CDATA[Intro<script>alert(1)]]><p>Body</p>`,
		"cdata after element": `<p>Intro</p><![CDATA[Body]]>`,
	} {
		got, err := parseOPF([]byte(`<package><metadata><description>` + inner + `</description></metadata></package>`))
		if lines := strings.Fields(got.summary); err != nil || !slices.Equal(lines, []string{"Intro", "Body"}) {
			t.Errorf("%s: summary = %q, %v", name, got.summary, err)
		}
	}
	for raw, want := range map[string]string{
		"I <3 this, 2 < 3 and a < b > c":                           "I <3 this, 2 < 3 and a < b > c",
		"Tom &amp; Jerry &lt;3":                                    "Tom & Jerry <3",
		"One<!-- a -- b --!>Two<!-- c --->Three":                   "OneTwoThree",
		"One<!-->Two<!---->Three":                                  "OneTwoThree",
		"<script>x = '<!--'</script>Prose":                         "Prose",
		"<!-- <script> -->Prose":                                   "Prose",
		"Prose<script>never closed":                                "Prose",
		"Prose<p title='never closed>and more":                     "Prose\nand more",
		"<i>Emphasis</i> and <b>weight</b> stay":                   "Emphasis and weight stay",
		"The &lt;script&gt; tag opens code":                        "The <script> tag opens code",
		"&lt;script&gt; then &lt;script&gt;x()&lt;/script&gt; end": "<script> then end",
		"<![CDATA[a <![CDATA[b]]> c":                               "a b c",
	} {
		if got := cleanSidecarHTML(raw); got != want {
			t.Errorf("cleanSidecarHTML(%q) = %q, want %q", raw, got, want)
		}
	}
}

// Markup left open many times must not rescan the whole description each time.
func TestCleanSidecarHTMLIsLinear(t *testing.T) {
	for _, unit := range []string{"<a \"", "<!--", "&lt;!--", "&lt;script&gt;", "<![CDATA[", "<script", "<", "<p>", "<!--x-->", "<!---"} {
		raw := strings.Repeat(unit, maxSidecarBytes/len(unit))
		start := time.Now()
		cleanSidecarHTML(raw)
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%q repeated took %v", unit, took)
		}
	}
}

func TestNormalizeDocumentMarkdownFenceScriptAcrossParagraphs(t *testing.T) {
	for name, fence := range map[string]string{
		"closed":              "```html\n<script>\n\nhiddenBody()\n</script>\n```",
		"tilde":               "~~~\n<style>\n\nhiddenBody\n\n</style>\n~~~",
		"unclosed":            "```html\n<script>\n\nhiddenBody()\n```",
		"encoded":             "```html\n&lt;script&gt;\n\nhiddenBody()\n&#60;/script&#x3E;\n```",
		"named entity letter": "```html\n&lt;&#115;cript>\n\nhiddenBody()\n</script>\n```",
		"other fence marker":  "```html\n<script>\n~~~\nhiddenBody()\n</script>\n```",
		"attributes":          "```html\n<script\n\nsrc='hiddenBody'>\n</script>\n```",
	} {
		source := "Before.\n\n" + fence + "\nVisible prose.\n\n```\nif a < b {}\n```\nEnd."
		doc, err := NormalizeDocument(DocumentFormatMarkdown, []byte(source), "Book", DocumentLimits{})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, section := range doc.Sections {
			for _, paragraph := range section.Paragraphs {
				got = append(got, paragraph.Text)
			}
		}
		if want := []string{"Before.", "Visible prose.", "if a < b {}", "End."}; !slices.Equal(got, want) {
			t.Errorf("%s: paragraphs = %q, want %q", name, got, want)
		}
	}
}

// Tapes order their files whatever follows the tape number in the names.
func TestTapeStemsOrderParts(t *testing.T) {
	const dir = "/lib/A/Dune"
	for _, tc := range []struct {
		names  [4]string
		tracks [4]string
	}{
		{names: [4]string{"Dune Tape 1 Chapter 1", "Dune Tape 1 Chapter 2", "Dune Tape 2 Chapter 1", "Dune Tape 2 Chapter 2"}},
		{names: [4]string{"Dune Tape 1 Track 01", "Dune Tape 1 Track 02", "Dune Tape 2 Track 01", "Dune Tape 2 Track 02"}},
		{names: [4]string{"01 Dune Tape 1 Opening", "02 Dune Tape 1 Desert", "01 Dune Tape 2 Water", "02 Dune Tape 2 Ending"}},
		{
			names:  [4]string{"Dune Tape 1 Opening", "Dune Tape 1 Desert", "Dune Tape 2 Water", "Dune Tape 2 Ending"},
			tracks: [4]string{"1", "2", "1", "2"},
		},
		{
			names:  [4]string{"Dune Tape 1 Side A", "Dune Tape 1 The End", "Dune Tape 2 Side A", "Dune Tape 2 The End"},
			tracks: [4]string{"1", "2", "1", "2"},
		},
	} {
		probes := map[string]sdk.ParseProbe{}
		for i, name := range tc.names {
			probe := sdk.ParseProbe{}
			if tc.tracks[i] != "" {
				probe.Tags = map[string]string{"track": tc.tracks[i]}
			}
			probes[dir+"/"+name+".mp3"] = probe
		}
		got, refusal, _ := New().ParseDirectory(dir, probes, false)
		last := 0
		for i, name := range tc.names {
			path := dir + "/" + name + ".mp3"
			if got[path].Index != i+1 || got[path].Title != "Dune" || refusal != "" {
				t.Errorf("%q: %+v, refusal %q, want part %d", name, got[path], refusal, i+1)
			}
			// Beside disc folders each file is parsed on its own.
			single, _ := New().ParseWithContext(path, probes[path], sdk.ParseContext{DirectoryMediaFileCount: sdk.DirectoryMediaFileCountMultiple})
			if single.Index <= last {
				t.Errorf("%q alone: index %d after %d", name, single.Index, last)
			}
			last = single.Index
		}
	}
}

// Numbers that run through the folder outrank tape numbers in the names.
func TestFolderNumbersOutrankTapes(t *testing.T) {
	const dir = "/lib/A/Dune"
	for _, tc := range []struct {
		names  []string
		tracks []string
	}{
		{names: []string{"01 Intro", "02 Tape 1", "03 Tape 2", "04 Credits"}},
		{names: []string{"01 Intro", "02 Tape 1", "03 Tape 2", "04 Credits"}, tracks: []string{"1", "2", "3", "4"}},
		{names: []string{"01 Intro", "02 The Tape 3 Secret", "03 The Tape 2 Secret", "04 Credits"}},
		{names: []string{"01 Intro", "02 The Tape 3 Secret", "03 The Tape 2 Secret", "04 Credits"}, tracks: []string{"1", "2", "3", "4"}},
		{names: []string{"Intro", "Tape 3 Secret", "Tape 2 Secret", "Credits"}, tracks: []string{"1", "2", "3", "4"}},
		{names: []string{"01 Intro", "02 The Tape 3 Secret", "03 The Tape 2 Secret", "Credits"}},
		// Tracks restart, but the names number the folder.
		{names: []string{"01 Dune Tape 1 Opening", "02 Dune Tape 1 Desert", "03 Dune Tape 2 Water", "04 Dune Tape 2 Ending"}, tracks: []string{"1", "2", "1", "2"}},
		// Both restart, or the names carry no number: the tapes decide.
		{names: []string{"01 Dune Tape 1 Opening", "02 Dune Tape 1 Desert", "01 Dune Tape 2 Water"}, tracks: []string{"1", "2", "1"}},
		{names: []string{"Dune Tape 1 Water", "Dune Tape 2 Desert", "Dune Tape 3 Arrival"}},
	} {
		probes := map[string]sdk.ParseProbe{}
		for i, name := range tc.names {
			probe := sdk.ParseProbe{}
			if tc.tracks != nil {
				probe.Tags = map[string]string{"track": tc.tracks[i]}
			}
			probes[dir+"/"+name+".mp3"] = probe
		}
		got, refusal, _ := New().ParseDirectory(dir, probes, false)
		for i, name := range tc.names {
			if part := got[dir+"/"+name+".mp3"]; part.Index != i+1 || refusal != "" {
				t.Errorf("%q, tracks %q: %q is part %d, refusal %q, want %d", tc.names, tc.tracks, name, part.Index, refusal, i+1)
			}
		}
	}
}

// A tape in a book's title is not a disc.
func TestTapeTitleStaysWhole(t *testing.T) {
	got, _ := New().Parse("/lib/Jane Roe/The Tape 1 Mystery.mp3", sdk.ParseProbe{Tags: map[string]string{"artist": "Jane Roe"}})
	if got.Title != "The Tape 1 Mystery" || got.Index != 0 {
		t.Errorf("flat title: %+v", got)
	}
	// A chapter after the number makes it a tape, in every layout.
	got, _ = New().Parse("/lib/Jane Roe/Dune Tape 2 Chapter 3.mp3", sdk.ParseProbe{Tags: map[string]string{"artist": "Jane Roe"}})
	if got.Title != "Dune" || got.Index != 2*discStride+3 {
		t.Errorf("flat chapter: %+v", got)
	}
	const dir = "/lib/Jane Roe/The Tape 1 Mystery"
	parts, _, _ := New().ParseDirectory(dir, map[string]sdk.ParseProbe{
		dir + "/The Tape 1 Mystery 01.mp3": {}, dir + "/The Tape 1 Mystery 02.mp3": {},
	}, false)
	for path, part := range parts {
		if part.Title != "The Tape 1 Mystery" {
			t.Errorf("%q: %+v", path, part)
		}
	}
}

// The folder drops a title's trailing dots; the file name keeps them.
func TestPresetDottedTitles(t *testing.T) {
	for path, title := range map[string]string{
		"/Books/Voltaire/Voltaire - Who/Who..mp3":                                  "Who.",
		"/Books/Voltaire/Voltaire - Wait/Wait....mp3":                              "Wait...",
		"/Books/Voltaire/Voltaire - Who/Who. - Part 01.mp3":                        "Who.",
		"/Books/Voltaire/Series - Tales/02 - Voltaire - Who/Who..mp3":              "Who.",
		"/Books/Voltaire/Voltaire - Who. (1999)/Who..mp3":                          "Who.",
		"/Books/Unknown Author/Who/Who..mp3":                                       "Who.",
		"/Books/Voltaire/Voltaire - Who (Read by Jane Roe)/Who.mp3":                "Who",
		"/Books/Robert Downey, Jr/Robert Downey, Jr. - Who/Who. - Part 02.mp3":     "Who.",
		"/Books/Voltaire/Voltaire - Dune - Messiah/Dune - Messiah. - Part 001.mp3": "Dune - Messiah.",
	} {
		got, ok := generatedBook(path)
		if !ok || got.Title != title {
			t.Errorf("%q: %+v, %v, want title %q", path, got, ok, title)
		}
	}
	if _, ok := generatedBook("/Books/Voltaire/Voltaire - Who/Whom..mp3"); ok {
		t.Error("another title matched the folder")
	}
}

// A narrator's own brackets do not end the preset's group.
func TestPresetNarratorBrackets(t *testing.T) {
	for suffix, want := range map[string][]string{
		"(Read by John (Jack) Smith)":                {"John (Jack) Smith"},
		"(1999) (Read by John (Jack) Smith)":         {"John (Jack) Smith"},
		"(Read by John Smith (Jack))":                {"John Smith (Jack)"},
		"(Read by John (Jack) Smith; Jane [J.] Doe)": {"John (Jack) Smith", "Jane [J.] Doe"},
		"(Read by Simon Vance)":                      {"Simon Vance"},
	} {
		path := "/Books/Jane Roe/Jane Roe - Who " + suffix + "/Who.mp3"
		got, ok := generatedBook(path)
		if !ok || got.Title != "Who" || !slices.Equal(got.Narrators, want) || (got.Year == 1999) != strings.Contains(suffix, "1999") {
			t.Errorf("%q: %+v, %v", path, got, ok)
		}
		if fields := New().ParseMediaFields(path, sdk.ParseProbe{}); !slices.Contains(fields, sdk.ParsedTextField{Name: "narrator", Text: strings.Join(want, ", ")}) {
			t.Errorf("%q: fields %+v, want narrator %q", path, fields, want)
		}
	}
}
