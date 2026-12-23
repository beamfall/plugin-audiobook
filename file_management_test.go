package audiobook

import (
	"testing"

	sdk "github.com/beamfall/plugin-sdk"
	"github.com/beamfall/plugin-sdk/filetemplate"
	"github.com/beamfall/plugin-sdk/sdktest"
)

func TestFileManagementConformance(t *testing.T) {
	bundle := Bundle()
	if err := sdk.ValidateBundle(bundle); err != nil {
		t.Fatalf("sdk.ValidateBundle: %v", err)
	}

	sdktest.RunFileManagementConformance(t, bundle, []sdktest.FileManagementFixture{
		{
			Name:     "series-aware full context with fractional sequence and narrator",
			PresetID: "series-aware",
			Context: filetemplate.Context{
				Title:       "Edgedancer",
				Year:        "2016",
				PartOrdinal: "1",
				Ext:         "m4b",
				MediaFields: map[string]string{
					"narrator": "Kate Reading",
				},
				Relations: map[string]filetemplate.RelationValue{
					RelationCreditedOn: {Title: "Brandon Sanderson"},
					RelationContainsBook: {
						Title: "The Stormlight Archive",
						Attrs: map[string]string{AttributeSequence: "2.5"},
					},
				},
			},
			WantPath: "Brandon Sanderson/The Stormlight Archive/02.5 - Edgedancer (2016) - Kate Reading/Edgedancer - Part 01.m4b",
		},
		{
			Name:     "series-aware standalone book collapses series and part",
			PresetID: "series-aware",
			Context: filetemplate.Context{
				Title: "Project Hail Mary",
				Year:  "2021",
				Ext:   "m4b",
				MediaFields: map[string]string{
					"narrator": "Ray Porter",
				},
				Relations: map[string]filetemplate.RelationValue{
					RelationCreditedOn: {Title: "Andy Weir"},
				},
			},
			WantPath: "Andy Weir/Project Hail Mary (2021) - Ray Porter/Project Hail Mary.m4b",
		},
		{
			Name:     "series-aware missing author uses fallback",
			PresetID: "series-aware",
			Context: filetemplate.Context{
				Title: "Unattributed Work",
				Ext:   "mp3",
			},
			WantPath: "Unknown Author/Unattributed Work/Unattributed Work.mp3",
		},
		{
			Name:     "flat-author-title multi-part book",
			PresetID: "flat-author-title",
			Context: filetemplate.Context{
				Title:       "Dune: Messiah",
				Year:        "1969",
				PartOrdinal: "3",
				Ext:         "mp3",
				Relations: map[string]filetemplate.RelationValue{
					RelationCreditedOn: {Title: "Frank Herbert"},
				},
			},
			WantPath: "Frank Herbert/Dune - Messiah (1969)/Dune - Messiah - Part 03.mp3",
		},
		{
			Name:     "flat-author-title missing required title",
			PresetID: "flat-author-title",
			Context: filetemplate.Context{
				Ext: "m4b",
				Relations: map[string]filetemplate.RelationValue{
					RelationCreditedOn: {Title: "Frank Herbert"},
				},
			},
			WantPath:            "Frank Herbert/.m4b",
			WantMissingRequired: true,
		},
	})
}

func TestMetadataJSONSeriesSequenceRoundTrip(t *testing.T) {
	cases := []struct {
		name         string
		raw          string
		wantSeries   string
		wantSequence string
	}{
		{
			name:         "fractional string seriesSequence",
			raw:          `{"title":"Edgedancer","series":"The Stormlight Archive","seriesSequence":"2.5"}`,
			wantSeries:   "The Stormlight Archive",
			wantSequence: "2.5",
		},
		{
			name:         "numeric seriesSequence with series list",
			raw:          `{"title":"Oathbringer","series":["The Stormlight Archive"],"seriesSequence":3}`,
			wantSeries:   "The Stormlight Archive",
			wantSequence: "3",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseMetadataJSON([]byte(tc.raw))
			if err != nil {
				t.Fatalf("parseMetadataJSON: %v", err)
			}
			if len(got.series) != 1 {
				t.Fatalf("series count = %d, want 1 (%+v)", len(got.series), got.series)
			}
			if got.series[0].name != tc.wantSeries || got.series[0].sequence != tc.wantSequence {
				t.Fatalf("series[0] = %+v, want {name:%q sequence:%q}", got.series[0], tc.wantSeries, tc.wantSequence)
			}
		})
	}
}
