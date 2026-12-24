// Package audiobook is the first-party Audiobook domain plugin for Beamfall
// Core: a purely declarative bundle — Entity Kinds, a home Layout, and
// official/open scrapers — written against the fixed vocabularies the plugin
// SDK exposes. It adds no schema and no query strings. The audio media class,
// resume eligibility, and the engagement-backed Source kinds it leans on
// already live in Core; this bundle only uses them. Audiobook vocabulary lives
// here, in an independent plugin module, rather than in Core; the matching
// multi-file parser hook lives alongside this bundle in parse.go.
//
// Entity model: an audiobook is ONE Media — "Audiobook" is a display label,
// never a schema identifier, and never a container of chapter-Media. A
// multi-file book is that one Media's ordered Parts; chapters are Markers. So
// "Book" is NOT an Entity Kind. The Kinds are: one Person archetype for all
// humans (Author/Narrator are credit-relation attributes, never separate
// Kinds — the self-narrating-author case); Series, an ordered container whose
// sequence is a relation attribute that MUST allow fractional order ("Book
// 4.5" — carried as a string relation attribute, since relation attributes are
// free-form strings and need no schema); and a flat Genre category. Publisher
// is a Media field, not a Kind.
package audiobook

import sdk "github.com/beamfall/plugin-sdk"

const openLibraryMaxAuthorLookups = 16

