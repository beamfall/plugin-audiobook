package audiobook

import sdk "github.com/beamfall/plugin-sdk"

// bookSkipSeconds is a book's skip back and forward: 30 seconds both ways,
// the step a listener uses to catch a missed sentence or pass an aside.
const bookSkipSeconds = 30

// playerSpecs declares how the player presents a book (ADR-0246): the
// audio-long-form host preset with a chapter transport (previous chapter,
// back 30 s, play/pause, forward 30 s, next chapter), the sleep timer able to
// stop at the end of the chapter and next/previous commands (media keys,
// headset) moving by chapter. The clients render the book transport from
// this spec instead of branching on the media kind (CORE-3929). The sleep
// timer and next/previous match the preset today; the spec states them so a
// preset change cannot take them away from books. It selects every play.
func playerSpecs() []sdk.PlayerSpec {
	return []sdk.PlayerSpec{{
		SchemaVersion:        sdk.PlayerSpecSchemaVersion,
		ID:                   "book",
		Extends:              "audio-long-form",
		RequiredCapabilities: []string{},
		Transport: &sdk.PlayerSpecTransport{
			Primary: []string{"previous-chapter", "skip-back", "play-pause", "skip-forward", "next-chapter"},
		},
		Skip:   &sdk.PlayerSpecSkip{Back: intPtr(bookSkipSeconds), Forward: intPtr(bookSkipSeconds)},
		Inputs: &sdk.PlayerSpecInputs{NextPrevious: "chapter"},
		PlaybackOptions: &sdk.PlayerSpecPlaybackOptions{
			SleepTimer: &sdk.PlayerSpecSleepTimerOption{EndOfChapter: boolPtr(true)},
		},
	}}
}
