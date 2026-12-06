package audiobook

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/beamfall/plugin-sdk"
)

func TestAudiobookshelfImportRejectsSymlinksAndSpecialPaths(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "export.json")
	if err := os.WriteFile(target, []byte(`[]`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "export-link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	for _, path := range []string{link, dir} {
		source := audiobookshelfSource{path: path}
		if err := source.Stream(context.Background(), "", func(context.Context, []sdk.ForeignItem, string) error {
			return nil
		}); !errors.Is(err, errAudiobookshelfUnsafeFile) {
			t.Errorf("Stream(%q) error = %v, want unsafe-file error", path, err)
		}
	}
}

func TestAudiobookshelfImportRejectsOversizedRegularFileBeforeParsing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized.json")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxAudiobookshelfExportBytes + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	source := audiobookshelfSource{path: path}
	if err := source.Stream(context.Background(), "", func(context.Context, []sdk.ForeignItem, string) error {
		return nil
	}); !errors.Is(err, errAudiobookshelfExportTooLarge) {
		t.Fatalf("Stream error = %v, want oversized-export error", err)
	}
}

func TestAudiobookshelfImportCreatesNoTemporaryArtifacts(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	source := audiobookshelfSource{path: writeAudiobookshelfFixture(t, `[{"path":"/book.m4b"}]`)}
	if _, err := collectAudiobookshelfStream(source); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(temp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("import left temporary artifacts: %v", entries)
	}
}

func TestAudiobookshelfImportRejectsConflictingCrossLibraryPathsBeforeEmission(t *testing.T) {
	body := `{
		"libraryItems":[{"id":"shared","path":"/library-a/book.m4b"}],
		"items":[{"id":"shared","path":"/library-b/book.m4b"}],
		"mediaProgress":[{"libraryItemId":"shared","currentTime":1}]
	}`
	source := audiobookshelfSource{path: writeAudiobookshelfFixture(t, body)}
	emitted := 0
	err := source.Stream(context.Background(), "", func(_ context.Context, page []sdk.ForeignItem, _ string) error {
		emitted += len(page)
		return nil
	})
	if !errors.Is(err, errAudiobookshelfConflictingPath) || emitted != 0 {
		t.Fatalf("Stream emitted %d, error = %v; want zero and conflicting-path error", emitted, err)
	}
	if items, err := ParseAudiobookshelfExport(strings.NewReader(body)); !errors.Is(err, errAudiobookshelfConflictingPath) || len(items) != 0 {
		t.Fatalf("Parse = %d items, %v; want zero and conflicting-path error", len(items), err)
	}
}

func TestAudiobookshelfImportRejectsProgressIdentityPathSubstitution(t *testing.T) {
	for name, body := range map[string]string{
		"mapping versus progress": `{
			"items":[{"id":"shared","path":"/library-a/book.m4b"}],
			"mediaProgress":[{"libraryItemId":"shared","path":"/library-b/book.m4b"}]
		}`,
		"progress rows": `[
			{"libraryItemId":"shared","path":"/library-a/book.m4b"},
			{"libraryItemId":"shared","path":"/library-b/book.m4b"}
		]`,
	} {
		t.Run(name, func(t *testing.T) {
			source := audiobookshelfSource{path: writeAudiobookshelfFixture(t, body)}
			if _, err := collectAudiobookshelfStream(source); !errors.Is(err, errAudiobookshelfConflictingPath) {
				t.Fatalf("Stream error = %v, want conflicting-path error", err)
			}
			if items, err := ParseAudiobookshelfExport(strings.NewReader(body)); !errors.Is(err, errAudiobookshelfConflictingPath) || len(items) != 0 {
				t.Fatalf("Parse = %d items, %v; want zero and conflicting-path error", len(items), err)
			}
		})
	}
}

