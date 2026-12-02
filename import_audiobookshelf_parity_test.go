package audiobook

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Fuzzing the streaming importer against ParseAudiobookshelfExport found two
// documents the two read differently: object keys that differ only in case
// (encoding/json matches them, the token walk did not) and repeated keys
// (encoding/json keeps the last, the token walk read every one).

func writeAudiobookshelfFixture(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "export.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAudiobookshelfStreamMatchesParseForKeysDifferingInCase(t *testing.T) {
	for _, body := range []string{
		`{"LibraryItems":[{"id":"b","path":"/b.m4b"}],"MediaProgress":[{"libraryItemId":"b","currentTime":1,"duration":2}]}`,
		`{"USER":{"MEDIAPROGRESS":[{"libraryItemId":"b","currentTime":1,"duration":2}]},"Items":[{"id":"b","path":"/b.m4b"}]}`,
		`{"Users":[{"mediaprogress":[{"libraryItemId":"b","currentTime":1,"duration":2}]}]}`,
		`{"mediaProgress":[],"user":{"mediaProgress":null},"users":[{}, {"mediaProgress":[{"libraryItemId":"b"}]}]}`,
	} {
		source := NewAudiobookshelfSource(writeAudiobookshelfFixture(t, body))
		want, err := ParseAudiobookshelfExport(strings.NewReader(body))
		if err != nil || len(want) != 1 {
			t.Fatalf("%s: ParseAudiobookshelfExport = %v, %v; want one item", body, want, err)
		}
		got, err := collectAudiobookshelfStream(source)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: stream = %#v, %v; want %#v", body, got, err, want)
		}
	}
}

func TestAudiobookshelfRejectsMixedProgressSectionsBeforeEmitting(t *testing.T) {
	for name, body := range map[string]string{
		"top-level and single user": `{"mediaProgress":[{"path":"/a.m4b"}],"user":{"mediaProgress":[{"path":"/b.m4b"}]}}`,
		"top-level and listed user": `{"users":[{"mediaProgress":[{"path":"/b.m4b"}]}],"mediaProgress":[{"path":"/a.m4b"}]}`,
		"single and listed users":   `{"user":{"mediaProgress":[{"path":"/a.m4b"}]},"users":[{"mediaProgress":[{"path":"/b.m4b"}]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if items, err := ParseAudiobookshelfExport(strings.NewReader(body)); !errors.Is(err, errAudiobookshelfMultipleProgressSources) || len(items) != 0 {
				t.Errorf("ParseAudiobookshelfExport = %d items, %v; want no items and a multiple-source error", len(items), err)
			}
			source := NewAudiobookshelfSource(writeAudiobookshelfFixture(t, body))
			if items, err := collectAudiobookshelfStream(source); !errors.Is(err, errAudiobookshelfMultipleProgressSources) || len(items) != 0 {
				t.Errorf("stream = %d items, %v; want no items and a multiple-source error", len(items), err)
			}
		})
	}
}

func TestAudiobookshelfStreamRejectsRepeatedKeys(t *testing.T) {
	progress := `[{"libraryItemId":"b","currentTime":1,"duration":2}]`
	for name, body := range map[string]string{
		"top-level mediaProgress": `{"mediaProgress":` + progress + `,"MediaProgress":` + progress + `}`,
		"libraryItems":            `{"libraryItems":[],"libraryItems":[{"id":"b","path":"/b"}],"mediaProgress":` + progress + `}`,
		"items":                   `{"items":[],"items":[],"mediaProgress":` + progress + `}`,
		"users":                   `{"users":[],"users":[]}`,
		"user":                    `{"user":{"mediaProgress":[]},"user":{"mediaProgress":` + progress + `}}`,
		"user mediaProgress":      `{"user":{"mediaProgress":[],"mediaProgress":` + progress + `}}`,
		"users[] mediaProgress":   `{"users":[{"mediaProgress":[],"mediaProgress":` + progress + `}]}`,
	} {
		source := NewAudiobookshelfSource(writeAudiobookshelfFixture(t, body))
		if got, err := collectAudiobookshelfStream(source); !errors.Is(err, errAudiobookshelfDuplicateKey) {
			t.Fatalf("%s: stream = %#v, %v; want errAudiobookshelfDuplicateKey", name, got, err)
		}
	}
}

func TestAudiobookshelfFieldIgnoresCase(t *testing.T) {
	if got := audiobookshelfField("LIBRARYitems", "items", "libraryItems"); got != "libraryItems" {
		t.Fatalf("audiobookshelfField = %q, want libraryItems", got)
	}
	if got := audiobookshelfField(nil, "items"); got != "" {
		t.Fatalf("audiobookshelfField(nil) = %q, want none", got)
	}
}
