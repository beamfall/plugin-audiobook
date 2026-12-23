package audiobook

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeDocumentPlainTextDeterministic(t *testing.T) {
	source := []byte("\xef\xbb\xbfFirst line\r\nsecond line\r\n\r\nLast paragraph.\r\n")
	first, err := NormalizeDocument(DocumentFormatText, source, "  My   Book  ", DocumentLimits{})
	if err != nil {
		t.Fatalf("normalize text: %v", err)
	}
	second, err := NormalizeDocument(DocumentFormatText, source, "  My   Book  ", DocumentLimits{})
	if err != nil {
		t.Fatalf("normalize text again: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("normalization is not deterministic:\nfirst  = %#v\nsecond = %#v", first, second)
	}

	wantSource := sha256.Sum256(source)
	if first.SchemaVersion != DocumentSchemaVersion || first.Format != DocumentFormatText {
		t.Fatalf("document identity = version %d format %q", first.SchemaVersion, first.Format)
	}
	if first.SourceSHA256 != hex.EncodeToString(wantSource[:]) {
		t.Fatalf("source digest = %q, want %x", first.SourceSHA256, wantSource)
	}
	if first.Title != "My Book" {
		t.Fatalf("title = %q, want My Book", first.Title)
	}
	if len(first.Sections) != 1 || len(first.Sections[0].Paragraphs) != 2 {
		t.Fatalf("sections = %#v", first.Sections)
	}
	if got := first.Sections[0].Paragraphs[0].Text; got != "First line second line" {
		t.Fatalf("first paragraph = %q", got)
	}
	if got := first.Sections[0].Paragraphs[1].Text; got != "Last paragraph." {
		t.Fatalf("second paragraph = %q", got)
	}
	if len(first.ContentSHA256) != 64 || first.Sections[0].ID == "" || first.Sections[0].Paragraphs[0].ID == "" {
		t.Fatalf("missing content identity: %#v", first)
	}
}

func TestNormalizeDocumentSourceAndContentDigestsHaveSeparateMeaning(t *testing.T) {
	withBOMAndCRLF, err := NormalizeDocument(DocumentFormatText, []byte("\xef\xbb\xbfHello\r\nworld"), "", DocumentLimits{})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := NormalizeDocument(DocumentFormatText, []byte("Hello\nworld"), "", DocumentLimits{})
	if err != nil {
		t.Fatal(err)
	}
	if withBOMAndCRLF.SourceSHA256 == plain.SourceSHA256 {
		t.Fatal("exact-source digests matched for different bytes")
	}
	if withBOMAndCRLF.ContentSHA256 != plain.ContentSHA256 {
		t.Fatalf("semantic digests differ: %s != %s", withBOMAndCRLF.ContentSHA256, plain.ContentSHA256)
	}
}

func TestNormalizeDocumentCanonicalizesUnicodeNFC(t *testing.T) {
	decomposed, err := NormalizeDocument(DocumentFormatText, []byte("Cafe\u0301"), "", DocumentLimits{})
	if err != nil {
		t.Fatal(err)
	}
	composed, err := NormalizeDocument(DocumentFormatText, []byte("Caf\u00e9"), "", DocumentLimits{})
	if err != nil {
		t.Fatal(err)
	}
	if decomposed.SourceSHA256 == composed.SourceSHA256 {
		t.Fatal("different Unicode source bytes have the same source digest")
	}
	if decomposed.ContentSHA256 != composed.ContentSHA256 {
		t.Fatalf("NFC-equivalent content digests differ: %s != %s", decomposed.ContentSHA256, composed.ContentSHA256)
	}
	if got := decomposed.Sections[0].Paragraphs[0].Text; got != "Caf\u00e9" {
		t.Fatalf("normalized text = %q", got)
	}
}

func TestNormalizeDocumentMarkdownSectionsAndExternalContent(t *testing.T) {
	source := []byte(`Intro [Beamfall](https://beamfall.example) and ![cover](https://cdn.example/cover.jpg).

[private]: https://secret.example/token

# First Chapter

Read <https://destination.example/path> with <b>safe words</b>.

<script src="https://evil.example/payload.js">ignored()</script>

## Details

> Quoted *human* text.

- First item
- Second item

~~~html
# Not a heading
<remote payload>
~~~
`)
	doc, err := NormalizeDocument(DocumentFormatMarkdown, source, "", DocumentLimits{})
	if err != nil {
		t.Fatalf("normalize Markdown: %v", err)
	}
	if doc.Title != "First Chapter" {
		t.Fatalf("derived title = %q", doc.Title)
	}
	if len(doc.Sections) != 3 {
		t.Fatalf("section count = %d: %#v", len(doc.Sections), doc.Sections)
	}
	if doc.Sections[0].Level != 0 || doc.Sections[0].Heading != "" {
		t.Fatalf("intro = %#v", doc.Sections[0])
	}
	if doc.Sections[1].Heading != "First Chapter" || doc.Sections[1].Level != 1 {
		t.Fatalf("first chapter = %#v", doc.Sections[1])
	}
	if doc.Sections[2].Heading != "Details" || doc.Sections[2].Level != 2 {
		t.Fatalf("details = %#v", doc.Sections[2])
	}

	var spoken strings.Builder
	for _, section := range doc.Sections {
		for _, paragraph := range section.Paragraphs {
			spoken.WriteString(paragraph.Text)
			spoken.WriteByte('\n')
		}
	}
	got := spoken.String()
	for _, forbidden := range []string{
		"https://", "beamfall.example", "cdn.example", "secret.example", "destination.example",
		"evil.example", "script", "ignored()", "src=",
	} {
		if strings.Contains(strings.ToLower(got), strings.ToLower(forbidden)) {
			t.Fatalf("normalized speech contains %q:\n%s", forbidden, got)
		}
	}
	for _, wanted := range []string{"Intro Beamfall and cover.", "Read with safe words.", "Quoted human text.", "First item", "# Not a heading"} {
		if !strings.Contains(got, wanted) {
			t.Fatalf("normalized speech misses %q:\n%s", wanted, got)
		}
	}
}

func TestNormalizeDocumentMarkdownSetextAndStablePositionalIDs(t *testing.T) {
	source := []byte("Chapter One\n===========\n\nRepeated.\n\nRepeated.\n\nChapter Two\n-----------\n\nDone.\n")
	doc, err := NormalizeDocument(DocumentFormatMarkdown, source, "", DocumentLimits{})
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Sections) != 2 || doc.Sections[0].Level != 1 || doc.Sections[1].Level != 2 {
		t.Fatalf("setext sections = %#v", doc.Sections)
	}
	paragraphs := doc.Sections[0].Paragraphs
	if len(paragraphs) != 2 || paragraphs[0].Text != paragraphs[1].Text {
		t.Fatalf("repeated paragraphs = %#v", paragraphs)
	}
	if paragraphs[0].ID == paragraphs[1].ID {
		t.Fatalf("positional IDs collide: %q", paragraphs[0].ID)
	}
}

