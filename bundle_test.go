package audiobook

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	sdk "github.com/beamfall/plugin-sdk"
	"github.com/beamfall/plugin-sdk/sdktest"
)

func TestOpenLibraryAuthorLookupsStayBounded(t *testing.T) {
	entityMap := openLibraryAuthorEntityMap(t)
	if entityMap.MaxLookups != 16 {
		t.Fatalf("Open Library author MaxLookups = %d, want 16", entityMap.MaxLookups)
	}

	doer := &countingDoer{authorRefs: entityMap.MaxLookups + 3}
	authors := fetchOpenLibraryAnthologyAuthors(t, doer, "https://openlibrary.test", entityMap)
	wantRequests := 1 + entityMap.MaxLookups
	if doer.requests != wantRequests {
		t.Fatalf("requests = %d, want %d", doer.requests, wantRequests)
	}
	if len(authors) != entityMap.MaxLookups {
		t.Fatalf("authors = %d, want %d", len(authors), entityMap.MaxLookups)
	}
}

func TestCoverSourcesStayOfficialAndPosterCapable(t *testing.T) {
	want := []string{"itunes-audiobook", "google-books", "open-library"}
	scrapers := Bundle().Scrapers
	if len(scrapers) != len(want) {
		t.Fatalf("scrapers = %d, want %d official/open sources", len(scrapers), len(want))
	}
	for i, scraper := range scrapers {
		if scraper.ID != want[i] {
			t.Fatalf("scraper[%d] = %q, want %q", i, scraper.ID, want[i])
		}
		if scraper.ArtworkMap["poster"] == "" && scraper.SearchArtworkMap["poster"] == "" {
			t.Fatalf("scraper %q has no poster mapping", scraper.ID)
		}
		source := strings.ToLower(fmt.Sprint(
			scraper.ID, " ", scraper.DisplayName, " ", scraper.Endpoint, " ",
			scraper.SearchTemplate, " ", scraper.LookupTemplate, " ",
			scraper.ArtworkMap, " ", scraper.SearchArtworkMap, " ", scraper.ArtworkURLTemplates,
		))
		if strings.Contains(source, "audible") || strings.Contains(source, "audnexus") {
			t.Fatalf("prohibited cover source %q", scraper.ID)
		}
	}
}

type countingDoer struct {
	requests   int
	authorRefs int
}

