package audiobook

import sdk "github.com/beamfall/plugin-sdk"

// fileManagementSpec declares how Audiobook Libraries organize book folders,
// match Audiobookshelf/booklet companion sidecars, write back tags, and flag
// disk hygiene issues.
func fileManagementSpec() *sdk.FileManagementSpec {
	return &sdk.FileManagementSpec{
		StorageBacked:  true,
		FolderUnitMode: "dedicated-media-dir",
		Presets: []sdk.NamingPresetSpec{
			{
				ID:          "series-aware",
				DisplayName: sdk.LocaleString{"en": "Author / Series / Title", "fr": "Auteur / Série / Titre"},
				// Repeat a known author in the book folder for untagged credit recovery.
				// The marked series folder also identifies series without a position.
				Template: `{media.author??"Unknown Author"}/[Series - {rel.contains-book.title}/][{rel.contains-book@attr.sequence|pad:2} - ][{media.author} - ]{title}[ ({year})][ (Read by {media.narrator})]/{title}[ - Part {partOrdinal|pad:2}].{ext}`,
				Default:  true,
			},
			{
				ID:          "flat-author-title",
				DisplayName: sdk.LocaleString{"en": "Author / Title (Flat)", "fr": "Auteur / Titre (plat)"},
				Template:    `{media.author??"Unknown Author"}/[{media.author} - ]{title}[ ({year})]/{title}[ - Part {partOrdinal|pad:2}].{ext}`,
			},
		},
		CompanionSidecars: []sdk.CompanionSidecarSpec{
			{
				Kind:       "artwork",
				MatchMode:  "folder-fixed",
				FixedNames: []string{"cover.jpg", "cover.jpeg", "cover.png", "cover.webp", "folder.jpg"},
				Extensions: []string{"jpg", "jpeg", "png", "webp"},
			},
			// Ahead of the fixed names, so "book.opf" beside "book.m4b" is
			// renamed with it.
			{
				Kind:            "metadata",
				MatchMode:       "stem-exact",
				Extensions:      []string{"opf"},
				RenameWithMedia: true,
			},
			// The host matches folder files by exact name only and claims them
			// only while the folder holds one book. LocalSidecar also reads any
			// other ".opf", which no match mode can express.
			{
				Kind:       "metadata",
				MatchMode:  "folder-fixed",
				FixedNames: []string{sidecarMetadataJSON, sidecarMetadataOPF, "book.opf", "content.opf", sidecarDescription, sidecarReader},
				Extensions: []string{"json", "opf", "txt"},
			},
			{
				Kind:            "auxiliary",
				MatchMode:       "stem-exact",
				Extensions:      []string{"cue"},
				RenameWithMedia: true,
				RewritePaths:    true,
			},
			{
				Kind:            "auxiliary",
				MatchMode:       "stem-exact",
				Extensions:      []string{"pdf"},
				RenameWithMedia: true,
			},
			{
				Kind:       "auxiliary",
				MatchMode:  "folder-fixed",
				FixedNames: []string{"booklet.pdf", "companion.pdf"},
				Extensions: []string{"pdf"},
			},
		},
		TagWriteback: &sdk.TagWritebackSpec{
			Formats:          []string{"json-sidecar", "opf-sidecar", "id3v2", "vorbis", "mp4"},
			EmbedArtworkSlot: "poster",
			FieldMappings: []sdk.TagFieldMappingSpec{
				{
					// Book title maps to album tags on audio files so multi-file
					// audiobooks keep their distinct per-chapter TIT2/TITLE/©nam
					// titles intact (PartMarkerTitle reads TIT2 first).
					Source: "title",
					FormatKeys: map[string]string{
						"json-sidecar": "title",
						"opf-sidecar":  "dc:title",
						"id3v2":        "TALB",
						"vorbis":       "ALBUM",
						"mp4":          "©alb",
					},
					MultiValue: "first",
					Writable:   true,
				},
				{
					Source: "media.subtitle",
					FormatKeys: map[string]string{
						"json-sidecar": "subtitle",
						"opf-sidecar":  "calibre:subtitle",
						"id3v2":        "TXXX:SUBTITLE",
						"vorbis":       "SUBTITLE",
						"mp4":          "----:com.apple.iTunes:SUBTITLE",
					},
					MultiValue: "first",
					Writable:   true,
				},
				{
					Source: "media.narrator",
					FormatKeys: map[string]string{
						"json-sidecar": "narrators",
						"opf-sidecar":  "dc:creator[nrt]",
						"id3v2":        "TCOM",
						"vorbis":       "NARRATOR",
						"mp4":          "©wrt",
					},
					MultiValue: "join-semicolon",
					Writable:   true,
				},
				{
					Source: "media.publisher",
					FormatKeys: map[string]string{
						"json-sidecar": "publisher",
						"opf-sidecar":  "dc:publisher",
						"id3v2":        "TPUB",
						"vorbis":       "PUBLISHER",
						"mp4":          "----:com.apple.iTunes:PUBLISHER",
					},
					MultiValue: "first",
					Writable:   true,
				},
				{
					Source: "media.isbn",
					FormatKeys: map[string]string{
						"json-sidecar": "isbn",
						"opf-sidecar":  "dc:identifier[ISBN]",
						"id3v2":        "TXXX:ISBN",
						"vorbis":       "ISBN",
						"mp4":          "----:com.apple.iTunes:ISBN",
					},
					MultiValue: "first",
					Writable:   true,
				},
				{
					Source: "media.asin",
					FormatKeys: map[string]string{
						"json-sidecar": "asin",
						"opf-sidecar":  "dc:identifier[ASIN]",
						"id3v2":        "TXXX:ASIN",
						"vorbis":       "ASIN",
						"mp4":          "----:com.apple.iTunes:ASIN",
					},
					MultiValue: "first",
					Writable:   true,
				},
				{
					Source: "media.language",
					FormatKeys: map[string]string{
						"json-sidecar": "language",
						"opf-sidecar":  "dc:language",
						"id3v2":        "TLAN",
						"vorbis":       "LANGUAGE",
						"mp4":          "----:com.apple.iTunes:LANGUAGE",
					},
					MultiValue: "first",
					Writable:   true,
				},
				{
					Source: "media.abridged",
					FormatKeys: map[string]string{
						"json-sidecar": "abridged",
						"opf-sidecar":  "meta[abridged]",
						"id3v2":        "TXXX:ABRIDGED",
						"vorbis":       "ABRIDGED",
						"mp4":          "----:com.apple.iTunes:ABRIDGED",
					},
					MultiValue: "first",
					Writable:   true,
				},
				{
					Source: "media.release-date",
					FormatKeys: map[string]string{
						"json-sidecar": "publishedDate",
						"opf-sidecar":  "dc:date",
						"id3v2":        "TDRC",
						"vorbis":       "DATE",
						"mp4":          "©day",
					},
					MultiValue: "first",
					Writable:   true,
				},
				// Hydration reads these before the player tags below, so an
				// edit has to replace them too. They come first so the player
				// tags win a tag readback.
				{
					Source:     "media.author",
					FormatKeys: map[string]string{"id3v2": "TPE2", "vorbis": "ALBUMARTIST", "mp4": "aART"},
					MultiValue: "join-semicolon",
					Writable:   true,
				},
				{
					Source:     "media.narrator",
					FormatKeys: map[string]string{"id3v2": "TXXX:NARRATOR", "vorbis": "NARRATOR", "mp4": "----:com.apple.iTunes:NARRATOR"},
					MultiValue: "join-semicolon",
					Writable:   true,
				},
				{
					Source: "media.author",
					FormatKeys: map[string]string{
						"json-sidecar": "authors",
						"opf-sidecar":  "dc:creator[aut]",
						"id3v2":        "TPE1",
						"vorbis":       "ARTIST",
						"mp4":          "©ART",
					},
					MultiValue: "join-semicolon",
					Writable:   true,
				},
				{
					Source: "rel.contains-book.title",
					FormatKeys: map[string]string{
						"json-sidecar": "series",
						"opf-sidecar":  "calibre:series",
						"id3v2":        "TXXX:SERIES",
						"vorbis":       "SERIES",
						"mp4":          "----:com.apple.iTunes:SERIES",
					},
					MultiValue: "first",
					Writable:   true,
				},
				{
					Source: "rel.contains-book@attr.sequence",
					FormatKeys: map[string]string{
						"json-sidecar": "seriesSequence",
						"opf-sidecar":  "calibre:series_index",
						"id3v2":        "TXXX:SERIES-PART",
						"vorbis":       "SERIES-PART",
						"mp4":          "----:com.apple.iTunes:SERIES-PART",
					},
					MultiValue: "first",
					Writable:   true,
				},
			},
		},
		HygieneRules: &sdk.DiskHygieneSpec{
			JunkGlobs:             []string{".DS_Store", "Thumbs.db", "desktop.ini", "*.tmp", "*.part"},
			FlagUnmatchedSidecars: true,
		},
	}
}
