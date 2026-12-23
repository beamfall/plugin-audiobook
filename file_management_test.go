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
