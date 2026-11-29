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
)

func TestOpenLibraryAuthorLookupsStayBounded(t *testing.T) {
	entityMap := openLibraryAuthorEntityMap(t)
	if entityMap.MaxLookups != openLibraryMaxAuthorLookups {
		t.Fatalf("Open Library author MaxLookups = %d, want %d", entityMap.MaxLookups, openLibraryMaxAuthorLookups)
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
	for _, view := range []struct {
		id, english, french string
		creditRole          string
		progressFilter      string
		sortKey, sortRole   string
	}{
		{id: "authors", english: "Authors", french: "Auteurs", creditRole: "author"},
		{id: "narrators", english: "Narrators", french: "Narrateurs", creditRole: "narrator"},
		{id: "all-books", english: "All Books", french: "Tous les livres"},
		{id: "books-not-started", english: "Not Started", french: "Non commencés", progressFilter: "not-started"},
		{id: "books-in-progress", english: "In Progress", french: "En cours", progressFilter: "in-progress"},
		{id: "books-finished", english: "Finished", french: "Terminés", progressFilter: "finished"},
		{id: "books-by-author", english: "By Author", french: "Par auteur", sortKey: "person-relation", sortRole: "author"},
		{id: "books-by-series-order", english: "Series Order", french: "Ordre de la série", sortKey: "ordered-container-position"},
		{id: "books-recently-added", english: "Recently Added Books", french: "Livres ajoutés récemment", sortKey: "recently-added"},
		{id: "books-recently-played", english: "Recently Played", french: "Écoutés récemment", sortKey: "recently-played"},
	} {
		t.Run(view.id, func(t *testing.T) {
			index := slices.IndexFunc(sections, func(section sdk.SectionSpec) bool { return section.ID == view.id })
			if index < 0 {
				t.Fatalf("home layout has no %q section", view.id)
			}
			want := sdk.SectionSpec{
				ID:             view.id,
				Kind:           "grid",
				Title:          sdk.LocaleString{"en": view.english, "fr": view.french},
				ArtworkSlot:    "poster",
				Source:         sdk.SourceSpec{Kind: "all-items"},
				ProgressFilter: view.progressFilter,
				SortKey:        view.sortKey,
				SortCreditRole: view.sortRole,
			}
			if view.creditRole != "" {
				want.Kind = "shelf"
				want.ArtworkSlot = "portrait"
				want.Source = sdk.SourceSpec{Kind: "entity-items", EntityKind: "person", CreditRole: view.creditRole}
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
