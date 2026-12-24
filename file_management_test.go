package audiobook

import (
	"encoding/json"
	"os"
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
					"author":   "Brandon Sanderson",
					"narrator": "Kate Reading",
				},
				Relations: map[string]filetemplate.RelationValue{
					RelationContainsBook: {
						Title: "The Stormlight Archive",
						Attrs: map[string]string{AttributeSequence: "2.5"},
					},
				},
			},
			WantPath: "Brandon Sanderson/Series - The Stormlight Archive/02.5 - Brandon Sanderson - Edgedancer (2016) (Read by Kate Reading)/Edgedancer - Part 01.m4b",
		},
		{
			Name:     "series-aware standalone book collapses series and part",
			PresetID: "series-aware",
			Context: filetemplate.Context{
				Title: "Project Hail Mary",
				Year:  "2021",
				Ext:   "m4b",
				MediaFields: map[string]string{
					"author":   "Andy Weir",
					"narrator": "Ray Porter",
				},
			},
			WantPath: "Andy Weir/Andy Weir - Project Hail Mary (2021) (Read by Ray Porter)/Project Hail Mary.m4b",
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
				MediaFields: map[string]string{"author": "Frank Herbert"},
			},
			WantPath: "Frank Herbert/Frank Herbert - Dune - Messiah (1969)/Dune - Messiah - Part 03.mp3",
		},
		{
			Name:     "flat-author-title missing required title",
			PresetID: "flat-author-title",
			Context: filetemplate.Context{
				Ext:         "m4b",
				MediaFields: map[string]string{"author": "Frank Herbert"},
			},
			WantPath:            "Frank Herbert/Frank Herbert -/.m4b",
			WantMissingRequired: true,
		},
	})
}

func TestFolderRulesCoverEveryOPF(t *testing.T) {
	var patterns []string
	for _, rule := range Bundle().FileManagement.CompanionSidecars {
		if rule.MatchMode == "folder-fixed" {
			patterns = append(patterns, rule.FixedNames...)
		}
	}
	for _, name := range []string{sidecarMetadataOPF, "book.opf", "dune messiah.opf"} {
		if !slices.ContainsFunc(patterns, func(pattern string) bool {
			ok, err := filepath.Match(pattern, name)
			return err == nil && ok
		}) {
			t.Errorf("no folder rule matches %q in %q", name, patterns)
		}
	}
}

func TestPresetAuthorRoleRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tags   map[string]string
		author string
	}{
		{"narrator only", map[string]string{"narrator": "Scott Brick"}, ""},
		{"translator only", map[string]string{"translator": "Jane Doe"}, ""},
		{"nonauthors first", map[string]string{"album_artist": "Scott Brick (narrator); Jane Doe (translator); Frank Herbert"}, "Frank Herbert"},
		{"self narrated", map[string]string{"author": "Tina Fey", "narrator": "Tina Fey"}, "Tina Fey"},
		{"coauthors", map[string]string{"author": "Terry Pratchett; Neil Gaiman", "translator": "Jane Doe"}, "Terry Pratchett; Neil Gaiman"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const path = "/Books/Good Omens/book.m4b"
			fields := func(path string, tags map[string]string) map[string]string {
				out := map[string]string{}
				for _, f := range New().ParseMediaFields(path, sdk.ParseProbe{Tags: tags}) {
					out[f.Name] = f.Text
				}
				return out
			}
			first := MapHydration(tc.tags, path).Relations[0]
			ctx := filetemplate.Context{
				Title: "Good Omens", Ext: "m4b", MediaFields: fields(path, tc.tags),
				Relations: map[string]filetemplate.RelationValue{RelationCreditedOn: {Title: first.From.Title, Attrs: first.Attributes}},
			}
			if ctx.MediaFields["author"] != tc.author {
				t.Fatalf("parsed fields: %v, want author %q", ctx.MediaFields, tc.author)
			}
			for _, preset := range Bundle().FileManagement.Presets {
				tmpl, err := filetemplate.Parse(preset.Template)
				if err != nil {
					t.Fatal(err)
				}
				dest := tmpl.Render(ctx).Path
				if !strings.HasPrefix(dest, firstNonEmpty(tc.author, "Unknown Author")+"/") ||
					fields(dest, nil)["author"] != tc.author || authorNames(MapHydration(nil, dest).Relations) != tc.author {
					t.Errorf("%s: %q did not preserve author %q", preset.ID, dest, tc.author)
				}
			}
		})
	}
}

