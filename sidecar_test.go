package audiobook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeSidecarFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Brandon Sanderson", "The Final Empire")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "book.m4b")
}

func sidecarField(t *testing.T, got SidecarHydration, name string) string {
	t.Helper()
	for _, field := range got.MediaFields {
		if field.Name == name {
			return field.Text
		}
	}
	return ""
}

func sidecarRelation(got SidecarHydration, kind, title string) (HydrationRelation, bool) {
	for _, relation := range got.Relations {
		if relation.From.Kind == kind && relation.From.Title == title {
			return relation, true
		}
	}
	return HydrationRelation{}, false
}

const sidecarOPF = `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
    <dc:title>OPF Title</dc:title>
    <dc:creator opf:role="aut">OPF Author</dc:creator>
    <dc:creator opf:role="nrt">OPF Narrator</dc:creator>
    <dc:description>&lt;p&gt;OPF &lt;b&gt;description&lt;/b&gt;&lt;/p&gt;</dc:description>
    <dc:publisher>OPF Press</dc:publisher>
    <dc:date>2006-07-17</dc:date>
    <dc:identifier opf:scheme="ISBN">9780765311788</dc:identifier>
    <dc:subject>Fantasy</dc:subject>
    <meta name="calibre:series" content="Mistborn"/>
    <meta name="calibre:series_index" content="1.0"/>
  </metadata>
</package>`

// TestLocalSidecarPrecedence pins Audiobookshelf's sidecar order per field:
// metadata.json, then OPF, then desc.txt and reader.txt (CORE-3020).
func TestLocalSidecarPrecedence(t *testing.T) {
	path := writeSidecarFiles(t, map[string]string{
		"metadata.json": `{"title":"JSON Title","authors":["Brandon Sanderson"],"series":["Mistborn Era One #1.5"],
			"genres":["Epic Fantasy"],"publishedYear":"2008","description":"JSON description"}`,
		"metadata.opf": sidecarOPF,
		"desc.txt":     "Text description\n",
		"reader.txt":   "Michael Kramer\n",
	})
	got := LocalSidecar(path)
	if got.Unreadable || got.Signature == "" {
		t.Fatalf("LocalSidecar unreadable=%v signature=%q", got.Unreadable, got.Signature)
	}
	if got.Title != "JSON Title" || got.Summary != "JSON description" || got.Year != 2008 {
		t.Fatalf("title/summary/year = %q/%q/%d, want metadata.json values", got.Title, got.Summary, got.Year)
	}
	if narrator := sidecarField(t, got, "narrator"); narrator != "OPF Narrator" {
		t.Fatalf("narrator = %q, want the OPF narrator over reader.txt", narrator)
	}
	if publisher := sidecarField(t, got, "publisher"); publisher != "OPF Press" {
		t.Fatalf("publisher = %q, want OPF value", publisher)
	}
	if isbn := sidecarField(t, got, "isbn"); isbn != "9780765311788" {
		t.Fatalf("isbn = %q, want OPF value", isbn)
	}
	if relation, ok := sidecarRelation(got, KindPerson, "Brandon Sanderson"); !ok || relation.Attributes[AttributeRole] != RoleAuthor {
		t.Fatalf("author credit = %+v, %v", relation, ok)
	}
	if _, ok := sidecarRelation(got, KindPerson, "OPF Author"); ok {
		t.Fatal("OPF author credited although metadata.json names the authors")
	}
	if relation, ok := sidecarRelation(got, KindPerson, "OPF Narrator"); !ok || relation.Attributes[AttributeRole] != RoleNarrator {
		t.Fatalf("narrator credit = %+v, %v", relation, ok)
	}
	if relation, ok := sidecarRelation(got, KindSeries, "Mistborn Era One"); !ok || relation.Attributes[AttributeSequence] != "1.5" {
		t.Fatalf("series = %+v, %v", relation, ok)
	}
	if _, ok := sidecarRelation(got, KindGenre, "Epic Fantasy"); !ok {
		t.Fatal("metadata.json genre missing")
	}
	if _, ok := sidecarRelation(got, KindGenre, "Fantasy"); ok {
		t.Fatal("OPF genre linked although metadata.json names the genres")
	}
}

