package audiobook_test

import (
	"encoding/json"
	"reflect"
	"testing"

	audiobook "github.com/beamfall/plugin-audiobook"
	sdk "github.com/beamfall/plugin-sdk"
)

// TestBundlePlayerSpecs pins the Player Specs the bundle declares
// (ADR-0246) and requires them to validate with no diagnostics at all,
// warnings included, against the bundle's own kinds, classes and actions.
func TestBundlePlayerSpecs(t *testing.T) {
	b := audiobook.Bundle()
	ctx := sdk.PlayerSpecContext{MediaClasses: b.MediaClasses}
	for _, kind := range b.EntityKinds {
		ctx.EntityKinds = append(ctx.EntityKinds, kind.Name)
	}
	for _, action := range b.Actions {
		ctx.Actions = append(ctx.Actions, action.ID)
	}
	raws := make([]json.RawMessage, 0, len(b.PlayerSpecs))
	for _, spec := range b.PlayerSpecs {
		if spec.SchemaVersion != sdk.PlayerSpecSchemaVersion {
			t.Errorf("spec %q schemaVersion = %d, want %d", spec.ID, spec.SchemaVersion, sdk.PlayerSpecSchemaVersion)
		}
		raw, err := json.Marshal(spec)
		if err != nil {
			t.Fatalf("marshal spec %q: %v", spec.ID, err)
		}
		raws = append(raws, raw)
	}
	accepted, diags := sdk.ValidatePlayerSpecs(raws, ctx)
	if len(diags) != 0 {
		t.Fatalf("ValidatePlayerSpecs diagnostics = %+v, want none", diags)
	}
	if want := []string{"book"}; !reflect.DeepEqual(accepted, want) {
		t.Fatalf("accepted Player Specs = %v, want %v", accepted, want)
	}
}

// TestBookPlayerSpecTransport pins the book transport the clients render
// instead of a media-kind branch (CORE-3929): chapter steps around 30-second
// skips and play/pause.
func TestBookPlayerSpecTransport(t *testing.T) {
	specs := audiobook.Bundle().PlayerSpecs
	if len(specs) != 1 {
		t.Fatalf("Player Specs = %d, want 1", len(specs))
	}
	book := specs[0]
	wantPrimary := []string{"previous-chapter", "skip-back", "play-pause", "skip-forward", "next-chapter"}
	if book.Transport == nil || !reflect.DeepEqual(book.Transport.Primary, wantPrimary) {
		t.Fatalf("book transport = %+v, want primary %v", book.Transport, wantPrimary)
	}
	if book.Skip == nil || book.Skip.Back == nil || book.Skip.Forward == nil ||
		*book.Skip.Back != 30 || *book.Skip.Forward != 30 {
		t.Fatalf("book skip = %+v, want 30 back and 30 forward", book.Skip)
	}
	if book.PlaybackOptions == nil || book.PlaybackOptions.Speed == nil {
		t.Fatalf("book playbackOptions.speed = nil")
	}
	speed := book.PlaybackOptions.Speed
	if speed.Offered == nil || !*speed.Offered || speed.Default == nil || *speed.Default != 1 ||
		speed.Remember != "per-item" || !reflect.DeepEqual(speed.Steps, []float64{0.75, 1, 1.25, 1.5, 1.75, 2}) {
		t.Fatalf("book playbackOptions.speed = %+v", speed)
	}
	if book.PlaybackOptions.TrimSilence == nil || book.PlaybackOptions.TrimSilence.Offered == nil || !*book.PlaybackOptions.TrimSilence.Offered {
		t.Fatalf("book playbackOptions.trim-silence = %+v, want offered=true", book.PlaybackOptions.TrimSilence)
	}
	sleep := book.PlaybackOptions.SleepTimer
	if sleep == nil || sleep.Offered == nil || !*sleep.Offered ||
		!reflect.DeepEqual(sleep.PresetsMinutes, []int{5, 15, 30, 45, 60}) ||
		sleep.EndOfItem == nil || !*sleep.EndOfItem ||
		sleep.EndOfChapter == nil || !*sleep.EndOfChapter {
		t.Fatalf("book playbackOptions.sleep-timer = %+v", sleep)
	}
	if book.Markers == nil || book.Markers.Intro != "offer-skip" || book.Markers.Recap != "none" ||
		book.Markers.Credits != "none" || book.Markers.Ad != "none" {
		t.Fatalf("book markers = %+v", book.Markers)
	}
}