// Bundle returns the Audiobook plugin's declarative contribution.
func Bundle() sdk.Bundle {
	return sdk.Bundle{
		ID:             "audiobook",
		Version:        "0.1.4",
		SDKFloor:       "0.7.1",
		SDKCeiling:     "0.7.1",
		PlayerSpecs:    playerSpecs(),
		FileManagement: fileManagementSpec(),
		DisplayName:    sdk.LocaleString{"en": "Audiobooks", "fr": "Livres audio"},
		// An audiobook is one Media — display label only, never a schema
		// identifier.
		MediaLabel:   sdk.LocaleString{"en": "Audiobook", "fr": "Livre audio"},
		MediaClasses: []string{"audio"},
		LibraryTypes: []sdk.LibraryTypeSpec{
			{
				ID:          "audiobooks",
				DisplayName: sdk.LocaleString{"en": "Audiobooks", "fr": "Livres audio"},
				Description: sdk.LocaleString{
					"en": "Books read aloud, with chapters and your place kept.",
					"fr": "Des livres lus à voix haute, avec chapitres et reprise.",
				},
				Icon:  "book",
				Group: sdk.LibraryGroupLocal,
				Setup: sdk.LibrarySetupSpec{
					Kind:    sdk.LibrarySetupFolder,
					Folders: sdk.LibraryFolderRange{Min: 1},
					Fields: []sdk.LibrarySetupField{
						{
							Name:       "google-books-api-key",
							Type:       sdk.SetupFieldSecret,
							Label:      sdk.LocaleString{"en": "Google Books API key", "fr": "Clé d'API Google Books"},
							Advanced:   true,
							Secret:     true,
							Credential: googleBooksCredential(),
							Description: sdk.LocaleString{
								"en": "Optional. Your own key adds Google Books to book lookups. Stored write-only.",
								"fr": "Facultatif. Votre propre clé ajoute Google Books aux recherches de livres. Stockée en écriture seule.",
							},
						},
					},
				},
			},
		},
		// Audiobooks resume mid-play, like podcast episodes — the one place the
		// audio no-resume default is wrong (resume eligibility is declarative,
		// not a class convention). One book is one logical timeline across its
		// Parts, so one resume position. A book also plays alone (ADR-0055
		// §2.4): it never auto-advances into the next book, nor another item
		// into it — unlike podcast episodes, which resume but keep queueing.
		Engagement: sdk.Engagement{ResumeMedia: boolPtr(true), PlaysAlone: true},
		CreditRoles: []sdk.CreditRoleSpec{
			{ID: RoleAuthor, Label: sdk.LocaleString{"en": "Author", "fr": "Auteur"}},
			{ID: RoleNarrator, Label: sdk.LocaleString{"en": "Narrator", "fr": "Narrateur"}},
			{ID: RoleTranslator, Label: sdk.LocaleString{"en": "Translator", "fr": "Traducteur"}},
		},
		// The open scrapers do not supply narrators. The scan-side tag reader
		// fills the text Media field, and MapHydration adds narrator Person credits.
		// ISBN/ASIN are identification keys the scrapers look up against.
		MediaFields: []sdk.FieldSpec{
			{Name: "author", Type: "text",
				Label: sdk.LocaleString{"en": "Author", "fr": "Auteur"}},
			{Name: "narrator", Type: "text", Filterable: true,
				Label: sdk.LocaleString{"en": "Narrator", "fr": "Narrateur"}},
			{Name: "publisher", Type: "text",
				Label: sdk.LocaleString{"en": "Publisher", "fr": "Éditeur"}},
			{Name: "isbn", Type: "text",
				Label: sdk.LocaleString{"en": "ISBN", "fr": "ISBN"}},
			{Name: "asin", Type: "text",
				Label: sdk.LocaleString{"en": "ASIN", "fr": "ASIN"}},
			{Name: "subtitle", Type: "text",
				Label: sdk.LocaleString{"en": "Subtitle", "fr": "Sous-titre"}},
			{Name: "language", Type: "text", Filterable: true,
				Label: sdk.LocaleString{"en": "Language", "fr": "Langue"}},
			{Name: "abridged", Type: "flag",
				Label: sdk.LocaleString{"en": "Abridged", "fr": "Abrégé"}},
			{Name: "release-date", Type: "date", Sortable: true,
				Label: sdk.LocaleString{"en": "Release Date", "fr": "Date de sortie"}},
			// Set by Core's hydration seam once a book's tag-derived credits,
			// series and genres are written (hydrate.go).
			{Name: HydratedField, Type: "flag",
				Label: sdk.LocaleString{"en": "Hydrated From Tags", "fr": "Enrichi depuis les tags"}},
			// Core's sidecar seam records each applied metadata.json, OPF,
			// desc.txt and reader.txt parse here (sidecar.go, CORE-3020).
			{Name: SidecarSignatureField, Type: "text",
				Label: sdk.LocaleString{"en": "Sidecar Signature", "fr": "Signature des fichiers annexes"}},
			// Core's hydration seam records the key a book was last hydrated
			// from here, so a re-tagged book re-hydrates (rehydrate.go, CORE-3021).
			{Name: HydratedFingerprintField, Type: "text",
				Label: sdk.LocaleString{"en": "Hydration Fingerprint", "fr": "Empreinte d'enrichissement"}},
		},
		LockableMediaFields: []string{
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
		},
		MediaSubtitle: []sdk.LocaleString{
			{"en": "Book {sequence}", "fr": "Tome {sequence}"},
			{"en": "{subtitle}", "fr": "{subtitle}"},
			{"en": "Narrated by {narrator}", "fr": "Lu par {narrator}"},
		},
		EntityKinds: []sdk.EntityKind{
			{
				// One Kind for all humans: Author and Narrator
				// are credit-relation attributes, never separate Kinds — a
				// self-narrating author (Tina Fey) is one Person with both roles.
				// The Person browse split "Wrote"/"Narrated" uses the
				// relation `role` attribute, the Music Artist "Albums"/"Appears
				// on" precedent.
				Name:              KindPerson,
				DisplayName:       sdk.LocaleString{"en": "Person", "fr": "Personne"},
				PluralDisplayName: sdk.LocaleString{"en": "People", "fr": "Personnes"},
				Archetype:         "person",
				Fields: []sdk.FieldSpec{
					{Name: "sort-name", Type: "text",
						Label: sdk.LocaleString{"en": "Sort Name", "fr": "Nom de tri"}},
					{Name: "biography", Type: "text", Searchable: true,
						Label: sdk.LocaleString{"en": "Biography", "fr": "Biographie"}},
				},
				Relations: []sdk.RelationSpec{
					// Person → Media credit. The role attribute stores comma-separated
					// role IDs when the same Person has multiple credits on the book.
					{Name: RelationCreditedOn, ToKind: sdk.MediaKindName, Attributes: []string{AttributeRole}},
				},
			},
			{
				// Series: ordered Book Media. OrderedChildren carries the "Next
				// in series" walk (no auto-advance — a client affordance, not
				// structure). The per-book sequence is a relation attribute that
				// MUST allow fractional order ("Book 4.5" novellas): the `sequence` attribute below is a
				// free-form string, so "4.5" is representable with zero schema —
				// the integer sort_order column (OrderedChildren) is the coarse
				// play order; the fractional sequence is the displayed/sorted
				// book number the client orders by.
				Name:              KindSeries,
				DisplayName:       sdk.LocaleString{"en": "Series", "fr": "Série"},
				PluralDisplayName: sdk.LocaleString{"en": "Series", "fr": "Séries"},
				Archetype:         "container",
				OrderedChildren:   true,
				Fields: []sdk.FieldSpec{
					{Name: "summary", Type: "text", Searchable: true,
						Label: sdk.LocaleString{"en": "Summary", "fr": "Résumé"}},
				},
				Relations: []sdk.RelationSpec{
					// Series → Media: the per-book membership link. `sequence`
					// is the fractional book number ("1", "2", "4.5") — a string
					// attribute, never an integer, so half-numbered novellas fit.
					// The Author of a Series is derived from its
					// books' Person credits, not a separate relation.
					{Name: RelationContainsBook, ToKind: sdk.MediaKindName, Attributes: []string{AttributeSequence}},
				},
			},
			{
				// Flat, like the Music Genre Kind; no genre hierarchy.
				Name:              KindGenre,
				DisplayName:       sdk.LocaleString{"en": "Genre", "fr": "Genre"},
				PluralDisplayName: sdk.LocaleString{"en": "Genres", "fr": "Genres"},
				Archetype:         "category",
				Relations: []sdk.RelationSpec{
					// Genre → Media: the per-book genre link scrapers hydrate.
					{Name: RelationGenreOf, ToKind: sdk.MediaKindName},
				},
			},
		},
		// Home Layout. Audiobooks resume, so continue-listening leads —
		// unlike Music. Section titles use the locale-map form with English
		// and French strings.
		Layouts: []sdk.LayoutSpec{{ID: "home", Role: "browse", Sections: []sdk.SectionSpec{
			{
				// Backed by the Engagement.ResumeMedia override above: audiobook
				// audio stores resume positions.
				ID:          "continue-listening",
				Kind:        "shelf",
				Title:       sdk.LocaleString{"en": "Continue Listening", "fr": "Reprendre l'écoute"},
				ArtworkSlot: "poster",
				Source:      sdk.SourceSpec{Kind: "continue-watching"},
			},
			{
				// The first unfinished book of each series the Profile has
				// started, in sequence order (core's next-up Source). It only
				// lists the book: nothing auto-plays (ADR-0055 §2.4).
				ID:          "next-in-series",
				Kind:        "shelf",
				Title:       sdk.LocaleString{"en": "Next in Series", "fr": "Suite de la série"},
				ArtworkSlot: "poster",
				Source:      sdk.SourceSpec{Kind: "next-up"},
			},
			{
				ID:          "recently-added",
				Kind:        "shelf",
				Title:       sdk.LocaleString{"en": "Recently Added", "fr": "Ajouts récents"},
				ArtworkSlot: "poster",
				Source:      sdk.SourceSpec{Kind: "recently-added"},
			},
			{
				ID:          "series",
				Kind:        "grid",
				Title:       sdk.LocaleString{"en": "Series", "fr": "Séries"},
				ArtworkSlot: "poster",
				Source:      sdk.SourceSpec{Kind: "entity-items", EntityKind: "series"},
			},
			{
				ID:          "authors",
				Kind:        "shelf",
				Title:       sdk.LocaleString{"en": "Authors", "fr": "Auteurs"},
				ArtworkSlot: "portrait",
				Source:      sdk.SourceSpec{Kind: "entity-items", EntityKind: KindPerson, CreditRole: RoleAuthor},
			},
			{
				ID:          "narrators",
				Kind:        "shelf",
				Title:       sdk.LocaleString{"en": "Narrators", "fr": "Narrateurs"},
				ArtworkSlot: "portrait",
				Source:      sdk.SourceSpec{Kind: "entity-items", EntityKind: KindPerson, CreditRole: RoleNarrator},
			},
			{
				ID:          "genres",
				Kind:        "shelf",
				Title:       sdk.LocaleString{"en": "Genres", "fr": "Genres"},
				ArtworkSlot: "poster",
				Source:      sdk.SourceSpec{Kind: "entity-items", EntityKind: KindGenre},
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
					{SortKey: "person-relation", SortCreditRole: RoleAuthor},
					{SortKey: "person-relation", SortCreditRole: RoleNarrator},
					{SortKey: "recently-added"},
					{SortKey: "recently-played"},
				},
				DefaultSortKey: &sdk.SortKeySpec{SortKey: "title"},
			},
		}}},
		// Home row candidates (ADR-0251 §3.4). Continue Listening and Next in
		// Series are Suggested for the default Home; Recently Added is offered
		// in the row catalog.
		HomeRows: []sdk.HomeRowSpec{
			{
				SectionSpec: sdk.SectionSpec{
					ID:          "continue-listening",
					Kind:        "shelf",
					Title:       sdk.LocaleString{"en": "Continue Listening", "fr": "Reprendre l'écoute"},
					ArtworkSlot: "poster",
					Source:      sdk.SourceSpec{Kind: "continue-watching"},
				},
				Suggested: true,
			},
			{
				SectionSpec: sdk.SectionSpec{
					ID:          "next-in-series",
					Kind:        "shelf",
					Title:       sdk.LocaleString{"en": "Next in Series", "fr": "Suite de la série"},
					ArtworkSlot: "poster",
					Source:      sdk.SourceSpec{Kind: "next-up"},
				},
				Suggested: true,
			},
			{
				SectionSpec: sdk.SectionSpec{
					ID:          "recently-added",
					Kind:        "shelf",
					Title:       sdk.LocaleString{"en": "Recently Added", "fr": "Ajouts récents"},
					ArtworkSlot: "poster",
					Source:      sdk.SourceSpec{Kind: "recently-added"},
				},
			},
		},
		// Official/open scrapers only — no Audible, no Audnexus: Audible has no
		// public API, and an operator who wants another source adds their own
		// scraper (scrapers are declarative data). iTunes and Open Library are
		// keyless public endpoints; Google Books takes an operator-supplied API
		// key. They are book-centric and carry no narrator/duration (an accepted
		// trade-off: tags are the dependable narrator source) — so none maps the narrator
		// Media field; identification enriches title/summary/author/genre (and
		// Google Books also supplies subtitle and language), while the scan-side
		// tag reader fills narrator.
		Scrapers: []sdk.ScraperSpec{
			{
				// iTunes Search API, audiobook endpoint (media=audiobook).
				// Keyless, rate-limited. Both /search and /lookup return
				// {"resultCount": N, "results": [{collectionId, collectionName,
				// artistName, description, releaseDate, artworkUrl100,
				// primaryGenreName}, …]}. Search resolves SearchFieldMap /
				// SearchArtworkMap against each element of CandidatesPath
				// ("results"), whereas Lookup resolves FieldMap / ArtworkMap /
				// EntityMaps against the top-level document (hence "results.0.").
				ID:              "itunes-audiobook",
				DisplayName:     sdk.L("Apple Books (iTunes Search)"),
				Kind:            "http-json",
				Endpoint:        "https://itunes.apple.com",
				SearchTemplate:  "/search?media=audiobook&term={query}",
				CandidatesPath:  "results",
				CandidateIDPath: "collectionId",
				LookupTemplate:  "/lookup?id={id}",
				SearchFieldMap: map[string]string{
					"title":        "collectionName",
					"media.author": "artistName",
					"summary":      "description",
					"year":         "releaseDate",
				},
				SearchArtworkMap: map[string]string{
					"poster": "artworkUrl100",
				},
				FieldMap: map[string]string{
					"title":        "results.0.collectionName",
					"media.author": "results.0.artistName",
					// description is occasional on the audiobook endpoint.
					"summary": "results.0.description",
					// releaseDate is ISO-8601 → year transform.
					"year": "results.0.releaseDate",
				},
				Transforms: map[string]string{"year": "year-from-date"},
				ArtworkMap: map[string]string{
					// 100px square art (the only size this endpoint returns);
					// rendered square via the poster slot.
					"poster": "results.0.artworkUrl100",
				},
				// Author hydration: artistName is the book's author. genre is
				// primaryGenreName. NamePath empty means the resolved scalar IS
				// the name.
				EntityMaps: []sdk.EntityMap{
					{Kind: "person", Relation: "credited-on", Path: "results.0.artistName"},
					{Kind: "genre", Relation: "genre-of", Path: "results.0.primaryGenreName"},
				},
				// ~1 request/18s (iTunes Search API rate-limit guidance).
				MinRequestIntervalMS: 18000,
			},
			{
				// Google Books: operator API key, named by
				// AuthRef (Console config field), never embedded; travels as the
				// classic ?key= query parameter. GET /volumes?q={query} →
				// {"items": [{id, volumeInfo: {title, subtitle, description, publishedDate,
				// language, authors:[…], categories:[…], imageLinks:{thumbnail}}}, …]}. The
				// chosen item's id feeds GET /volumes/{id} (same volumeInfo
				// shape), so one FieldMap serves both legs. media.author is not
				// mapped: a FieldMap path reads one scalar, and writing back only
				// the first of several authors would drop the rest.
				ID:              "google-books",
				DisplayName:     sdk.L("Google Books"),
				Kind:            "http-json",
				Endpoint:        "https://www.googleapis.com/books/v1",
				AuthRef:         "google-books-api-key",
				OptionalAuth:    true,
				AuthStyle:       "query:key",
				SearchTemplate:  "/volumes?q={query}",
				CandidatesPath:  "items",
				CandidateIDPath: "id",
				LookupTemplate:  "/volumes/{id}",
				LookupByIDTemplate: map[string]string{
					"isbn": "/volumes?q=isbn:{id}&maxResults=1",
				},
				LookupByIDRecordIDPaths: map[string]string{"isbn": "items.0.id"},
				FieldMap: map[string]string{
					"title":          "volumeInfo.title",
					"summary":        "volumeInfo.description",
					"media.subtitle": "volumeInfo.subtitle",
					"media.language": "volumeInfo.language",
					// publishedDate is "YYYY" or "YYYY-MM-DD" → year transform.
					"year": "volumeInfo.publishedDate",
				},
				Transforms: map[string]string{"year": "year-from-date"},
				ArtworkMap: map[string]string{
					// imageLinks.thumbnail is an absolute books.google.com URL.
					"poster": "volumeInfo.imageLinks.thumbnail",
				},
				// authors and categories are arrays of plain strings — one
				// Entity per element, NamePath empty (the element scalar is the
				// name).
				EntityMaps: []sdk.EntityMap{
					{Kind: "person", Relation: "credited-on", Path: "volumeInfo.authors"},
					{Kind: "genre", Relation: "genre-of", Path: "volumeInfo.categories"},
				},
			},
			{
				// Open Library: keyless, no auth. Search is GET
				// /search.json?q={query} → {"docs": [{key, title, author_name:[…],
				// first_publish_year, subject:[…], cover_i}, …]}; the doc `key`
				// ("/works/OL123W") feeds the work lookup GET {key}.json. The
				// search docs and the work document diverge (the work document is
				// {title, description, subjects, covers:[…]}), so the search leg
				// gets its own SearchFieldMap/SearchArtworkMap.
				ID:              "open-library",
				DisplayName:     sdk.L("Open Library"),
				Kind:            "http-json",
				Endpoint:        "https://openlibrary.org",
				SearchTemplate:  "/search.json?q={query}",
				CandidatesPath:  "docs",
				CandidateIDPath: "key",
				// {key} is "/works/OL…W"; the lookup path is "{id}.json".
				LookupTemplate: "{id}.json",
				// Resolve editions to work keys so both identifiers use the
				// ordinary work description, cover and author mappings.
				LookupByIDTemplate: map[string]string{
					"isbn": "/search.json?isbn={id}&fields=key&limit=1",
					"asin": "/search.json?q=id_amazon:{id}&fields=key&limit=1",
				},
				LookupByIDRecordIDPaths: map[string]string{"isbn": "docs.0.key", "asin": "docs.0.key"},
				FieldMap: map[string]string{
					"title":   "title",
					"summary": "description||description.value",
					"year":    "first_publish_date",
				},
				Transforms: map[string]string{"year": "year-from-date"},
				ArtworkMap: map[string]string{
					"poster": "covers.0",
				},
				// Search docs are flat: title, author_name[], first_publish_year,
				// subject[]. The search-element maps carry that divergent shape.
				SearchFieldMap: map[string]string{
					"title": "title",
					"year":  "first_publish_year",
				},
				SearchArtworkMap: map[string]string{
					"poster": "cover_i",
				},
				ArtworkURLTemplates: map[string]string{
					"poster": "https://covers.openlibrary.org/b/id/{value}-L.jpg",
				},
				// Work lookup docs carry authors as keyed /authors/OL…A refs and
				// subjects as a flat string list. The generic EntityMap reference
				// lookup fetches each author doc by key; subjects hydrate Genre
				// directly. Search author_name[]/subject[] remain display-only
				// candidate data because Apply hydrates from lookup documents.
				EntityMaps: []sdk.EntityMap{
					{Kind: "person", Relation: "credited-on", Path: "authors", LookupIDPath: "author.key", LookupTemplate: "{id}.json", MaxLookups: openLibraryMaxAuthorLookups, NamePath: "name"},
					{Kind: "genre", Relation: "genre-of", Path: "subjects"},
				},
				// 1 request/s (Open Library rate-limit guidance).
				MinRequestIntervalMS: 1000,
			},
		},
		Importers: []sdk.ImporterSpec{
			{
				ID:          AudiobookshelfImporterID,
				DisplayName: sdk.L("Audiobookshelf"),
				Categories:  []string{sdk.CategoryWatchState},
				Input:       "export-file",
				Conflict:    "additive",
			},
		},
	}
}

func boolPtr(value bool) *bool {
	return &value
}

// googleBooksCredential declares the Google Books API key as an optional,
// server-scoped setup credential: each operator supplies their own key, and
// skipping it leaves book lookups on Open Library and iTunes alone (CORE-4282).
func googleBooksCredential() *sdk.SetupCredential {
	return &sdk.SetupCredential{
		Ref:         "google-books-api-key",
		Scope:       sdk.CredentialScopeServer,
		SignupURL:   "https://console.cloud.google.com/apis/credentials",
		SignupLabel: sdk.LocaleString{"en": "Get a Google Books API key", "fr": "Obtenir une clé d'API Google Books"},
		Degraded:    sdk.LocaleString{"en": "Book lookups use Open Library and iTunes only", "fr": "Les recherches de livres n'utilisent qu'Open Library et iTunes"},
	}
}