func TestNormalizeDocumentMarkdownSuppressesInlineActiveHTML(t *testing.T) {
	source := []byte(`Before <ScRiPt src="https://evil.example/one.js">
secretOne()
</sCrIpT> after.

Keep <STYLE>
.stolen { background: url(https://evil.example/two) }
</style> these words.

Start <object data="https://evil.example/three">
secretTwo
</OBJECT> finish.

Visible <embed title=">" src="https://evil.example/four"> words and <a href="https://evil.example/five?a=>">label</a>.

Do not mistake <scripture>ordinary text</scripture> for an active element.

Tricky <script>hidden</scripture>LEAK<script>nested</script>tail</script> done.

Encoded &lt;ScRiPt&gt;encodedSecret()&lt;/sCrIpT&gt; remains safe.

Math 2 < 3 and a < b > c remains readable.
`)
	doc, err := NormalizeDocument(DocumentFormatMarkdown, source, "", DocumentLimits{})
	if err != nil {
		t.Fatal(err)
	}
	var spoken strings.Builder
	for _, section := range doc.Sections {
		for _, paragraph := range section.Paragraphs {
			spoken.WriteString(paragraph.Text)
			spoken.WriteByte('\n')
		}
	}
	got := spoken.String()
	for _, forbidden := range []string{"evil.example", "secretOne", "secretTwo", "stolen", "background", "src=", "data=", "hidden", "LEAK", "nested", "tail", "encodedSecret", "<script"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("active HTML content contains %q:\n%s", forbidden, got)
		}
	}
	for _, wanted := range []string{"Before", "after.", "Keep", "these words.", "Start", "finish.", "Visible", "words and label.", "ordinary text", "Tricky", "done.", "Encoded", "remains safe.", "Math 2 < 3 and a < b > c remains readable."} {
		if !strings.Contains(got, wanted) {
			t.Fatalf("surrounding text misses %q:\n%s", wanted, got)
		}
	}
}

