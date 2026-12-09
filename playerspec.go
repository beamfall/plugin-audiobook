package audiobook

import sdk "github.com/beamfall/plugin-sdk"

// playerSpecs declares how the player presents a book (ADR-0246): the
// audio-long-form host preset, with the sleep timer able to stop at the end
// of the chapter and next/previous commands (media keys, headset) moving by
// chapter. Both match the preset today; the spec states them so a preset
// change cannot take them away from books. It selects every play.
func playerSpecs() []sdk.PlayerSpec {
	return []sdk.PlayerSpec{{
		SchemaVersion:        sdk.PlayerSpecSchemaVersion,
		ID:                   "book",
		Extends:              "audio-long-form",
		RequiredCapabilities: []string{},
		Inputs:               &sdk.PlayerSpecInputs{NextPrevious: "chapter"},
		PlaybackOptions: &sdk.PlayerSpecPlaybackOptions{
			SleepTimer: &sdk.PlayerSpecSleepTimerOption{EndOfChapter: boolPtr(true)},
		},
	}}
}
