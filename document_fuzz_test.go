package audiobook

import (
	"reflect"
	"testing"
)

func FuzzNormalizeDocumentText(f *testing.F) {
	f.Add([]byte("First paragraph.\n\nSecond paragraph."), "Title")
	f.Add([]byte{0xff, 0x00, 0x1b}, "")
	f.Fuzz(func(t *testing.T, source []byte, title string) {
		if len(source) > 64<<10 || len(title) > 4<<10 {
			t.Skip()
		}
		limits := DocumentLimits{MaxBytes: 64 << 10, MaxCharacters: 64 << 10, MaxSections: 64, MaxParagraphs: 1_024}
		first, firstErr := NormalizeDocument(DocumentFormatText, source, title, limits)
		second, secondErr := NormalizeDocument(DocumentFormatText, source, title, limits)
		if (firstErr == nil) != (secondErr == nil) {
			t.Fatalf("non-deterministic errors: %v / %v", firstErr, secondErr)
		}
		if firstErr == nil && !reflect.DeepEqual(first, second) {
			t.Fatalf("non-deterministic Documents: %#v / %#v", first, second)
		}
	})
}

func FuzzNormalizeDocumentMarkdown(f *testing.F) {
	f.Add([]byte("# Chapter\n\nText with [label](https://example.test)."), "")
	f.Add([]byte("<script>bad()</script>\n\n~~~\n# inert\n~~~"), "Title")
	f.Fuzz(func(t *testing.T, source []byte, title string) {
		if len(source) > 64<<10 || len(title) > 4<<10 {
			t.Skip()
		}
		limits := DocumentLimits{MaxBytes: 64 << 10, MaxCharacters: 64 << 10, MaxSections: 256, MaxParagraphs: 2_048}
		first, firstErr := NormalizeDocument(DocumentFormatMarkdown, source, title, limits)
		second, secondErr := NormalizeDocument(DocumentFormatMarkdown, source, title, limits)
		if (firstErr == nil) != (secondErr == nil) {
			t.Fatalf("non-deterministic errors: %v / %v", firstErr, secondErr)
		}
		if firstErr == nil && !reflect.DeepEqual(first, second) {
			t.Fatalf("non-deterministic Documents: %#v / %#v", first, second)
		}
	})
}