func TestNormalizeDocumentMarkdownBoundsDeepInlineNesting(t *testing.T) {
	const depth = 10_000
	source := "Before " + strings.Repeat("[", depth) + "label" + strings.Repeat("]", depth) +
		"(https://secret.example/path) after."
	doc, err := NormalizeDocument(DocumentFormatMarkdown, []byte(source), "", DocumentLimits{})
	if err != nil {
		t.Fatal(err)
	}
	got := doc.Sections[0].Paragraphs[0].Text
	if strings.Contains(got, "secret.example") {
		t.Fatalf("deep link destination leaked: %q", got)
	}
	if !strings.Contains(got, "Before") || !strings.Contains(got, "after.") {
		t.Fatalf("surrounding text was lost: %q", got)
	}
}

func TestNormalizeDocumentMarkdownBoundsUnmatchedDelimiterWork(t *testing.T) {
	tests := []struct {
		name   string
		source string
	}{
		{name: "unmatched brackets", source: strings.Repeat("[", 20_000)},
		{name: "unclosed destinations", source: strings.Repeat("[label](", 4_000)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			doc, err := NormalizeDocument(DocumentFormatMarkdown, []byte(test.source), "", DocumentLimits{})
			if !errors.Is(err, ErrDocumentLimit) {
				t.Fatalf("error = %v, want bounded-work refusal", err)
			}
			if !reflect.DeepEqual(doc, Document{}) {
				t.Fatalf("work refusal returned partial Document: %#v", doc)
			}
		})
	}
}

func TestNormalizeDocumentRejectsHostileText(t *testing.T) {
	tests := []struct {
		name   string
		source []byte
		title  string
		want   error
	}{
		{name: "invalid UTF-8", source: []byte{0xff}, want: ErrDocumentInvalidUTF8},
		{name: "NUL", source: []byte("hello\x00world"), want: ErrDocumentBinary},
		{name: "escape control", source: []byte("hello\x1bworld"), want: ErrDocumentBinary},
		{name: "bidi override", source: []byte("hello\u202eworld"), want: ErrDocumentBinary},
		{name: "word joiner", source: []byte("hello\u2060world"), want: ErrDocumentBinary},
		{name: "binary title", source: []byte("hello"), title: "bad\x00title", want: ErrDocumentBinary},
		{name: "empty", source: []byte(" \n\t\n"), want: ErrDocumentEmpty},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := NormalizeDocument(DocumentFormatText, test.source, test.title, DocumentLimits{})
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if !reflect.DeepEqual(got, Document{}) {
				t.Fatalf("failure returned a partial Document: %#v", got)
			}
		})
	}
}

func TestNormalizeDocumentEnforcesEveryLimit(t *testing.T) {
	tests := []struct {
		name   string
		format DocumentFormat
		source string
		limits DocumentLimits
	}{
		{name: "bytes", format: DocumentFormatText, source: "abcd", limits: DocumentLimits{MaxBytes: 3}},
		{name: "characters", format: DocumentFormatText, source: "abcd", limits: DocumentLimits{MaxCharacters: 3}},
		{name: "sections", format: DocumentFormatMarkdown, source: "# One\na\n# Two\nb", limits: DocumentLimits{MaxSections: 1}},
		{name: "paragraphs", format: DocumentFormatText, source: "one\n\ntwo", limits: DocumentLimits{MaxParagraphs: 1}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := NormalizeDocument(test.format, []byte(test.source), "", test.limits)
			if !errors.Is(err, ErrDocumentLimit) {
				t.Fatalf("error = %v, want document limit", err)
			}
			if !reflect.DeepEqual(got, Document{}) {
				t.Fatalf("limit failure returned a partial Document: %#v", got)
			}
		})
	}
}