// TestLocalSidecarOPFAndTextFiles: with no metadata.json the OPF supplies its
// values, desc.txt fills a description the OPF lacks, and reader.txt alone
// names the narrator.
func TestLocalSidecarOPFAndTextFiles(t *testing.T) {
	path := writeSidecarFiles(t, map[string]string{"metadata.opf": sidecarOPF})
	got := LocalSidecar(path)
	if got.Title != "OPF Title" || got.Summary != "OPF description" || got.Year != 2006 {
		t.Fatalf("title/summary/year = %q/%q/%d, want OPF values", got.Title, got.Summary, got.Year)
	}
	if relation, ok := sidecarRelation(got, KindSeries, "Mistborn"); !ok || relation.Attributes[AttributeSequence] != "1" {
		t.Fatalf("series = %+v, %v", relation, ok)
	}

	path = writeSidecarFiles(t, map[string]string{"desc.txt": "  A thief's tale.\n", "reader.txt": "Michael Kramer & Kate Reading\n"})
	got = LocalSidecar(path)
	if got.Summary != "A thief's tale." {
		t.Fatalf("summary = %q, want desc.txt", got.Summary)
	}
	if narrator := sidecarField(t, got, "narrator"); narrator != "Michael Kramer, Kate Reading" {
		t.Fatalf("narrator = %q, want reader.txt", narrator)
	}
	for _, name := range []string{"Michael Kramer", "Kate Reading"} {
		if relation, ok := sidecarRelation(got, KindPerson, name); !ok || relation.Attributes[AttributeRole] != RoleNarrator {
			t.Fatalf("narrator credit %q = %+v, %v", name, relation, ok)
		}
	}
}

