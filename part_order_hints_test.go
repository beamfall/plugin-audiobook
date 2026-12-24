package audiobook

import (
	"os"
	"path/filepath"
	"testing"

	sdk "github.com/beamfall/plugin-sdk"
)

// A partly tagged folder keeps the order its file names give.
func TestPartialTrackTagsKeepFileOrder(t *testing.T) {
	const dir = "/lib/Frank Herbert/Dune"
	intro, opening, ending := dir+"/01 Intro.mp3", dir+"/02 Dune Tape 1 Opening.mp3", dir+"/03 Dune Tape 1 Ending.mp3"
	parts, _, ok := New().ParseDirectory(dir, map[string]sdk.ParseProbe{
		intro:   {},
		opening: {Tags: map[string]string{"track": "2"}},
		ending:  {Tags: map[string]string{"track": "3"}},
	}, false)
	if !ok || parts[intro].Index != 1 || parts[opening].Index != 2 || parts[ending].Index != 3 {
		t.Errorf("order: intro %d, opening %d, ending %d (ok %v), want 1, 2, 3",
			parts[intro].Index, parts[opening].Index, parts[ending].Index, ok)
	}
}

// An unnumbered file keeps its own track tag beside numbered names.
func TestUnnumberedFileKeepsTrackTag(t *testing.T) {
	const dir = "/lib/Frank Herbert/Dune"
	first, second, credits := dir+"/01 The Tape 3 Secret.mp3", dir+"/02 The Tape 2 Secret.mp3", dir+"/Credits.mp3"
	parts, _, ok := New().ParseDirectory(dir, map[string]sdk.ParseProbe{
		first: {}, second: {}, credits: {Tags: map[string]string{"track": "3"}},
	}, false)
	if !ok || parts[first].Index != 1 || parts[second].Index != 2 || parts[credits].Index != 3 {
		t.Errorf("order: %d, %d, credits %d (ok %v), want 1, 2, 3",
			parts[first].Index, parts[second].Index, parts[credits].Index, ok)
	}
}

// Two recordings of one title can share an abridgement label; the title
// folder's sidecar describes neither for certain.
func TestSameLabelEditionsIgnoreOuterSidecar(t *testing.T) {
	title := filepath.Join(t.TempDir(), "Author", "Dune")
	first, second := filepath.Join(title, "Dune (Unabridged) {Scott Brick}"), filepath.Join(title, "Dune (Unabridged) {Simon Vance}")
	for path, body := range map[string]string{
		filepath.Join(title, sidecarMetadataJSON): `{"title":"Outer"}`,
		filepath.Join(first, "01.mp3"):            "",
		filepath.Join(second, "01.mp3"):           "",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, book := range []string{first, second} {
		if got := LocalSidecar(filepath.Join(book, "01.mp3")); got.Signature != "" {
			t.Errorf("%s: %+v, want no sidecar", filepath.Base(book), got)
		}
	}
}

// A part's own tags outrank the folder's shared ones as scoring hints.
func TestPartHintsKeepOwnNarrator(t *testing.T) {
	const dir = "/lib/Frank Herbert/Dune"
	one, two, three := dir+"/01.mp3", dir+"/02.mp3", dir+"/03.mp3"
	tags := func(narrator string) sdk.ParseProbe {
		probe := sdk.ParseProbe{Tags: map[string]string{"album": "Dune", "artist": "Frank Herbert"}}
		if narrator != "" {
			probe.Tags["narrator"] = narrator
		}
		return probe
	}
	parts, _, ok := New().ParseDirectory(dir, map[string]sdk.ParseProbe{
		one: tags("Scott Brick"), two: tags("Simon Vance"), three: tags(""),
	}, false)
	for path, want := range map[string]string{one: "Scott Brick", two: "Simon Vance", three: "Scott Brick"} {
		if got := parts[path].Hints["narrator"]; !ok || got != want {
			t.Errorf("%s: narrator hint %q (ok %v), want %q", filepath.Base(path), got, ok, want)
		}
	}
}