func TestPresetFreshScan(t *testing.T) {
	for _, preset := range Bundle().FileManagement.Presets {
		tmpl, err := filetemplate.Parse(preset.Template)
		if err != nil {
			t.Fatal(err)
		}
		ctx := filetemplate.Context{
			Title: "Dune Messiah", Year: "1969", Ext: "m4b",
			MediaFields: map[string]string{"narrator": "Scott Brick", "author": "Frank Herbert"},
			Relations:   map[string]filetemplate.RelationValue{},
		}
		check := func(year, part int, series, sequence string) {
			t.Helper()
			path := tmpl.Render(ctx).Path
			title := strings.ReplaceAll(ctx.Title, ": ", " - ")
			got, ok := New().Parse(path, sdk.ParseProbe{})
			position, _ := normaliseSequence(got.Sequence)
			if !ok || got.Title != title || got.Year != year || got.Index != part || position != sequence {
				t.Errorf("fresh parse of %q: %+v", path, got)
			}
			relations := MapHydration(nil, path).Relations
			assertCredit(t, relations, KindPerson, ctx.MediaFields["author"], AttributeRole, RoleAuthor)
			if preset.Default {
				assertCredit(t, relations, KindPerson, ctx.MediaFields["narrator"], AttributeRole, RoleNarrator)
			}
			if series != "" {
				assertCredit(t, relations, KindSeries, series, AttributeSequence, sequence)
			}
		}
		check(1969, 0, "", "")
		ctx.Title = "Dune: Messiah"
		check(1969, 0, "", "")
		if folder := folderEvidence(tmpl.Render(ctx).Path, nil); folder.Title != "Dune - Messiah" || folder.Subtitle != "" {
			t.Errorf("split generated title: %+v", folder)
		}
		ctx.PartOrdinal = "2"
		check(1969, 2, "", "")
		parts := map[string]sdk.ParseProbe{}
		for _, part := range []string{"1", "2"} {
			ctx.PartOrdinal = part
			parts[tmpl.Render(ctx).Path] = sdk.ParseProbe{}
		}
		grouped, _, _ := New().ParseDirectory(filepath.Dir(tmpl.Render(ctx).Path), parts, false)
		for path, got := range grouped {
			if got.Title != "Dune - Messiah" {
				t.Errorf("directory parse of %q: %+v", path, got)
			}
		}
		if len(grouped) != len(parts) {
			t.Errorf("directory parse grouped %d of %d parts", len(grouped), len(parts))
		}
		ctx.PartOrdinal = ""
		if preset.Default {
			ctx.Title, ctx.Year, ctx.PartOrdinal = "Edgedancer", "2016", "1"
			ctx.MediaFields["narrator"] = "Kate Reading"
			ctx.MediaFields["author"] = "Brandon Sanderson"
			for _, series := range []string{"The Stormlight Archive", "86"} {
				for _, sequence := range []string{"2.5", ""} {
					ctx.Relations[RelationContainsBook] = filetemplate.RelationValue{
						Title: series, Attrs: map[string]string{AttributeSequence: sequence},
					}
					check(2016, 1, series, sequence)
				}
			}
		}
	}
}

// Every preset name reads back on a fresh untagged scan, whether or not the
// author looks like a person's name, and finds the sidecar beside the file.
func TestPresetAuthorsFreshScan(t *testing.T) {
	root := t.TempDir()
	for _, author := range []string{
		"Voltaire", "Plato", "bell hooks", "will.i.am", "J. R. R. Tolkien", "Ursula K. Le Guin",
		"Robert Downey, Jr.", "Jack Morin, PhD", "Neil Gaiman; Terry Pratchett", "Plato; bell hooks; Voltaire",
		"村上春樹", "Лев Толстой", "نجيب محفوظ", "The Onion", "50 Cent",
	} {
		for _, preset := range Bundle().FileManagement.Presets {
			tmpl, err := filetemplate.Parse(preset.Template)
			if err != nil {
				t.Fatal(err)
			}
			for _, title := range []string{"Candide", "Zadig Returns", "Wait...", "Dune: Messiah"} {
				for _, series := range []string{"", "Contes"} {
					ctx := filetemplate.Context{
						Title: title, Year: "1999", Ext: "m4b",
						MediaFields: map[string]string{"author": author, "narrator": "Simon Vance"},
						Relations:   map[string]filetemplate.RelationValue{},
					}
					if series != "" {
						ctx.Relations[RelationContainsBook] = filetemplate.RelationValue{
							Title: series, Attrs: map[string]string{AttributeSequence: "2"},
						}
					}
					wantTitle := strings.ReplaceAll(title, ": ", " - ")
					check := func(path string, got sdk.ParsedMedia) {
						t.Helper()
						if got.Title != wantTitle || got.Year != 1999 {
							t.Errorf("%q: %+v", path, got)
						}
						if fields := New().ParseMediaFields(path, sdk.ParseProbe{}); !slices.Contains(fields, sdk.ParsedTextField{Name: "author", Text: author}) {
							t.Errorf("%q: fields %+v, want author %q", path, fields, author)
						}
					}
					path := filepath.Join(root, "Books", tmpl.Render(ctx).Path)
					got, _ := New().Parse(path, sdk.ParseProbe{})
					check(path, got)

					dir := filepath.Dir(path)
					if err := os.MkdirAll(dir, 0o750); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, sidecarMetadataJSON), []byte(`{"title":"Sidecar"}`), 0o600); err != nil {
						t.Fatal(err)
					}
					if sidecar := LocalSidecar(path); sidecar.Title != "Sidecar" {
						t.Errorf("%q: sidecar %+v", path, sidecar)
					}

					parts := map[string]sdk.ParseProbe{}
					for _, part := range []string{"1", "2"} {
						ctx.PartOrdinal = part
						parts[filepath.Join(root, "Books", tmpl.Render(ctx).Path)] = sdk.ParseProbe{}
					}
					grouped, refusal, _ := New().ParseDirectory(dir, parts, false)
					if len(grouped) != 2 || refusal != "" {
						t.Errorf("%q: grouped %d parts, refusal %q", dir, len(grouped), refusal)
					}
					for part, got := range grouped {
						check(part, got)
						if got.PartGroup != dir {
							t.Errorf("%q: group %q, want %q", part, got.PartGroup, dir)
						}
					}
				}
			}
		}
	}
}