// TestLocalSidecarAbsentAndSignature: no sidecar reads as none with an empty
// signature; a sidecar's signature changes when it changes; a malformed
// metadata.json is unreadable, never "no sidecar".
func TestLocalSidecarAbsentAndSignature(t *testing.T) {
	path := writeSidecarFiles(t, nil)
	if got := LocalSidecar(path); got.Signature != "" || got.Unreadable {
		t.Fatalf("no sidecar = %+v, want zero", got)
	}
	if signature, err := SidecarSignature(path); err != nil || signature != "" {
		t.Fatalf("SidecarSignature = %q, %v; want empty", signature, err)
	}
	desc := filepath.Join(filepath.Dir(path), "desc.txt")
	if err := os.WriteFile(desc, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	first, err := SidecarSignature(path)
	if err != nil || first == "" || LocalSidecar(path).Signature != first {
		t.Fatalf("SidecarSignature = %q, %v; LocalSidecar disagrees", first, err)
	}
	if err := os.WriteFile(desc, []byte("one two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if second, _ := SidecarSignature(path); second == first {
		t.Fatal("signature unchanged after desc.txt changed")
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "metadata.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LocalSidecar(path); !got.Unreadable {
		t.Fatalf("malformed metadata.json = %+v, want unreadable", got)
	}
}

func TestSidecarOwnedRelationsAndBundleField(t *testing.T) {
	owned := SidecarOwnedRelations()
	for _, want := range []SidecarRelationKind{
		{FromKind: KindPerson, Name: RelationCreditedOn},
		{FromKind: KindSeries, Name: RelationContainsBook},
		{FromKind: KindGenre, Name: RelationGenreOf},
	} {
		if !slices.Contains(owned, want) {
			t.Fatalf("SidecarOwnedRelations() = %+v, missing %+v", owned, want)
		}
	}
	for _, field := range Bundle().MediaFields {
		if field.Name == SidecarSignatureField && field.Type == "text" {
			return
		}
	}
	t.Fatalf("bundle does not declare text Media field %q", SidecarSignatureField)
}

func TestSidecarOPFCDATA(t *testing.T) {
	got, err := parseOPF([]byte(`<metadata><title><![CDATA[A & B]]></title><description><![CDATA[<p>A</p><p>B</p>]]></description></metadata>`))
	if err != nil || got.title != "A & B" || got.summary != "A\n\nB" {
		t.Fatalf("CDATA fields: %+v, %v", got, err)
	}
}

func TestSidecarOPFInnerXMLSpacingAndDigitGatedSeries(t *testing.T) {
	dir := t.TempDir()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>OPF &amp; Friends</dc:title>
    <dc:description><p>First paragraph.</p><p>Second paragraph.</p></dc:description>
  </metadata>
</package>`
	metaJSON := `{"series":["C# Programming","Mistborn #2"]}`
	if err := os.WriteFile(filepath.Join(dir, "metadata.opf"), []byte(opf), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "metadata.json"), []byte(metaJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	got := LocalSidecar(filepath.Join(dir, "01.m4b"))
	if want := "First paragraph.\n\nSecond paragraph."; got.Summary != want {
		t.Fatalf("Summary = %q, want %q", got.Summary, want)
	}
	var series []HydrationRelation
	for _, rel := range got.Relations {
		if rel.Name == RelationContainsBook {
			series = append(series, rel)
		}
	}
	if len(series) != 2 || series[0].From.Title != "C# Programming" || series[0].Attributes[AttributeSequence] != "" ||
		series[1].From.Title != "Mistborn" || series[1].Attributes[AttributeSequence] != "2" {
		t.Fatalf("series relations = %+v", series)
	}
}

func TestLocalSidecarIgnoresByteOrderMark(t *testing.T) {
	book := filepath.Join(t.TempDir(), "Author", "Book")
	if err := os.MkdirAll(book, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"book.m4b":      "",
		"metadata.json": "\ufeff{\"title\":\"The Title\"}",
		"desc.txt":      "\ufeffA story.\r\n",
		"reader.txt":    "\ufeffStephen Fry\r\n",
	} {
		if err := os.WriteFile(filepath.Join(book, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := LocalSidecar(filepath.Join(book, "book.m4b"))
	if got.Unreadable || got.Title != "The Title" || got.Summary != "A story." ||
		!slices.Contains(got.MediaFields, SidecarField{Name: "narrator", Text: "Stephen Fry"}) {
		t.Fatalf("LocalSidecar = %+v", got)
	}
}

func TestSidecarMetadataJSONSanitizesEncodedAndUnclosedMarkup(t *testing.T) {
	for _, tc := range []struct {
		name string
		desc string
		want string
	}{
		{
			name: "named-entity script",
			desc: "Intro &lt;script&gt;alert(1)&lt;/script&gt; Body",
			want: "Intro Body",
		},
		{
			name: "numeric-entity script",
			desc: "Intro &#60;script&#62;alert(1)&#60;/script&#62; Body",
			want: "Intro Body",
		},
		{
			name: "split entity script",
			desc: "Intro &lt;scr<b/>ipt&gt;alert(1)&lt;/script&gt; Body",
			want: "Intro Body",
		},
		{
			name: "encoded iframe",
			desc: `Intro &lt;iframe src="x"&gt;hidden&lt;/iframe&gt; Body`,
			want: "Intro Body",
		},
		{
			name: "raw unclosed script",
			desc: "Intro <script>alert(1)",
			want: "Intro",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]string{"description": tc.desc})
			if err != nil {
				t.Fatal(err)
			}
			path := writeSidecarFiles(t, map[string]string{"metadata.json": string(body)})
			got := LocalSidecar(path)
			if got.Unreadable || got.Summary != tc.want {
				t.Fatalf("Summary = %q (unreadable=%v), want %q", got.Summary, got.Unreadable, tc.want)
			}
		})
	}
}