func TestAudiobookshelfImportRejectsTraversalControlsAndOversizedIdentity(t *testing.T) {
	tests := []audiobookshelfProgress{
		{LibraryItemID: "book", Path: "../outside.m4b"},
		{LibraryItemID: "book", Path: `library\..\outside.m4b`},
		{LibraryItemID: "book", Path: "/library/bad\x00name.m4b"},
		{LibraryItemID: strings.Repeat("i", maxAudiobookshelfIDBytes+1), Path: "/library/book.m4b"},
		{LibraryItemID: "book", Path: "/" + strings.Repeat("p", maxAudiobookshelfPathBytes)},
	}
	for index, progress := range tests {
		body, err := json.Marshal([]audiobookshelfProgress{progress})
		if err != nil {
			t.Fatal(err)
		}
		source := audiobookshelfSource{path: writeAudiobookshelfFixture(t, string(body))}
		if err := source.Stream(context.Background(), "", func(context.Context, []sdk.ForeignItem, string) error {
			return nil
		}); !errors.Is(err, errAudiobookshelfLimit) {
			t.Errorf("case %d error = %v, want ingestion-limit error", index, err)
		}
	}
}

func TestAudiobookshelfImportRejectsJSONNestingAndRecordBombs(t *testing.T) {
	nesting := `{"ignored":` + strings.Repeat("[", maxAudiobookshelfJSONDepth+1) + `0` +
		strings.Repeat("]", maxAudiobookshelfJSONDepth+1) + `}`
	for name, body := range map[string]string{
		"nesting": nesting,
		"records": `[` + strings.Repeat(`{"path":"/book.m4b"},`, maxAudiobookshelfRecords) +
			`{"path":"/book.m4b"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			source := audiobookshelfSource{path: writeAudiobookshelfFixture(t, body)}
			emitted := 0
			err := source.Stream(context.Background(), "", func(_ context.Context, page []sdk.ForeignItem, _ string) error {
				emitted += len(page)
				return nil
			})
			if !errors.Is(err, errAudiobookshelfLimit) || emitted != 0 {
				t.Fatalf("Stream emitted %d, error = %v; want zero and ingestion-limit error", emitted, err)
			}
		})
	}
}

func TestAudiobookshelfCompatibilityItemsUsesStrictStreamingBoundary(t *testing.T) {
	body := `{"mediaProgress":[{"path":"/first.m4b"}],"mediaProgress":[{"path":"/second.m4b"}]}`
	source := audiobookshelfSource{path: writeAudiobookshelfFixture(t, body)}
	items, err := source.Items(context.Background())
	if !errors.Is(err, errAudiobookshelfDuplicateKey) || len(items) != 0 {
		t.Fatalf("Items = %#v, %v; want no items and duplicate-key error", items, err)
	}
}

func TestAudiobookshelfUnknownJSONSkipObservesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	reader := &cancelAfterReader{
		data:   []byte(`[` + strings.Repeat(`{"ignored":0},`, 10_000) + `{}` + `]`),
		after:  256,
		cancel: cancel,
	}
	err := skipAudiobookshelfJSONValue(ctx, json.NewDecoder(reader))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("skip error = %v, want context.Canceled", err)
	}
}

func TestAudiobookshelfUnknownScalarSkipFailsBeforeReadingWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	reader := &countingReader{reader: strings.NewReader(`"untrusted"`)}
	err := skipAudiobookshelfJSONValue(ctx, json.NewDecoder(reader))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("skip error = %v, want context.Canceled", err)
	}
	if reader.reads != 0 {
		t.Fatalf("canceled skip performed %d read(s), want zero", reader.reads)
	}
}

type countingReader struct {
	reader io.Reader
	reads  int
}

func (r *countingReader) Read(p []byte) (int, error) {
	r.reads++
	return r.reader.Read(p)
}

type cancelAfterReader struct {
	data   []byte
	offset int
	after  int
	cancel context.CancelFunc
}

func (r *cancelAfterReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.offset >= len(r.data) {
		return 0, io.EOF
	}
	if r.offset >= r.after {
		r.cancel()
	}
	p[0] = r.data[r.offset]
	r.offset++
	return 1, nil
}
