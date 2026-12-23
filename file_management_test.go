package audiobook

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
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
			WantPath: "Brandon Sanderson/The Stormlight Archive/02.5 - Edgedancer (2016) (Read by Kate Reading)/Edgedancer - Part 01.m4b",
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
			WantPath: "Andy Weir/Project Hail Mary (2021) (Read by Ray Porter)/Project Hail Mary.m4b",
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

func TestDefaultPresetUntaggedFolder(t *testing.T) {
	for _, preset := range Bundle().FileManagement.Presets {
		if !preset.Default {
			continue
		}
		tmpl, err := filetemplate.Parse(preset.Template)
		if err != nil {
			t.Fatal(err)
		}
		ctx := filetemplate.Context{
			Title: "Dune Messiah", Year: "1969", Ext: "m4b",
			MediaFields: map[string]string{"narrator": "Scott Brick"},
			Relations:   map[string]filetemplate.RelationValue{RelationCreditedOn: {Title: "Frank Herbert"}},
		}
		path := tmpl.Render(ctx).Path
		dir := filepath.Dir(path)
		got := parseFolderName(filepath.Base(dir), "", filepath.Base(filepath.Dir(dir)))
		if got.Title != ctx.Title || got.Year != 1969 || !slices.Equal(got.Narrators, []string{"Scott Brick"}) {
			t.Fatalf("parsed %q as %+v", path, got)
		}
		return
	}
	t.Fatal("missing default preset")
}

func TestSidecarWritebackTextFields(t *testing.T) {
	fields := map[string]string{"subtitle": "The Second Book", "asin": "B012345678", "language": "en"}
	doc := make(map[string]string)
	var opf strings.Builder
	opf.WriteString(`<package><metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">`)
	for _, mapping := range Bundle().FileManagement.TagWriteback.FieldMappings {
		name, media := strings.CutPrefix(mapping.Source, "media.")
		value, ok := fields[name]
		if !media || !ok {
			continue
		}
		doc[mapping.FormatKeys["json-sidecar"]] = value
		switch key := mapping.FormatKeys["opf-sidecar"]; key {
		case "calibre:subtitle":
			opf.WriteString(`<meta name="` + key + `" content="` + value + `"/>`)
		case "dc:identifier[ASIN]":
			opf.WriteString(`<dc:identifier opf:scheme="ASIN">` + value + `</dc:identifier>`)
		case "dc:language":
			opf.WriteString(`<dc:language>` + value + `</dc:language>`)
		default:
			t.Fatalf("unexpected OPF key %q", key)
		}
	}
	opf.WriteString(`</metadata></package>`)
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{sidecarMetadataJSON: string(data), sidecarMetadataOPF: opf.String()} {
		got := LocalSidecar(writeSidecarFiles(t, map[string]string{file: body}))
		for name, want := range fields {
			if value := sidecarField(t, got, name); value != want {
				t.Errorf("%s %s = %q, want %q", file, name, value, want)
			}
		}
	}
	got := LocalSidecar(writeSidecarFiles(t, map[string]string{
		sidecarMetadataJSON: `{"subtitle":" Revised ","asin":"B098765432","language":" "}`,
		sidecarMetadataOPF:  opf.String(),
	}))
	for name, want := range map[string]string{"subtitle": "Revised", "asin": "B098765432", "language": "en"} {
		if value := sidecarField(t, got, name); value != want {
			t.Errorf("merged %s = %q, want %q", name, value, want)
		}
	}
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