func TestNormalizeDocumentRejectsInvalidLimitsAndFormat(t *testing.T) {
	if _, err := NormalizeDocument(DocumentFormat("pdf"), []byte{0xff}, "bad\x00title", DocumentLimits{MaxBytes: -1}); !errors.Is(err, ErrDocumentFormat) {
		t.Fatalf("format should fail before unrelated validation, got %v", err)
	}
	if _, err := NormalizeDocument(DocumentFormatText, []byte("text"), "", DocumentLimits{MaxBytes: -1}); !errors.Is(err, ErrDocumentInvalidLimit) {
		t.Fatalf("negative limit error = %v", err)
	}
	if _, err := NormalizeDocument(DocumentFormatText, []byte("text"), "", DocumentLimits{MaxBytes: hardMaxDocumentBytes + 1}); !errors.Is(err, ErrDocumentInvalidLimit) {
		t.Fatalf("over-hard-limit error = %v", err)
	}
	if _, err := NormalizeDocument(DocumentFormat("pdf"), []byte("text"), "", DocumentLimits{}); !errors.Is(err, ErrDocumentFormat) {
		t.Fatalf("format error = %v", err)
	}
}

func TestNormalizeDocumentTitleHasIndependentCeilings(t *testing.T) {
	atCharacterLimit := strings.Repeat("a", maxDocumentTitleCharacters)
	if _, err := NormalizeDocument(DocumentFormatText, []byte("text"), atCharacterLimit, DocumentLimits{MaxBytes: hardMaxDocumentBytes}); err != nil {
		t.Fatalf("title at character limit: %v", err)
	}
	if _, err := NormalizeDocument(DocumentFormatText, []byte("text"), atCharacterLimit+"a", DocumentLimits{MaxBytes: hardMaxDocumentBytes}); !errors.Is(err, ErrDocumentLimit) {
		t.Fatalf("title above character limit error = %v", err)
	}
	atByteLimit := strings.Repeat("\U0001f642", maxDocumentTitleCharacters)
	if len(atByteLimit) != maxDocumentTitleBytes {
		t.Fatalf("test title bytes = %d", len(atByteLimit))
	}
	if _, err := NormalizeDocument(DocumentFormatText, []byte("text"), atByteLimit, DocumentLimits{MaxBytes: hardMaxDocumentBytes}); err != nil {
		t.Fatalf("title at byte limit: %v", err)
	}
	if _, err := NormalizeDocument(DocumentFormatText, []byte("text"), atByteLimit+"a", DocumentLimits{MaxBytes: hardMaxDocumentBytes}); !errors.Is(err, ErrDocumentLimit) {
		t.Fatalf("title above byte limit error = %v", err)
	}
}

func BenchmarkNormalizeDocumentMarkdown(b *testing.B) {
	var source strings.Builder
	for i := 0; i < 100; i++ {
		source.WriteString("# Chapter\n\nA paragraph with [a label](https://example.test/path) and ordinary text.\n\n")
	}
	input := []byte(source.String())
	b.ReportAllocs()
	b.SetBytes(int64(len(input)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := NormalizeDocument(DocumentFormatMarkdown, input, "Book", DocumentLimits{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkNormalizeDocumentMarkdownDeepInlineNesting(b *testing.B) {
	const depth = 10_000
	input := []byte(strings.Repeat("[", depth) + "label" + strings.Repeat("]", depth) + "(https://example.test)")
	b.ReportAllocs()
	b.SetBytes(int64(len(input)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := NormalizeDocument(DocumentFormatMarkdown, input, "Book", DocumentLimits{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkNormalizeDocumentMarkdownUnmatchedDelimiters(b *testing.B) {
	input := []byte(strings.Repeat("[", 20_000))
	b.ReportAllocs()
	b.SetBytes(int64(len(input)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := NormalizeDocument(DocumentFormatMarkdown, input, "Book", DocumentLimits{}); !errors.Is(err, ErrDocumentLimit) {
			b.Fatalf("error = %v, want bounded-work refusal", err)
		}
	}
}

func TestNormalizeDocumentMarkdownCodeFenceBeforeScriptStrip(t *testing.T) {
	source := "```html\n<script>\n```\nProse after fence.\n<script>\n```\nhidden\n```\n</script>"
	doc, err := NormalizeDocument(DocumentFormatMarkdown, []byte(source), "Book", DocumentLimits{})
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, sec := range doc.Sections {
		for _, p := range sec.Paragraphs {
			all.WriteString(p.Text)
			all.WriteByte('\n')
		}
	}
	if !strings.Contains(all.String(), "Prose after fence.") || strings.Contains(all.String(), "hidden") {
		t.Fatalf("prose after fenced <script> was lost: %q", all.String())
	}
}