func assertCredit(t *testing.T, relations []HydrationRelation, kind, title, attribute, value string) {
	t.Helper()
	for _, r := range relations {
		if r.From.Kind == kind && r.From.Title == title && r.Attributes[attribute] == value {
			return
		}
	}
	t.Errorf("missing %s %q %s=%q in %+v", kind, title, attribute, value, relations)
}

func TestSidecarWritebackFreshScan(t *testing.T) {
	fields := map[string]string{
		"author": "Brandon Sanderson", "subtitle": "The Second Book", "asin": "B012345678", "language": "en",
		"publisher": "Tor", "isbn": "9780765311788", "narrator": "Kate Reading",
		"abridged": "false", "release-date": "2016-11-22",
	}
	sources := map[string]string{
		"title":                   "Edgedancer",
		"rel.contains-book.title": "The Stormlight Archive", "rel.contains-book@attr.sequence": "2.5",
	}
	for key, value := range fields {
		sources["media."+key] = value
	}
	doc := make(map[string]string)
	var opf strings.Builder
	opf.WriteString(`<package><metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">`)
	for _, mapping := range Bundle().FileManagement.TagWriteback.FieldMappings {
		value, ok := sources[mapping.Source]
		if !ok || !mapping.Writable {
			t.Fatalf("unexpected writeback mapping %+v", mapping)
		}
		if mapping.FormatKeys["json-sidecar"] == "" {
			continue // an embedded-only alias of a mapping that has sidecar keys
		}
		doc[mapping.FormatKeys["json-sidecar"]] = value
		switch key := mapping.FormatKeys["opf-sidecar"]; key {
		case "calibre:subtitle", "calibre:series", "calibre:series_index":
			opf.WriteString(`<meta name="` + key + `" content="` + value + `"/>`)
		case "meta[abridged]":
			opf.WriteString(`<meta name="abridged" content="` + value + `"/>`)
		case "dc:identifier[ASIN]", "dc:identifier[ISBN]":
			opf.WriteString(`<dc:identifier opf:scheme="` + key[len("dc:identifier["):len(key)-1] + `">` + value + `</dc:identifier>`)
		case "dc:creator[aut]", "dc:creator[nrt]":
			opf.WriteString(`<dc:creator opf:role="` + key[len("dc:creator["):len(key)-1] + `">` + value + `</dc:creator>`)
		case "dc:language", "dc:title", "dc:date", "dc:publisher":
			opf.WriteString(`<` + key + `>` + value + `</` + key + `>`)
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
		if got.Unreadable || got.Title != "Edgedancer" || got.Year != 2016 {
			t.Errorf("%s: %+v", file, got)
		}
		assertCredit(t, got.Relations, KindPerson, "Brandon Sanderson", AttributeRole, RoleAuthor)
		assertCredit(t, got.Relations, KindPerson, "Kate Reading", AttributeRole, RoleNarrator)
		assertCredit(t, got.Relations, KindSeries, "The Stormlight Archive", AttributeSequence, "2.5")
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

func TestSidecarFlagAndDatePrecedence(t *testing.T) {
	const opf = `<package><metadata><meta name="abridged" content="yes"/><date>2016-11-22T00:00:00Z</date></metadata></package>`
	for _, tc := range []struct {
		raw, flag, date string
		year            int
	}{
		{`{"abridged":false,"publishedYear":2016}`, "false", "2016-11-22", 2016},
		{`{"abridged":true,"publishedDate":"2017-01-02","publishedYear":2016}`, "true", "2017-01-02", 2017},
		{`{"abridged":"unknown","publishedYear":"2018-02-29"}`, "true", "", 2018},
		{`{"abridged":0,"publishedYear":"2012-02-29"}`, "false", "2012-02-29", 2012},
	} {
		got := LocalSidecar(writeSidecarFiles(t, map[string]string{sidecarMetadataJSON: tc.raw, sidecarMetadataOPF: opf}))
		if got.Year != tc.year || sidecarField(t, got, "abridged") != tc.flag || sidecarField(t, got, "release-date") != tc.date {
			t.Errorf("%s: year=%d fields=%+v", tc.raw, got.Year, got.MediaFields)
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