func (d *countingDoer) Do(req *http.Request) (*http.Response, error) {
	d.requests++
	body := `{"name":"Author"}`
	if req.URL.Path == "/works/anthology.json" {
		authors := make([]map[string]map[string]string, d.authorRefs)
		for i := range authors {
			authors[i] = map[string]map[string]string{"author": {"key": fmt.Sprintf("/authors/OL%dA", i)}}
		}
		data, err := json.Marshal(map[string]any{"authors": authors})
		if err != nil {
			return nil, err
		}
		body = string(data)
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func openLibraryAuthorEntityMap(t *testing.T) sdk.EntityMap {
	t.Helper()
	for _, scraper := range Bundle().Scrapers {
		if scraper.ID != "open-library" {
			continue
		}
		for _, entityMap := range scraper.EntityMaps {
			if entityMap.Kind == "person" && entityMap.Relation == "credited-on" && entityMap.LookupTemplate != "" {
				return entityMap
			}
		}
	}
	t.Fatal("Open Library author EntityMap not found")
	return sdk.EntityMap{}
}

type doer interface {
	Do(*http.Request) (*http.Response, error)
}

func fetchOpenLibraryAnthologyAuthors(t *testing.T, client doer, endpoint string, entityMap sdk.EntityMap) []string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, endpoint+"/works/anthology.json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var work struct {
		Authors []struct {
			Author struct {
				Key string `json:"key"`
			} `json:"author"`
		} `json:"authors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&work); err != nil {
		t.Fatal(err)
	}

	authors := make([]string, 0, entityMap.MaxLookups)
	for i, ref := range work.Authors {
		if i >= entityMap.MaxLookups {
			break
		}
		path := strings.ReplaceAll(entityMap.LookupTemplate, "{id}", ref.Author.Key)
		req, err := http.NewRequest(http.MethodGet, endpoint+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		authors = append(authors, ref.Author.Key)
	}
	return authors
}

// TestHomeLeadsWithContinueThenNextInSeries pins the home Layout's first two
// shelves: resume first, then the next book of each started series (CORE-3013).
func TestHomeLeadsWithContinueThenNextInSeries(t *testing.T) {
	for _, layout := range Bundle().Layouts {
		if layout.ID != "home" {
			continue
		}
		if len(layout.Sections) < 2 {
			t.Fatalf("home has %d sections, want at least 2", len(layout.Sections))
		}
		first, second := layout.Sections[0], layout.Sections[1]
		if first.ID != "continue-listening" || second.ID != "next-in-series" || second.Source.Kind != "next-up" {
			t.Fatalf("home leads with %q then %q (%q), want continue-listening then next-in-series (next-up)",
				first.ID, second.ID, second.Source.Kind)
		}
		return
	}
	t.Fatal("bundle has no home Layout")
}

func TestHomeGenresShelf(t *testing.T) {
	for _, layout := range Bundle().Layouts {
		if layout.ID != "home" {
			continue
		}
		for _, section := range layout.Sections {
			if section.ID != "genres" {
				continue
			}
			if section.Kind != "shelf" || section.Source.Kind != "entity-items" || section.Source.EntityKind != KindGenre {
				t.Fatalf("Genres section = %+v, want a shelf of genre entities", section)
			}
			if section.Title["en"] != "Genres" || section.Title["fr"] != "Genres" {
				t.Fatalf("Genres titles = %v, want Genres in English and French", section.Title)
			}
			return
		}
	}
	t.Fatal("home layout has no Genres shelf")
}

func TestBundleCreditRoles(t *testing.T) {
	want := []sdk.CreditRoleSpec{
		{ID: "author", Label: sdk.LocaleString{"en": "Author", "fr": "Auteur"}},
		{ID: "narrator", Label: sdk.LocaleString{"en": "Narrator", "fr": "Narrateur"}},
		{ID: "translator", Label: sdk.LocaleString{"en": "Translator", "fr": "Traducteur"}},
	}
	if got := Bundle().CreditRoles; !reflect.DeepEqual(got, want) {
		t.Fatalf("credit roles = %+v, want %+v", got, want)
	}
}

func TestHomeBrowseViews(t *testing.T) {
	layouts := Bundle().Layouts
	home := slices.IndexFunc(layouts, func(layout sdk.LayoutSpec) bool { return layout.ID == "home" })
	if home < 0 || layouts[home].Role != "browse" {
		t.Fatal("bundle has no home browse layout")
	}
	sections := layouts[home].Sections
	var grids []string
	for _, section := range sections {
		if section.Kind == "grid" {
			grids = append(grids, section.ID)
		}
	}
	if want := []string{"series", "all-books"}; !slices.Equal(grids, want) {
		t.Fatalf("home grids = %v, want %v", grids, want)
	}
	for _, want := range []sdk.SectionSpec{
		{
			ID:          "authors",
			Kind:        "shelf",
			Title:       sdk.LocaleString{"en": "Authors", "fr": "Auteurs"},
			ArtworkSlot: "portrait",
			Source:      sdk.SourceSpec{Kind: "entity-items", EntityKind: "person", CreditRole: "author"},
		},
		{
			ID:          "narrators",
			Kind:        "shelf",
			Title:       sdk.LocaleString{"en": "Narrators", "fr": "Narrateurs"},
			ArtworkSlot: "portrait",
			Source:      sdk.SourceSpec{Kind: "entity-items", EntityKind: "person", CreditRole: "narrator"},
		},
		{
			ID:                    "all-books",
			Kind:                  "grid",
			Title:                 sdk.LocaleString{"en": "All Books", "fr": "Tous les livres"},
			ArtworkSlot:           "poster",
			Source:                sdk.SourceSpec{Kind: "all-items"},
			ProgressFilterOptions: []string{"any", "not-started", "in-progress", "finished"},
			DefaultProgressFilter: "any",
			SortKeyOptions: []sdk.SortKeySpec{
				{SortKey: "title"},
				{SortKey: "person-relation", SortCreditRole: "author"},
				{SortKey: "person-relation", SortCreditRole: "narrator"},
				{SortKey: "recently-added"},
				{SortKey: "recently-played"},
			},
			DefaultSortKey: &sdk.SortKeySpec{SortKey: "title"},
		},
	} {
		t.Run(want.ID, func(t *testing.T) {
			index := slices.IndexFunc(sections, func(section sdk.SectionSpec) bool { return section.ID == want.ID })
			if index < 0 {
				t.Fatalf("home layout has no %q section", want.ID)
			}
			if got := sections[index]; !reflect.DeepEqual(got, want) {
				t.Fatalf("section = %+v, want %+v", got, want)
			}
		})
	}
}

// wantBundleVersion is the release semver this head carries: the release step
// tags the head `v`+wantBundleVersion, so a bundle Version left behind by a
// tag bump fails here instead of shipping a stale identity.
const wantBundleVersion = "0.1.4"

// TestBundleVersionMatchesReleaseTag pins Bundle().Version to the semver of
// the release tag applied to this head.
func TestBundleVersionMatchesReleaseTag(t *testing.T) {
	if got := Bundle().Version; got != wantBundleVersion {
		t.Fatalf("Bundle().Version = %q, want %q", got, wantBundleVersion)
	}
}

// TestBundleCompatibleWithPinnedSDK pins the declared [SDKFloor, SDKCeiling]
// range against the SDK identity this module pins, so a bundle whose range
// excludes its own pinned SDK fails here rather than at core load time
// (sdk.CompatibleWithSDK).
func TestBundleCompatibleWithPinnedSDK(t *testing.T) {
	b := Bundle()
	if !sdk.CompatibleWithSDK(b, sdk.Version) {
		t.Fatalf("Bundle() compat range [%s, %s] excludes pinned SDK %s", b.SDKFloor, b.SDKCeiling, sdk.Version)
	}
}

// TestBundlePlaysAloneAndResumes: a book plays alone (no auto-advance into or
// out of it, ADR-0055 §2.4) and still resumes mid-play.
func TestBundlePlaysAloneAndResumes(t *testing.T) {
	e := Bundle().Engagement
	if !e.PlaysAlone {
		t.Fatal("Bundle().Engagement.PlaysAlone = false, want true")
	}
	if e.ResumeMedia == nil || !*e.ResumeMedia {
		t.Fatalf("Bundle().Engagement.ResumeMedia = %v, want true", e.ResumeMedia)
	}
}

func TestBundleLibraryTypes(t *testing.T) {
	b := Bundle()
	if err := sdk.ValidateBundle(b); err != nil {
		t.Fatalf("sdk.ValidateBundle: %v", err)
	}
	if len(b.LibraryTypes) != 1 {
		t.Fatalf("len(LibraryTypes) = %d, want 1", len(b.LibraryTypes))
	}
	spec, ok := sdk.LibraryTypeByID(b, "audiobooks")
	if !ok {
		t.Fatal(`sdk.LibraryTypeByID(Bundle(), "audiobooks") = not found, want declared type`)
	}
	if spec.Group != sdk.LibraryGroupLocal {
		t.Errorf("Group = %q, want %q", spec.Group, sdk.LibraryGroupLocal)
	}
	if spec.Icon != "book" {
		t.Errorf("Icon = %q, want %q", spec.Icon, "book")
	}
	if spec.Setup.Kind != sdk.LibrarySetupFolder {
		t.Errorf("Setup.Kind = %q, want %q", spec.Setup.Kind, sdk.LibrarySetupFolder)
	}
	wantFolders := sdk.LibraryFolderRange{Min: 1, Max: 0}
	if spec.Setup.Folders != wantFolders {
		t.Errorf("Setup.Folders = %+v, want %+v", spec.Setup.Folders, wantFolders)
	}
	if spec.DisplayName["en"] != "Audiobooks" || spec.DisplayName["fr"] != "Livres audio" {
		t.Errorf("DisplayName = %v, want en/fr Audiobooks/Livres audio", spec.DisplayName)
	}
	if spec.Description["en"] != "Books read aloud, with chapters and your place kept." ||
		spec.Description["fr"] != "Des livres lus à voix haute, avec chapitres et reprise." {
		t.Errorf("Description = %v, unexpected copy", spec.Description)
	}
}

// The Google Books API key is an optional, server-scoped setup credential:
// no key is embedded, and skipping it leaves lookups on Open Library and
// iTunes alone (CORE-4282).
func TestBundleGoogleBooksCredentialIsSecretSetupField(t *testing.T) {
	b := Bundle()
	if err := sdk.ValidateBundle(b); err != nil {
		t.Fatalf("ValidateBundle: %v", err)
	}
	spec, ok := sdk.LibraryTypeByID(b, "audiobooks")
	if !ok {
		t.Fatal("audiobooks library type missing")
	}

	var googleScraper sdk.ScraperSpec
	var foundGoogle bool
	for _, s := range b.Scrapers {
		switch s.ID {
		case "google-books":
			foundGoogle = true
			googleScraper = s
			if !s.OptionalAuth {
				t.Error("google-books scraper OptionalAuth = false, want true")
			}
			if s.AuthRef != "google-books-api-key" {
				t.Errorf("google-books scraper AuthRef = %q, want %q", s.AuthRef, "google-books-api-key")
			}
		case "itunes-audiobook", "open-library":
			if s.OptionalAuth {
				t.Errorf("scraper %q OptionalAuth = true, want false (keyless)", s.ID)
			}
		}
	}
	if !foundGoogle {
		t.Fatal("google-books scraper missing")
	}

	const name = "google-books-api-key"
	var foundField bool
	for _, f := range spec.Setup.Fields {
		if f.Name != name {
			continue
		}
		foundField = true
		if c := f.Credential; c == nil || c.Ref != googleScraper.AuthRef || !f.Secret || c.EffectiveScope() != sdk.CredentialScopeServer ||
			c.SignupURL != "https://console.cloud.google.com/apis/credentials" ||
			c.Degraded["en"] != "Book lookups use Open Library and iTunes only" {
			t.Errorf("%s: want server-scoped credential with signup and degraded text, got %+v", name, c)
		}
		if f.Type != sdk.SetupFieldSecret || !f.IsSecret() || f.Required || !f.Advanced || f.Default != "" {
			t.Errorf("%s: want optional advanced secret without default, got %+v", name, f)
		}
	}
	if !foundField {
		t.Errorf("setup field %s missing", name)
	}

	withKey := sdk.LibrarySetupInput{
		Folders: []string{"/audiobooks"},
		Values:  []sdk.LibrarySetupValue{{Name: name, Value: "test-key"}},
	}
	if err := sdk.ValidateLibrarySetupInput(spec.Setup, withKey); err != nil {
		t.Fatalf("valid input with key refused: %v", err)
	}
	if got := withKey.NonSecret(spec.Setup); len(got.Values) != 0 {
		t.Errorf("NonSecret kept %d secret values", len(got.Values))
	}

	withoutKey := sdk.LibrarySetupInput{
		Folders: []string{"/audiobooks"},
	}
	if err := sdk.ValidateLibrarySetupInput(spec.Setup, withoutKey); err != nil {
		t.Fatalf("valid input without key refused: %v", err)
	}
}

func TestBundleMediaFieldsAndGoogleBooksMetadataMappings(t *testing.T) {
	b := Bundle()
	if err := sdk.ValidateBundle(b); err != nil {
		t.Fatalf("sdk.ValidateBundle: %v", err)
	}
	sdktest.RunBundleConformance(t, b)

	wantFields := []sdk.FieldSpec{
		{Name: "asin", Type: "text", Label: sdk.LocaleString{"en": "ASIN", "fr": "ASIN"}},
		{Name: "subtitle", Type: "text", Label: sdk.LocaleString{"en": "Subtitle", "fr": "Sous-titre"}},
		{Name: "language", Type: "text", Filterable: true, Label: sdk.LocaleString{"en": "Language", "fr": "Langue"}},
		{Name: "abridged", Type: "flag", Label: sdk.LocaleString{"en": "Abridged", "fr": "Abrégé"}},
	}
	byName := make(map[string]sdk.FieldSpec, len(b.MediaFields))
	for _, f := range b.MediaFields {
		byName[f.Name] = f
	}
	for _, want := range wantFields {
		got, ok := byName[want.Name]
		if !ok {
			t.Errorf("MediaFields missing %q", want.Name)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("MediaFields[%q] = %+v, want %+v", want.Name, got, want)
		}
	}

	idx := slices.IndexFunc(b.Scrapers, func(s sdk.ScraperSpec) bool { return s.ID == "google-books" })
	if idx < 0 {
		t.Fatal("google-books scraper missing")
	}
	fieldMap := b.Scrapers[idx].FieldMap
	if path, ok := fieldMap["media.author"]; ok {
		t.Errorf("google-books FieldMap maps media.author to %q, which holds one of the authors", path)
	}
	for k, wantPath := range map[string]string{
		"media.subtitle": "volumeInfo.subtitle",
		"media.language": "volumeInfo.language",
	} {
		if gotPath := fieldMap[k]; gotPath != wantPath {
			t.Errorf("google-books FieldMap[%q] = %q, want %q", k, gotPath, wantPath)
		}
	}

	olIdx := slices.IndexFunc(b.Scrapers, func(s sdk.ScraperSpec) bool { return s.ID == "open-library" })
	if olIdx < 0 {
		t.Fatal("open-library scraper missing")
	}
	ol := b.Scrapers[olIdx]
	if ol.FieldMap["summary"] != "description||description.value" || ol.FieldMap["year"] != "first_publish_date" {
		t.Errorf("open-library FieldMap = %+v", ol.FieldMap)
	}
	if ol.Transforms["year"] != "year-from-date" {
		t.Errorf("open-library Transforms = %+v", ol.Transforms)
	}
	if len(b.LockableMediaFields) == 0 {
		t.Fatal("LockableMediaFields is empty")
	}
}

func TestFolderIdentifierLookups(t *testing.T) {
	parsed, ok := New().Parse("/Books/Pride and Prejudice [9780141439518] [B0160EWT8K]/01.mp3", sdk.ParseProbe{HasAudio: true})
	if !ok || parsed.HintSource != sdk.ParseHintSourceFilename {
		t.Fatalf("missing path evidence: %+v", parsed)
	}
	scrapers := Bundle().Scrapers
	for _, tc := range []struct{ scraper, provider, request, recordPath string }{
		{"google-books", "isbn", "/volumes?q=isbn:9780141439518&maxResults=1", "items.0.id"},
		{"open-library", "isbn", "/search.json?isbn=9780141439518&fields=key&limit=1", "docs.0.key"},
		{"open-library", "asin", "/search.json?q=id_amazon:B0160EWT8K&fields=key&limit=1", "docs.0.key"},
	} {
		t.Run(tc.scraper+"/"+tc.provider, func(t *testing.T) {
			i := slices.IndexFunc(scrapers, func(s sdk.ScraperSpec) bool { return s.ID == tc.scraper })
			if i < 0 {
				t.Fatal("missing scraper")
			}
			s := scrapers[i]
			request := strings.ReplaceAll(s.LookupByIDTemplate[tc.provider], "{id}", parsed.ProviderIDs[tc.provider])
			if request != tc.request {
				t.Errorf("request = %q, want %q", request, tc.request)
			}
			if path := s.LookupByIDRecordIDPaths[tc.provider]; path != tc.recordPath || s.LookupTemplate == "" {
				t.Errorf("record path = %q, lookup = %q", path, s.LookupTemplate)
			}
		})
	}
}

func TestITunesAudiobookSearchAndLookupMapping(t *testing.T) {
	b := Bundle()
	if err := sdk.ValidateBundle(b); err != nil {
		t.Fatalf("sdk.ValidateBundle: %v", err)
	}

	idx := slices.IndexFunc(b.Scrapers, func(s sdk.ScraperSpec) bool { return s.ID == "itunes-audiobook" })
	if idx < 0 {
		t.Fatal("itunes-audiobook scraper missing")
	}
	spec := b.Scrapers[idx]

	var doc map[string]any
	const rawResp = `{
		"resultCount": 1,
		"results": [{
			"collectionId": 1441715064,
			"collectionName": "Project Hail Mary",
			"artistName": "Andy Weir",
			"description": "A lone astronaut must save Earth.",
			"releaseDate": "2021-05-04T07:00:00Z",
			"artworkUrl100": "https://is1-ssl.mzstatic.com/image/thumb/Music115/100x100bb.jpg",
			"primaryGenreName": "Sci-Fi & Fantasy"
		}]
	}`
	if err := json.Unmarshal([]byte(rawResp), &doc); err != nil {
		t.Fatalf("unmarshal iTunes fixture: %v", err)
	}

	trace := sdktest.CompileScraperTrace(spec, sdktest.TraceInput{
		Query:     "Project Hail Mary",
		ID:        "1441715064",
		SearchDoc: doc,
		LookupDoc: doc,
	})

	wantFields := map[string]string{
		"title":        "Project Hail Mary",
		"media.author": "Andy Weir",
		"summary":      "A lone astronaut must save Earth.",
		"year":         "2021",
	}
	wantArtwork := map[string]string{
		"poster": "https://is1-ssl.mzstatic.com/image/thumb/Music115/100x100bb.jpg",
	}
	if !reflect.DeepEqual(trace.Fields, wantFields) {
		t.Errorf("lookup Fields = %v, want %v", trace.Fields, wantFields)
	}
	if !reflect.DeepEqual(trace.Artwork, wantArtwork) {
		t.Errorf("lookup Artwork = %v, want %v", trace.Artwork, wantArtwork)
	}

	if len(trace.Candidates) != 1 {
		t.Fatalf("len(Candidates) = %d, want 1", len(trace.Candidates))
	}
	cand := trace.Candidates[0]
	if cand.ID != "1441715064" {
		t.Errorf("candidate ID = %q, want %q", cand.ID, "1441715064")
	}
	if !reflect.DeepEqual(cand.Fields, wantFields) {
		t.Errorf("candidate Fields = %v, want %v", cand.Fields, wantFields)
	}
	if !reflect.DeepEqual(cand.Artwork, wantArtwork) {
		t.Errorf("candidate Artwork = %v, want %v", cand.Artwork, wantArtwork)
	}

	wantEntities := []sdk.EntityMap{
		{Kind: "person", Relation: "credited-on", Path: "results.0.artistName"},
		{Kind: "genre", Relation: "genre-of", Path: "results.0.primaryGenreName"},
	}
	if !reflect.DeepEqual(spec.EntityMaps, wantEntities) {
		t.Errorf("EntityMaps = %+v, want %+v", spec.EntityMaps, wantEntities)
	}
}

func TestBundleLockableMediaFieldsAndSubtitle(t *testing.T) {
	b := Bundle()
	wantLockable := []string{
		"title",
		"sortTitle",
		"summary",
		"year",
		sdk.MediaFieldKeyPrefix + "subtitle",
		sdk.MediaFieldKeyPrefix + "author",
		sdk.MediaFieldKeyPrefix + "narrator",
		sdk.MediaFieldKeyPrefix + "publisher",
		sdk.MediaFieldKeyPrefix + "isbn",
		sdk.MediaFieldKeyPrefix + "asin",
		sdk.MediaFieldKeyPrefix + "language",
		sdk.MediaFieldKeyPrefix + "abridged",
		sdk.MediaFieldKeyPrefix + "release-date",
	}
	if !reflect.DeepEqual(b.LockableMediaFields, wantLockable) {
		t.Errorf("LockableMediaFields = %v, want %v", b.LockableMediaFields, wantLockable)
	}
	if len(b.MediaSubtitle) == 0 {
		t.Fatal("MediaSubtitle is empty")
	}
	gotEN := sdk.RenderMediaSubtitle(b.MediaSubtitle, "en", func(name string) (string, bool) {
		switch name {
		case "sequence":
			return "2", true
		case "narrator":
			return "Michael Kramer", true
		default:
			return "", false
		}
	})
	if want := "Book 2 · Narrated by Michael Kramer"; gotEN != want {
		t.Errorf("RenderMediaSubtitle(en) = %q, want %q", gotEN, want)
	}
	gotFR := sdk.RenderMediaSubtitle(b.MediaSubtitle, "fr", func(name string) (string, bool) {
		if name == "sequence" {
			return "2", true
		}
		return "", false
	})
	if want := "Tome 2"; gotFR != want {
		t.Errorf("RenderMediaSubtitle(fr) = %q, want %q", gotFR, want)
	}
}

func TestBundleHomeRows(t *testing.T) {
	b := Bundle()
	sdktest.RunBundleConformance(t, b)

	if len(b.HomeRows) != 3 {
		t.Fatalf("len(HomeRows) = %d, want 3", len(b.HomeRows))
	}
	suggested := 0
	for _, row := range b.HomeRows {
		if row.Suggested {
			suggested++
		}
	}
	if suggested != 2 {
		t.Fatalf("Suggested HomeRows = %d, want 2 (ADR-0251 §3.4)", suggested)
	}
	if b.HomeRows[0].ID != "continue-listening" || !b.HomeRows[0].Suggested {
		t.Errorf("HomeRows[0] = %+v, want suggested continue-listening", b.HomeRows[0])
	}
	if b.HomeRows[1].ID != "next-in-series" || !b.HomeRows[1].Suggested {
		t.Errorf("HomeRows[1] = %+v, want suggested next-in-series", b.HomeRows[1])
	}
	if b.HomeRows[2].ID != "recently-added" || b.HomeRows[2].Suggested {
		t.Errorf("HomeRows[2] = %+v, want non-suggested recently-added", b.HomeRows[2])
	}
}
