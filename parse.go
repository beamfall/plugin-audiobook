// Package audiobook is the Audiobook filename/tag parser hook: it folds a
// leaf audio folder into one book's ordered Parts and extracts
// Author/Series/Title/sequence. It implements the scan-side FilenameParser
// seam via the plugin SDK rather than importing Core's scanner directly, so it
// can ship in this independent, AGPL-licensed plugin module.
//
// Metadata is tags-primary (in practice a well-tagged .m4b carries author/title/series), with the folder/filename
// convention "Author/Series ##/Title/" as the fallback. The parser reads the
// probe's container tags (album/artist/album_artist/track) when present and
// falls back to the path layout otherwise.
//
// A tag-supplied part ordinal, including 0 for prologues, also emits
// ParsedMedia.PartGroup as the leaf folder key. Core scan consumes only that
// explicit neutral shape; parsers that do not set PartGroup keep the historical
// one-file/one-Media import behavior.
//
// # Known heuristic limitations (digit-containing titles)
//
// The bare-numeric fallbacks (reLeadingOrdinal, reSeriesFolder) are purely
// lexical and cannot distinguish digits that are a real part/series ordinal
// from digits that belong to a title or year. Concretely, when tags are absent:
//   - A leading number on a filename is read as a part ordinal, so
//     "100 Years of Solitude.mp3" gets Index=100 and "1984.m4b" gets Index=1984.
//   - A series (grandparent) folder ending in a number is read as a series
//     position, so "Live at Wembley 95/" yields Sequence="95".
//
// These are accepted false positives, NOT a design goal. No strictly-dominating
// refinement exists: any rule that suppresses them (requiring a keyword, a
// separator, or a short remainder) also suppresses the dominant, pinned
// conventions this parser must keep — bare "01 - Chapter One" chapter files and
// bare "Mistborn 2" / "Series 4.5" series folders are structurally identical to
// the false positives above. Tags (album/track) resolve the ambiguity when
// present and always win. The conformance suite pins this behavior under
// "Known heuristic limitations" so any future change to the tradeoff is
// deliberate and visible rather than a silent regression.
package audiobook

import (
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	sdk "github.com/beamfall/plugin-sdk"
)

// PluginID must match bundle.go `ID: "audiobook"` — scan resolves the parser
// through the Library's plugin binding.
const PluginID = "audiobook"

// ClassAudiobook is the conventional `class` Media field value this plugin's
// books carry; written by the parser and implied by identification.
const ClassAudiobook = "audiobook"

// Parser implements scan.FilenameParser with stdlib-only tag/path heuristics.
type Parser struct{}

var (
	_ sdk.FilenameParser        = (*Parser)(nil)
	_ sdk.ContextFilenameParser = (*Parser)(nil)
	_ sdk.MediaFieldParser      = (*Parser)(nil)
)

// New returns a ready Parser.
func New() *Parser { return &Parser{} }

var (
	// A track ordinal at the start of a filename: "01 - ", "01.", "1 ",
	// "Track 03", "Chapter 12", "Part 2". The capture group is the number.
	// Case-insensitive ((?i)) so it matches the ORIGINAL string: callers slice
	// the input at the match offsets, and matching a strings.ToLower copy
	// instead would drift those byte offsets whenever lowering changes a
	// rune's encoded length (e.g. U+212A KELVIN SIGN → "k").
	// LIMITATION: a bare leading number is also matched on digit-titles
	// ("100 Years of Solitude", "1984") — see the package "Known heuristic
	// limitations" note before tightening this.
	reLeadingOrdinal      = regexp.MustCompile(`(?i)^(?:track|chapter|part|disc|cd|ch|pt)?[ ._-]*(\d{1,4})(?:\b|_)`)
	reFilenameDiscTrack   = regexp.MustCompile(`(?i)^(?:disc|disk|cd|tape)[ ._-]*(\d{1,3})[ ._/-]+(?:track|chapter|part|ch|pt)?[ ._-]*(\d{1,4})(?:\b|_)`)
	reTrailingPartOrdinal = regexp.MustCompile(`(?i)(?:^|[ ._(-]+)(?:part|chapter|track|pt|ch)[ ._-]*(\d{1,4})[\)\s]*$`)
	reKeywordOrdinalOnly  = regexp.MustCompile(`(?i)^(track|chapter|part|disc|disk|cd|ch|pt)[ ._-]*0*(\d{1,4})$`)
	reDigitsOnly          = regexp.MustCompile(`^0*(\d{1,4})$`)
	reNoiseSuffix         = regexp.MustCompile(`(?i)(?:\s*[\(\[\{][^)\]\}]*\b(?:unabridged|abridged|audiobook|mp3|m4b|m4a|aac|flac|ogg|opus|wma|cbr|vbr|retail|(?:\d+\s*)?kbps|read\s+by\b[^)\]\}]*|narrated\s+by\b[^)\]\}]*)[\)\]\}]|\s*[-–—]\s*(?:unabridged|abridged|audiobook|retail)\b)\s*$`)
	reBracketedDisc       = regexp.MustCompile(`(?i)(?:\s*[,\-–—]\s*|\s*)[\(\[\{]\s*(?:disc|disk|cd|tape)[ ._-]*0*([1-9]\d{0,2})\s*[\)\]\}]`)
	reTrailingDisc        = regexp.MustCompile(`(?i)(?:^|\s*[,\-–—]\s*|\s+)(?:disc|disk|cd|tape)[ ._-]*0*([1-9]\d{0,2})\s*$`)
	reInlineDisc          = regexp.MustCompile(`(?i)(?:^|[ ._/-]+)(?:disc|disk|cd|tape)[ ._-]*0*([1-9]\d{0,2})(?:$|[ ._/-]+)`)
	// "tape" between plain words, as in "The Tape 1 Mystery", is part of the
	// title. Every other inline marker numbers a disc, those that
	// reTapeSection finds ("Tape 1 Side A", "Tape 1 Chapter 2") included.
	reTapeInTitle      = regexp.MustCompile(`(?i)^[\pL\pN] +tape *\d{1,3} +\pL`)
	reTapeSection      = regexp.MustCompile(`(?i)^[\pL\pN] +tape *\d{1,3} +(?:(?:side|of)\b|(?:part|chapter|track|pt|ch)[ ._-]*\d)`)
	reTapeNumber       = regexp.MustCompile(`(?i)\btape *0*([1-9]\d{0,2})\b`)
	reLeadingDiscOnly  = regexp.MustCompile(`(?i)^(?:disc|disk|cd|tape)[ ._-]*0*[1-9]\d{0,2}(?:\b|_)`)
	reTrailingStemPart = regexp.MustCompile(`(?i)(?:(?:\s*[-–—]\s*|\s+)(?:part|chapter|disc|disk|cd|pt|ch)[ ._-]*\d{1,4}|\s*[-–—]\s*\d{1,3})\s*$`)
	// A series-position folder segment: "Series Name 03", "Series Name #4",
	// "Series Name Book 2", "Series Name BOOK 2", "Series Name 4.5". Captures
	// (name, sequence). The "book" keyword is matched case-insensitively
	// ((?i:...), scoped to that group only) so "Book"/"BOOK"/"book" all match;
	// the digit grammar and "#" form are untouched.
	// LIMITATION: also matches names ending in a year/number for non-series
	// reasons ("Live at Wembley 95") — see the package "Known heuristic
	// limitations" note before tightening this.
	reSeriesFolder = regexp.MustCompile(`^(.*?)[ -]+(?:(?i:book)[ -]*|#)?(\d{1,3}(?:\.\d{1,3})?)$`)

	// A disc subfolder of a multi-disc rip: "Disc 1", "disc01", "Disk 3",
	// "CD2", "CD 02". Captures the disc number; bookDir accepts 1–999. Only
	// these keywords qualify: "Part 1" or "Volume 2" folders are not discs.
	reDiscFolder = regexp.MustCompile(`(?i)^(?:disc|disk|cd)[ ._-]?(\d{1,3})$`)

	cleanNameReplacer = strings.NewReplacer(".", " ", "_", " ")
)

// discStride separates disc-qualified part ordinals: a part in disc d with
// track t has Index d*discStride + t. It exceeds every filename ordinal
// (reLeadingOrdinal reads at most four digits), so disc order always wins
// over track order; a track tag at or above it is not a valid ordinal in a
// disc folder.
const discStride = 10000

// Parse derives a best-guess ParsedMedia for one audiobook file. Tags win when
// present (tags-primary); the folder/filename convention is the
// fallback. ok is true only when a non-empty Title was derived.
//
// Field mapping onto the domain-agnostic seam (sdk.ParsedMedia, named by
// shape):
//   - Title    — the book title (tag "album", else the leaf folder name; a
//     disc subfolder's parent folder name, whatever the tags).
//   - Class    — always "audiobook" when a title is found (single MediaClass).
//   - Sequence — the book's position in its Series (folder "Series ## /");
//     empty when the book is not part of a recognised series.
//   - Index    — this file's part ordinal within the book (track tag, else a
//     leading filename number), 0 when single-file or unknown. In a disc
//     subfolder ("Title/Disc 2/") it is disc*discStride + that ordinal.
//   - PartGroup — the leaf folder key for ordered Parts when Index is known;
//     for a disc subfolder, its parent (the book folder).
func (p *Parser) Parse(path string, probe sdk.ParseProbe) (sdk.ParsedMedia, bool) {
	return parseFile(path, probe, sdk.ParseContext{})
}

func parseFile(path string, probe sdk.ParseProbe, context sdk.ParseContext) (sdk.ParsedMedia, bool) {
	var parsed sdk.ParsedMedia

	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	dir, disc := bookDir(path)
	leafFolder := filepath.Base(dir)

	tags := probe.Tags // lowercased keys (scan lowercases them)
	rawAlbum := strings.TrimSpace(tagValue(tags, "album"))
	effDisc := effectiveDisc(disc, stem, tags)
	_, fnDiscOrd, hasFnDisc := parseFilenameDiscTrack(stem)
	stemClean, _ := stripAndExtractDisc(stem)
	// A numbered part of several files is ordered by its tape even where the
	// tape reads as part of a title: a title gives every part the same number.
	// A file parsed alone cannot see whether its siblings' numbers restart.
	if effDisc == 0 && context.DirectoryMediaFileCount != sdk.DirectoryMediaFileCountSingle && numberedPart(stem, tags) {
		_, effDisc = stemTape(stem)
	}
	author := tagValue(tags, "album_artist", "artist")

	_, parsed.Sequence = seriesFromFolder(path)

	// 1. Title — tags-primary. The "album" tag is the book; "title" on a
	// per-chapter file is the chapter, so album wins for the book title.
	// Disc subfolders are the exception: the book folder titles them strictly from
	// path layout (ignoring embedded author/album tags), because rips often tag each
	// disc's album differently ("Novel (Disc 1)"), and an untagged fast-path rescan
	// of a single-file disc must still agree with multi-file disc folders.
	if disc > 0 {
		parsed.Title = cleanBookFolderTitle(leafFolder, "", bookParentFolder(dir, parsed.Sequence))
	} else if rawAlbum != "" {
		parsed.Title = cleanAlbumTitle(rawAlbum, author, bookParentFolder(dir, parsed.Sequence))
	}
	// A matching album can confirm a numeric filename is the title even
	// when we don't need the folder fallback. Keep disc folders separate.
	trimmedStem := strings.TrimSpace(stemClean)
	bareNumeric := reDigitsOnly.MatchString(trimmedStem)
	isAuthorFolder := false
	var folderTitle string
	if parsed.Title == "" || (disc == 0 && bareNumeric && parsed.Title == trimmedStem) {
		folderTitle = cleanBookFolderTitle(leafFolder, author, bookParentFolder(dir, parsed.Sequence))
		isAuthorFolder = folderIsAuthor(folderTitle, tags)
	}
	if book, ok := generatedBook(path); ok && parsed.Title == "" {
		parsed.Title = book.Title
	}
	if parsed.Title == "" {
		// No album tag: the leaf folder usually names the book (the
		// "Author/Series ##/Title/" convention). Two exceptions fall back to the
		// file stem (stripped of any leading part ordinal): a degenerate leaf
		// (cleanName == "" for a root-relative path), and a flat layout where the
		// file sits directly in the AUTHOR folder — proven when an author tag
		// (album_artist/artist) matches the leaf folder, so the folder is the
		// author and the title lives in the filename.
		if folderTitle == "" || isAuthorFolder {
			stemTitle := strings.TrimSpace(reTrailingStemPart.ReplaceAllString(stemClean, ""))
			if stemTitle == "" {
				stemTitle = stemClean
			}
			// Preserve an all-digit title (e.g. "1984.m4b") rather than
			// stripping it to "" and falling back to the author folder name.
			parsed.Title = firstNonEmpty(cleanName(stripLeadingOrdinal(stemTitle)), cleanName(stemTitle), folderTitle)
		} else {
			parsed.Title = folderTitle
		}
	}

	// 2. Part ordinal within the book (Index). The container "track" tag wins;
	// otherwise a leading number on the filename ("01 - Chapter One.mp3"). A
	// non-positive numerator (zero, negative, or missing) is not a valid part
	// ordinal, so it is treated as absent rather than clamped — this permits
	// the filename fallback below instead of parking the file in a bogus
	// Parts group at ordinal 0 or less.
	if track, total := trackTag(tags); track != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(track)); err == nil && validTrack(n, effDisc) {
			parsed.Index = n
			parsed.IndexEnd = atoi(total)
			parsed.PartGroup = filepath.Clean(dir)
		}
	}
	if parsed.PartGroup == "" && hasFnDisc && validTrack(fnDiscOrd, effDisc) {
		parsed.Index = fnDiscOrd
		parsed.PartGroup = filepath.Clean(dir)
	}
	// A numeric stem can name a standalone book, but in a multi-file
	// directory it supplies the part number even in a flat author layout.
	rootTitle := context.DirectoryMediaFileCount == sdk.DirectoryMediaFileCountSingle &&
		cleanName(leafFolder) == "" && parsed.Title == trimmedStem
	bareNumericFlatTitle := bareNumeric && (isAuthorFolder || rootTitle) &&
		context.DirectoryMediaFileCount != sdk.DirectoryMediaFileCountMultiple
	if parsed.PartGroup == "" && !bareNumericFlatTitle && !reLeadingDiscOnly.MatchString(stem) {
		if m := reLeadingOrdinal.FindStringSubmatch(stem); m != nil {
			if n := atoi(m[1]); validTrack(n, effDisc) {
				parsed.Index = n
				parsed.PartGroup = filepath.Clean(dir)
			}
		}
	}
	if parsed.PartGroup == "" {
		if m := reTrailingPartOrdinal.FindStringSubmatch(stem); m != nil {
			if n := atoi(m[1]); validTrack(n, effDisc) {
				parsed.Index = n
				parsed.PartGroup = filepath.Clean(dir)
			}
		}
	}
	// A disc subfolder, disc tag, or disc marker in album/filename qualifies the
	// ordinal so every disc's parts join one book in disc-then-track order. The
	// disc number alone orders a disc folder or single-file disc. A per-disc
	// track total does not bound the qualified Index, so it is dropped.
	if effDisc > 0 && parsed.PartGroup != "" {
		parsed.Index = effDisc*discStride + parsed.Index
		parsed.IndexEnd = 0
	} else if effDisc > 0 {
		parsed.Index = effDisc * discStride
		parsed.IndexEnd = 0
		parsed.PartGroup = filepath.Clean(dir)
	}

	// 3. Series position (Sequence) from the folder convention
	// "Author/Series ##/Title/" — the grandparent segment carries the series
	// name + number. The book title folder is the leaf (or the parent of a
	// disc subfolder); its parent is the "Series ##" segment.
	_, parsed.Sequence = seriesFromFolder(path)

	// 4. Book-folder grammar (CORE-3483): a series position, year and
	// identifiers in the folder name fill what neither tags nor the series
	// folder supplied.
	folder := folderEvidence(path, tags)
	if parsed.Sequence == "" {
		parsed.Sequence = folder.Sequence
	}
	parsed.Year = tagYear(tags)
	if parsed.Year == 0 {
		parsed.Year = folder.Year
	}
	parsed.Hints = scoringHints(folder, tags)
	setFolderIDs(&parsed, folderHints(folder, tags))

	if parsed.Title == "" {
		return sdk.ParsedMedia{}, false
	}
	parsed.Class = ClassAudiobook
	return parsed, true
}

// ParseWithContext validates per-file grouping inside multi-file directories when
// invoked without full-directory context. Full-directory ingestion uses
// ParseDirectory so partial tags and author-prefixed/unnumbered siblings stay
// grouped as one book.
func (p *Parser) ParseWithContext(path string, probe sdk.ParseProbe, context sdk.ParseContext) (sdk.ParsedMedia, bool) {
	parsed, ok := parseFile(path, probe, context)
	if context.DirectoryMediaFileCount == sdk.DirectoryMediaFileCountSingle && ok {
		dir, disc := bookDir(path)
		// A rescan parses an unchanged single-file folder without its tags,
		// so a lone file in a disc folder is ordered by the disc alone.
		if disc > 0 {
			parsed.Index = disc * discStride
		} else {
			stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			leafFolder := filepath.Base(dir)
			// Single counts only direct files. Keep explicit tracks for books
			// spanning subfolders, except a tag echoing the numeric title
			// itself ("1984/1984.m4b" with track=1984) without a track total.
			track, total := trackTag(probe.Tags)
			echoesTitle := reDigitsOnly.MatchString(stem) && track == stem && total == ""
			if (!validTrack(atoi(track), 0) || echoesTitle) &&
				effectiveDisc(0, stem, probe.Tags) == 0 &&
				strings.EqualFold(cleanName(stem), cleanName(leafFolder)) &&
				!reFilenameDiscTrack.MatchString(stem) &&
				!reTrailingPartOrdinal.MatchString(stem) &&
				!reKeywordOrdinalOnly.MatchString(stem) {
				parsed.Index = 0
				parsed.IndexEnd = 0
				parsed.PartGroup = ""
			}
		}
	}
	if context.DirectoryMediaFileCount != sdk.DirectoryMediaFileCountMultiple || !ok {
		return parsed, ok
	}
	if multiFileRefusal(path, probe, parsed) != "" {
		return sdk.ParsedMedia{}, false
	}
	return parsed, true
}

// Refusal reasons for a file in a multi-file directory. They name the evidence
// that is missing or conflicting, so a refused folder can be fixed cleanly.
const (
	RefusalTaggedWithoutBook    = "file has a part ordinal tag but no book (album) tag"
	RefusalTaggedWithoutOrdinal = "file has a book (album) tag but no positive part ordinal (track) tag"
	RefusalUntaggedNoPartNumber = "untagged file does not start with a positive part number"
	RefusalFolderNotBookTitle   = "untagged file's folder does not name the book"
	RefusalConflictingAlbumTags = "folder mixes files with conflicting book (album) tags"
)

// ContextRefusalReason returns why ParseWithContext refuses path, or "" when
// it accepts it or when Parse itself finds no title. Core discovers it through
// a consumer-owned interface to log and store the refusal reason.
func (p *Parser) ContextRefusalReason(path string, probe sdk.ParseProbe, context sdk.ParseContext) string {
	parsed, ok := parseFile(path, probe, context)
	if context.DirectoryMediaFileCount != sdk.DirectoryMediaFileCountMultiple || !ok {
		return ""
	}
	return multiFileRefusal(path, probe, parsed)
}

func multiFileRefusal(path string, probe sdk.ParseProbe, parsed sdk.ParsedMedia) string {
	album := strings.TrimSpace(tagValue(probe.Tags, "album"))
	rawTrack := strings.TrimSpace(tagValue(probe.Tags, "track", "tracknumber", "trck"))
	if album != "" || rawTrack != "" {
		track, _ := trackNumber(rawTrack)
		ordinal, err := strconv.Atoi(track)
		_, disc := bookDir(path)
		base := filepath.Base(path)
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		effDisc := effectiveDisc(disc, stem, probe.Tags)
		if rawTrack != "" && (err != nil || !validTrack(ordinal, effDisc)) {
			if album == "" {
				return RefusalTaggedWithoutBook
			}
			return RefusalTaggedWithoutOrdinal
		}
		if album != "" && (parsed.PartGroup == "" || parsed.Index%discStride <= 0) {
			return RefusalTaggedWithoutOrdinal
		}
		if parsed.Title == "" {
			return RefusalFolderNotBookTitle
		}
		return ""
	}
	// A disc folder's number alone orders a single-file disc; beside other
	// files each part still needs its own number when parsed in isolation.
	if parsed.PartGroup == "" || parsed.Index%discStride <= 0 {
		return RefusalUntaggedNoPartNumber
	}
	book, _ := bookDir(path)
	author := tagValue(probe.Tags, "album_artist", "artist")
	parent := filepath.Base(filepath.Dir(book))
	folder := cleanBookFolderTitle(filepath.Base(book), author, parent)
	if folder == "" {
		return RefusalFolderNotBookTitle
	}
	return ""
}

// ParseDirectory evaluates all non-image media files in a flat directory together.
// It groups a folder of audio files into one ordered book even with partial tags,
// author-prefixed or noise-suffixed folders, or mixed numbered/unnumbered names,
// refusing when files declare two or more distinct conflicting album tags, or
// when no tag, number or shared word ties them together (unrelatedFiles).
// When hasMediaSubdirs is true (disc subdirs alongside loose files) or fewer
// than two files exist, handled=false delegates back to per-file context parsing.
func (p *Parser) ParseDirectory(dir string, probes map[string]sdk.ParseProbe, hasMediaSubdirs bool) (map[string]sdk.ParsedMedia, string, bool) {
	if hasMediaSubdirs || len(probes) < 2 {
		return nil, "", false
	}
	paths := make([]string, 0, len(probes))
	for path := range probes {
		paths = append(paths, path)
	}
	slices.Sort(paths)

	// One file named by a preset identifies the folder for all of them.
	named := paths[0]
	if i := slices.IndexFunc(paths, func(path string) bool { _, ok := generatedBook(path); return ok }); i >= 0 {
		named = paths[i]
	}
	book, discDir := bookDir(named)
	leafFolder := filepath.Base(book)
	_, seq := seriesFromFolder(named)
	parentFolder := bookParentFolder(book, seq)

	dirTags := mergedDirectoryTags(paths, probes)
	dirAuthor := tagValue(dirTags, "album_artist", "artist")

	albums := directoryAlbums(paths, probes)
	albumTitles := map[string]string{}
	firstAlbumKey := ""
	albumAbridged := ""
	for _, path := range paths {
		rawAlbum := albums[path]
		if rawAlbum == "" {
			continue
		}
		if ed := albumAbridgement(rawAlbum); ed != "" {
			if albumAbridged == "" {
				albumAbridged = ed
			} else if albumAbridged != ed {
				return nil, RefusalConflictingAlbumTags, true
			}
		}
		cleaned := cleanAlbumTitle(rawAlbum, dirAuthor, parentFolder)
		if cleaned == "" {
			continue
		}
		key := albumComparisonKey(rawAlbum, dirAuthor, parentFolder)
		if key == "" {
			key = strings.ToLower(cleaned)
		}
		if _, exists := albumTitles[key]; !exists {
			if firstAlbumKey == "" {
				firstAlbumKey = key
			}
			albumTitles[key] = cleaned
		}
	}
	if len(albumTitles) > 1 {
		return nil, RefusalConflictingAlbumTags, true
	}

	var title string
	if discDir > 0 {
		title = cleanBookFolderTitle(leafFolder, "", parentFolder)
	} else if firstAlbumKey != "" {
		title = albumTitles[firstAlbumKey]
	} else if generated, ok := generatedBook(named); ok {
		title = generated.Title
	} else {
		folder := cleanBookFolderTitle(leafFolder, dirAuthor, parentFolder)
		if folder == "" || folderIsAuthor(folder, map[string]string{"artist": dirAuthor}) {
			title = firstNonEmpty(commonStemBookTitle(paths, dirAuthor), folder)
		} else {
			title = folder
		}
	}
	if title == "" {
		return nil, "", false
	}
	if discDir == 0 && firstAlbumKey == "" && unrelatedFiles(paths, probes) {
		return nil, RefusalUntaggedNoPartNumber, true
	}

	type entry struct {
		path     string
		base     string
		stem     string
		effDisc  int
		trackHas bool
		trackN   int
		fnHas    bool
		fnOrd    int
		discRank int
		ordHas   bool
		ord      int
	}
	entries := make([]entry, 0, len(paths))
	tapes := directoryTapes(paths)
	numbers, numbered := directoryNumbers(paths, probes)
	distinctDiscs := map[int]struct{}{}
	for _, path := range paths {
		base := filepath.Base(path)
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		tags := probes[path].Tags
		dt := discTag(tags)
		_, albumDisc := cleanAlbumAndDisc(albums[path], "", "")
		fnDisc, fnDiscOrd, hasFnDisc := parseFilenameDiscTrack(stem)
		_, stemDisc := stripAndExtractDisc(stem)
		if stemDisc == 0 {
			stemDisc = tapes[path]
		}
		// Numbers that already run through the whole folder outrank its tapes.
		if numbered {
			if _, tape := stemTape(stem); tape > 0 {
				stemDisc, fnDisc = 0, 0
			}
		}
		effDisc := dt
		if effDisc == 0 {
			effDisc = albumDisc
		}
		if effDisc == 0 && discDir == 0 && hasFnDisc {
			effDisc = fnDisc
		}
		if effDisc == 0 && discDir == 0 {
			effDisc = stemDisc
		}
		if effDisc > 0 && discDir == 0 {
			distinctDiscs[effDisc] = struct{}{}
		}

		trackN, trackHas := 0, false
		if tr, _ := trackTag(tags); tr != "" {
			if n, err := strconv.Atoi(tr); err == nil && n >= 0 {
				trackN, trackHas = n, true
			}
		}

		fnOrd, fnHas := 0, false
		switch {
		case hasFnDisc:
			fnOrd, fnHas = fnDiscOrd, true
		case !reLeadingDiscOnly.MatchString(stem) && reLeadingOrdinal.MatchString(stem):
			m := reLeadingOrdinal.FindStringSubmatch(stem)
			fnOrd, fnHas = atoi(m[1]), true
		case reTrailingPartOrdinal.MatchString(stem):
			m := reTrailingPartOrdinal.FindStringSubmatch(stem)
			fnOrd, fnHas = atoi(m[1]), true
		}

		entries = append(entries, entry{
			path:     path,
			base:     base,
			stem:     stem,
			effDisc:  effDisc,
			trackHas: trackHas,
			trackN:   trackN,
			fnHas:    fnHas,
			fnOrd:    fnOrd,
		})
	}

	singleDisc := 0
	if len(distinctDiscs) == 1 {
		for d := range distinctDiscs {
			singleDisc = d
		}
	}
	hasAnyDisc := len(distinctDiscs) > 0
	for i := range entries {
		e := &entries[i]
		switch {
		case discDir > 0:
			e.discRank = discDir
		case e.effDisc > 0:
			e.discRank = e.effDisc
		case !hasAnyDisc:
			e.discRank = 0
		case singleDisc > 0:
			e.discRank = singleDisc
		default:
			e.discRank = 1 << 30
		}
		if e.trackHas {
			e.ordHas, e.ord = true, e.trackN
		} else if e.fnHas {
			e.ordHas, e.ord = true, e.fnOrd
		}
		if n, ok := numbers[e.path]; numbered && ok {
			e.ord, e.ordHas = n, true
		}
	}

	slices.SortFunc(entries, func(a, b entry) int {
		if a.discRank != b.discRank {
			return cmpInt(a.discRank, b.discRank)
		}
		if a.ordHas != b.ordHas {
			if a.ordHas {
				return -1
			}
			return 1
		}
		if a.ord != b.ord {
			return cmpInt(a.ord, b.ord)
		}
		if a.fnHas != b.fnHas {
			if a.fnHas {
				return -1
			}
			return 1
		}
		if a.fnOrd != b.fnOrd {
			return cmpInt(a.fnOrd, b.fnOrd)
		}
		if c := naturalCompare(a.stem, b.stem); c != 0 {
			return c
		}
		if a.base != b.base {
			return strings.Compare(a.base, b.base)
		}
		return strings.Compare(a.path, b.path)
	})

	folder := folderEvidence(named, dirTags)
	if seq == "" {
		seq = folder.Sequence
	}
	year := tagYear(dirTags)
	if year == 0 {
		year = folder.Year
	}
	ids := folderHints(folder, dirTags)
	hints := scoringHints(folder, dirTags)

	groupKey := filepath.Clean(book)
	out := make(map[string]sdk.ParsedMedia, len(entries))
	for i, e := range entries {
		idx := i + 1
		if discDir > 0 {
			idx = discDir*discStride + i + 1
		}
		// A part's own tags outrank the ones the folder shares.
		partHints := scoringHints(folderName{}, probes[e.path].Tags)
		if partHints == nil {
			partHints = maps.Clone(hints)
		}
		for key, value := range hints {
			if partHints[key] == "" {
				partHints[key] = value
			}
		}
		parsed := sdk.ParsedMedia{
			Class:     ClassAudiobook,
			Title:     title,
			Sequence:  seq,
			Year:      year,
			Index:     idx,
			PartGroup: groupKey,
			Hints:     partHints,
		}
		setFolderIDs(&parsed, ids)
		out[e.path] = parsed
	}
	return out, "", true
}

// PartMarkerTitle returns the chapter-navigation label for one file in a
// parser-confirmed Parts group. The embedded per-track title is authoritative;
// otherwise the filename stem, without its ordering prefix, is the label. In a
// disc subfolder the filename label is prefixed with the disc ("Disc 2 · The
// Door"), and a bare-number file is labelled by disc and part ("Disc 2 · Part
// 3"), because part numbers restart on each disc. Core discovers this optional
// parser method through its consumer-owned interface, keeping audiobook
// vocabulary and filename heuristics inside the plugin.
func (p *Parser) PartMarkerTitle(path string, probe sdk.ParseProbe) string {
	if title := strings.TrimSpace(tagValue(probe.Tags, "title")); title != "" {
		return title
	}
	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	label := cleanName(stripLeadingOrdinal(stem))
	_, disc := bookDir(path)
	if disc == 0 {
		if label != "" {
			return label
		}
		return cleanOrdinalStemLabel(stem)
	}
	prefix := "Disc " + strconv.Itoa(disc)
	if label == "" {
		parsed, _ := p.Parse(path, probe)
		if part := parsed.Index % discStride; part > 0 {
			label = "Part " + strconv.Itoa(part)
		}
	}
	if label == "" {
		return prefix
	}
	return prefix + " · " + label
}

// ParseMediaFields derives flat Media fields from embedded tags. Tags are the
// narrator source because the official/open scrapers do not carry narrator
// reliably.
// The book folder's "{Narrator}" and "[ISBN]" fill a field no tag supplies.
// Explicit tags also populate asin, subtitle, language without folder inference.
// abridged is a flag field and is deliberately not emitted: flag-typed parser
// fields need core support first (core stores parsed values as text).
func (p *Parser) ParseMediaFields(path string, probe sdk.ParseProbe) []sdk.ParsedTextField {
	folder := folderEvidence(path, probe.Tags)
	var fields []sdk.ParsedTextField
	if narrator := firstNonEmpty(tagValue(probe.Tags, "narrator", "composer"), strings.Join(folder.Narrators, ", ")); narrator != "" {
		fields = append(fields, sdk.ParsedTextField{Name: "narrator", Text: narrator})
	}
	if authors := authorNames(bookCredits(lowerKeys(probe.Tags), folder)); authors != "" {
		fields = append(fields, sdk.ParsedTextField{Name: "author", Text: authors})
	}
	if isbn := firstNonEmpty(tagValue(probe.Tags, "isbn"), folder.ISBN); isbn != "" {
		fields = append(fields, sdk.ParsedTextField{Name: "isbn", Text: isbn})
	}
	if asin := tagValue(probe.Tags, asinTagKeys...); asin != "" {
		fields = append(fields, sdk.ParsedTextField{Name: "asin", Text: asin})
	}
	if subtitle := tagValue(probe.Tags, "subtitle", "tit3", "----:com.apple.itunes:subtitle"); subtitle != "" {
		fields = append(fields, sdk.ParsedTextField{Name: "subtitle", Text: subtitle})
	}
	if language := tagValue(probe.Tags, "language", "tlan", "----:com.apple.itunes:language"); language != "" {
		fields = append(fields, sdk.ParsedTextField{Name: "language", Text: language})
	}
	if publisher := tagValue(probe.Tags, "publisher", "tpub", "----:com.apple.itunes:publisher"); publisher != "" {
		fields = append(fields, sdk.ParsedTextField{Name: "publisher", Text: publisher})
	}
	return fields
}

// tagYear reads a leading four-digit year from the date tags, 0 when none.
func tagYear(tags map[string]string) int {
	raw := tagValue(tags, "date", "year", "originaldate", "releasedate")
	if len(raw) >= 4 && reFolderYear.MatchString(raw[:4]) {
		return atoi(raw[:4])
	}
	return 0
}

var asinTagKeys = []string{"asin", "audible_asin", "----:com.apple.itunes:asin"}

var reAlbumAbridged = regexp.MustCompile(`(?i)(?:[\(\[\{]|[-–—])\s*(unabridged|abridged)\b`)

func albumAbridgement(raw string) string {
	if m := reAlbumAbridged.FindStringSubmatch(raw); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

// directoryAlbums returns each file's album tag. Albums that differ only in a
// tape number are the tapes of one book, whatever words follow the number, so
// that number is bracketed to read as a disc.
func directoryAlbums(paths []string, probes map[string]sdk.ParseProbe) map[string]string {
	albums := make(map[string]string, len(paths))
	distinct, masked := map[string]bool{}, map[string]bool{}
	for _, path := range paths {
		album := strings.TrimSpace(tagValue(probes[path].Tags, "album"))
		if album == "" {
			continue
		}
		albums[path] = album
		distinct[strings.ToLower(album)] = true
		masked[strings.ToLower(reTapeNumber.ReplaceAllLiteralString(album, "tape"))] = true
	}
	if len(distinct) > 1 && len(masked) == 1 {
		for path, album := range albums {
			if _, disc := cleanAlbumAndDisc(album, "", ""); disc == 0 {
				albums[path] = reTapeNumber.ReplaceAllString(album, "[$0]")
			}
		}
	}
	return albums
}

// directoryTapes returns the tape number of each file whose name differs from a
// sibling's in that number, comparing the text before it. Such numbers order
// the files whatever words follow them.
func directoryTapes(paths []string) map[string]int {
	tapes, first, differs := map[string]int{}, map[string]int{}, map[string]bool{}
	prefix := func(path string) (string, int) {
		return stemTape(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	}
	for _, path := range paths {
		before, tape := prefix(path)
		if tape == 0 {
			continue
		}
		if first[before] == 0 {
			first[before] = tape
		}
		differs[before] = differs[before] || first[before] != tape
	}
	for _, path := range paths {
		if before, tape := prefix(path); differs[before] {
			tapes[path] = tape
		}
	}
	return tapes
}

// directoryNumbers returns the track tags of a folder's files, or else the
// leading numbers of their names, when those alone order a folder with tape
// numbers in its names: none repeats, every file has a tag, or every file with
// a tape has a leading number. Tracks that restart on each tape repeat, so
// there the tapes decide.
func directoryNumbers(paths []string, probes map[string]sdk.ParseProbe) (map[string]int, bool) {
	stem := func(path string) string {
		return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	track := func(path string) (int, bool) {
		raw, _ := trackTag(probes[path].Tags)
		n, err := strconv.Atoi(raw)
		return n, err == nil && n >= 0
	}
	leading := func(path string) (int, bool) {
		m := reLeadingOrdinal.FindStringSubmatch(stem(path))
		if m == nil || reLeadingDiscOnly.MatchString(stem(path)) {
			return 0, false
		}
		return atoi(m[1]), true
	}
	for i, number := range []func(string) (int, bool){track, leading} {
		numbers, seen, tapes, unique := map[string]int{}, map[int]bool{}, false, true
		for _, path := range paths {
			_, tape := stemTape(stem(path))
			tapes = tapes || tape > 0
			n, ok := number(path)
			if !ok {
				unique = unique && i > 0 && tape == 0
				continue
			}
			unique = unique && !seen[n]
			seen[n] = true
			numbers[path] = n
		}
		if tapes && unique {
			return numbers, true
		}
	}
	return nil, false
}

// stemTape returns the first tape number in a file name and the text before
// it, without the file's own leading number.
func stemTape(stem string) (before string, tape int) {
	name := strings.ToLower(cleanName(stripLeadingOrdinal(stem)))
	loc := reTapeNumber.FindStringSubmatchIndex(name)
	if loc == nil {
		return "", 0
	}
	return name[:loc[0]], atoi(name[loc[2]:loc[3]])
}

// numberedPart reports whether a track tag or the file name numbers the file.
func numberedPart(stem string, tags map[string]string) bool {
	track, _ := trackTag(tags)
	return track != "" || reTrailingPartOrdinal.MatchString(stem) ||
		!reLeadingDiscOnly.MatchString(stem) && reLeadingOrdinal.MatchString(stem)
}

func mergedDirectoryTags(paths []string, probes map[string]sdk.ParseProbe) map[string]string {
	merged := map[string]string{}
	for _, path := range paths {
		for k := range probes[path].Tags {
			if merged[k] == "" {
				merged[k] = strings.TrimSpace(probes[path].Tags[k])
			}
		}
	}
	return merged
}

// ProviderIDs drive direct lookup and carry only folder evidence; Hints are
// for search and scoring.
func setFolderIDs(parsed *sdk.ParsedMedia, hints map[string]string) {
	if len(hints) != 0 {
		parsed.ProviderIDs = maps.Clone(hints)
		parsed.HintSource = sdk.ParseHintSourceFilename
	}
}

// folderHints carries the folder's ASIN and ISBN as direct-lookup provider
// IDs, each only when no embedded tag names one: core lets a parser hint win
// over a tag, so the folder must defer here.
func folderHints(folder folderName, tags map[string]string) map[string]string {
	var hints map[string]string
	add := func(key, value string, tagKeys ...string) {
		if value == "" || tagValue(tags, tagKeys...) != "" {
			return
		}
		if hints == nil {
			hints = map[string]string{}
		}
		hints[key] = value
	}
	add("asin", folder.ASIN, asinTagKeys...)
	add("isbn", folder.ISBN, "isbn")
	return hints
}

// Core prefers parser hints to tags. Resolve embedded aliases before folder
// defaults, and skip invalid values individually so other hints survive.
func scoringHints(folder folderName, tags map[string]string) map[string]string {
	var hints map[string]string
	add := func(key, value string) {
		if value == "" || !utf8.ValidString(value) {
			return
		}
		if hints == nil {
			hints = map[string]string{}
		}
		hints[key] = value
		if sdk.ValidateParseHints(sdk.ParsedMedia{Hints: hints}) != nil {
			delete(hints, key)
		}
	}
	asin := firstNonEmpty(tagValue(tags, asinTagKeys...), folder.ASIN)
	if reFolderASIN.MatchString(strings.ToUpper(asin)) {
		add("asin", asin)
	}
	isbn := firstNonEmpty(tagValue(tags, "isbn"), folder.ISBN)
	if normalizedISBN(isbn) != "" {
		add("isbn", isbn)
	}
	add("author", tagValue(tags, "album_artist", "artist", "author"))
	add("narrator", tagValue(tags, "narrator", "composer"))
	if len(hints) == 0 {
		return nil
	}
	return hints
}

var wrapperFolders = map[string]bool{
	"audiobook": true,
	"audio":     true,
	"mp3":       true,
	"m4b":       true,
}

// bookDir returns the folder that names the book for the file at path, and the
// disc number when the file is in a disc subfolder ("Author/Title/Disc 2/")
// whose parent is a real folder: the parent is then the book folder. Wrapper
// subfolders ("Audiobook", "Audio", "MP3", "M4B", or a child folder whose
// cleaned title matches the parent folder's cleaned title) are also flattened
// onto the parent book folder, except a folder the naming presets made
// ("Voltaire/Voltaire - Candide") and one that alone names its edition.
func bookDir(path string) (string, int) {
	dir, disc := filepath.Dir(path), 0
	peelDisc := func(d string) (string, int) {
		if m := reDiscFolder.FindStringSubmatch(filepath.Base(d)); m != nil {
			n := atoi(m[1])
			p := filepath.Dir(d)
			if n > 0 && cleanName(filepath.Base(p)) != "" {
				return p, n
			}
		}
		return d, 0
	}
	if next, d := peelDisc(dir); d > 0 {
		dir, disc = next, d
	} else if _, ok := presetBook(dir, path); ok {
		return dir, 0
	}
	base := filepath.Base(dir)
	parent := filepath.Dir(dir)
	parentBase := filepath.Base(parent)
	// Keep the first path component as a library boundary, not a book.
	grandparent := filepath.Dir(parent)
	if cleanName(parentBase) != "" && grandparent != filepath.Dir(grandparent) {
		flattens := wrapperFolders[strings.ToLower(strings.TrimSpace(base))]
		if !flattens {
			edition := folderAbridgement(base)
			flattens = sameFolderTitle(dir, "") && (edition == "" || edition == folderAbridgement(parentBase))
		}
		if flattens {
			dir = parent
			if disc == 0 {
				if next, d := peelDisc(dir); d > 0 {
					dir, disc = next, d
				}
			}
		}
	}
	return dir, disc
}

// sameFolderTitle reports whether dir repeats the title of its parent folder.
// author is an author candidate for dir's own name.
func sameFolderTitle(dir, author string) bool {
	parent := filepath.Dir(dir)
	title := cleanBookFolderTitle(filepath.Base(dir), author, "")
	return title != "" && strings.EqualFold(title, cleanBookFolderTitle(filepath.Base(parent), "", filepath.Base(filepath.Dir(parent))))
}

func folderAbridgement(name string) string {
	return firstNonEmpty(albumAbridgement(name), parseFolderName(name, "", "").Abridged)
}

// workDir returns the title folder around an edition folder ("Dune" for
// "Dune/Dune (Unabridged)"), else book itself. The edition stays its own book;
// the title folder still carries what both editions share: the place under the
// series and author folders, the year and the identifiers.
func workDir(book string) string {
	parent := filepath.Dir(book)
	grandparent := filepath.Dir(parent)
	if grandparent != filepath.Dir(grandparent) && folderAbridgement(filepath.Base(book)) != "" &&
		folderAbridgement(filepath.Base(parent)) == "" && sameFolderTitle(book, filepath.Base(parent)) {
		return parent
	}
	return book
}

// validTrack reports whether n is a usable part ordinal from a track tag: it
// must be positive, and in a disc subfolder below discStride so the
// disc-qualified Index stays unambiguous.
func validTrack(n, disc int) bool {
	return n > 0 && (disc == 0 || n < discStride)
}

// trackNumber extracts the leading number and optional total from an ID3 track
// tag, which may be "5" or "5/12" (track-of-total). Returns "" when empty.
func trackNumber(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if track, total, ok := strings.Cut(raw, "/"); ok {
		return strings.TrimSpace(track), strings.TrimSpace(total)
	}
	return raw, ""
}

// stripLeadingOrdinal removes a leading "NN - " / "Track NN " prefix so a
// per-file fallback title is the chapter name, not the number. The regex is
// case-insensitive and matched against name itself, so loc is a valid byte
// offset into name (matching a lowercased copy would garble the slice for
// runes whose lowercase form has a different byte length).
func stripLeadingOrdinal(name string) string {
	loc := reLeadingOrdinal.FindStringIndex(name)
	if loc == nil || loc[0] != 0 {
		return name
	}
	return strings.TrimLeft(name[loc[1]:], " ._-")
}

// cleanName turns a raw path segment into a display string: `.`/`_` → spaces,
// whitespace collapsed. Degenerate path bases ("/", ".") that filepath.Base
// can yield for rootless or extension-only paths clean to "" — not a title.
func cleanName(raw string) string {
	if raw == "." || raw == string(filepath.Separator) {
		return ""
	}
	replaced := cleanNameReplacer.Replace(raw)
	return strings.Join(strings.Fields(replaced), " ")
}

func cleanSeriesSegment(raw string) string {
	if raw == "." || raw == string(filepath.Separator) {
		return ""
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(raw, "_", " ")), " ")
}

const seriesFolderPrefix = "Series - "

// seriesFromFolder reads the "Author/Series ##/Title/file" convention: the
// segment above the book folder names the series and carries its position.
// That is path's grandparent, or one level higher for a disc subfolder
// ("Author/Series ##/Title/Disc 1/file").
// Both results are "" when the segment does not match; name alone is "" for a
// bare-number segment ("03").
func seriesFromFolder(path string) (name, sequence string) {
	book, _ := bookDir(path)
	book = workDir(book)
	segment := filepath.Base(filepath.Dir(book))
	// The series-aware preset groups books under one marked folder and
	// sorts them by the optional position at the start of each book folder.
	if series, ok := strings.CutPrefix(segment, seriesFolderPrefix); ok {
		position, _, found := strings.Cut(filepath.Base(book), " - ")
		if m := reFolderSequenceSegment.FindStringSubmatch(position); found && m != nil {
			return strings.TrimSpace(series), m[1]
		}
		return strings.TrimSpace(series), ""
	}
	m := reSeriesFolder.FindStringSubmatch(cleanSeriesSegment(segment))
	if m == nil {
		return "", ""
	}
	return strings.TrimSpace(m[1]), m[2]
}

// folderIsAuthor reports whether a leaf folder being used as the title fallback
// is really the author folder (a flat layout with no Title folder), evidenced by
// an author tag — album_artist, else artist — that matches it. In that layout
// the book title lives in the filename, not the folder.
func folderIsAuthor(folder string, tags map[string]string) bool {
	author := cleanName(tagValue(tags, "album_artist", "artist"))
	return author != "" && strings.EqualFold(author, folder)
}

func tagValue(tags map[string]string, keys ...string) string {
	for _, key := range keys {
		if v := strings.TrimSpace(tags[key]); v != "" {
			return v
		}
	}
	for _, want := range keys {
		bestKey := ""
		bestVal := ""
		for k, v := range tags {
			if strings.EqualFold(k, want) {
				if trimmed := strings.TrimSpace(v); trimmed != "" {
					if bestKey == "" || k < bestKey {
						bestKey = k
						bestVal = trimmed
					}
				}
			}
		}
		if bestVal != "" {
			return bestVal
		}
	}
	return ""
}

func bookParentFolder(book, seq string) string {
	book = workDir(book)
	parent := filepath.Base(filepath.Dir(book))
	if seq != "" || strings.HasPrefix(parent, seriesFolderPrefix) {
		if gp := filepath.Base(filepath.Dir(filepath.Dir(book))); gp != "" && gp != "." && gp != string(filepath.Separator) {
			return gp
		}
	}
	return parent
}

func trackTag(tags map[string]string) (string, string) {
	return trackNumber(tagValue(tags, "track", "tracknumber", "trck"))
}

func discTag(tags map[string]string) int {
	raw, _ := trackNumber(tagValue(tags, "disc", "discnumber", "discnum", "tpos"))
	n := atoi(raw)
	if n < 1 || n > 999 {
		return 0
	}
	return n
}

func effectiveDisc(dirDisc int, stem string, tags map[string]string) int {
	if dirDisc > 0 {
		return dirDisc
	}
	if dt := discTag(tags); dt > 0 {
		return dt
	}
	if _, albumDisc := cleanAlbumAndDisc(tagValue(tags, "album"), "", ""); albumDisc > 0 {
		return albumDisc
	}
	if fnDisc, _, ok := parseFilenameDiscTrack(stem); ok && fnDisc > 0 {
		return fnDisc
	}
	if _, stemDisc := stripAndExtractDisc(stem); stemDisc > 0 {
		return stemDisc
	}
	return 0
}

func stripNoiseSuffixes(s string) string {
	for {
		loc := reNoiseSuffix.FindStringIndex(s)
		if loc == nil {
			return strings.TrimSpace(s)
		}
		trimmed := strings.TrimSpace(s[:loc[0]])
		if trimmed == "" {
			return strings.TrimSpace(s)
		}
		s = trimmed
	}
}

func stripAndExtractDisc(s string) (string, int) {
	disc := 0
	cur := strings.TrimSpace(s)
	for {
		changed := false
		if loc := reBracketedDisc.FindStringSubmatchIndex(cur); loc != nil {
			if disc == 0 {
				disc = atoi(cur[loc[2]:loc[3]])
			}
			cur = strings.Join(strings.Fields(cur[:loc[0]]+" "+cur[loc[1]:]), " ")
			cur = strings.TrimRight(cur, " ,-–—")
			cur = strings.TrimSpace(cur)
			changed = true
		} else if loc := reTrailingDisc.FindStringSubmatchIndex(cur); loc != nil {
			if disc == 0 {
				disc = atoi(cur[loc[2]:loc[3]])
			}
			cur = strings.TrimSpace(cur[:loc[0]])
			changed = true
		} else if loc := inlineDisc(cur); loc != nil {
			if disc == 0 {
				disc = atoi(cur[loc[2]:loc[3]])
			}
			cur = strings.Join(strings.Fields(cur[:loc[0]]+" "+cur[loc[1]:]), " ")
			cur = strings.Trim(cur, " ,-–—")
			changed = true
		}
		if !changed {
			return cur, disc
		}
	}
}

// inlineDisc finds the first inline disc marker that is not a tape in a title.
func inlineDisc(s string) []int {
	for from := 0; ; {
		loc := reInlineDisc.FindStringSubmatchIndex(s[from:])
		if loc == nil {
			return nil
		}
		for i := range loc {
			loc[i] += from
		}
		_, size := utf8.DecodeLastRuneInString(s[:loc[0]])
		if at := s[loc[0]-size:]; !reTapeInTitle.MatchString(at) || reTapeSection.MatchString(at) {
			return loc
		}
		from = loc[3]
	}
}

func stripAuthorPrefix(s, author, parent string) string {
	for _, sep := range []string{" - ", " – ", " — "} {
		idx := strings.Index(s, sep)
		if idx <= 0 {
			continue
		}
		prefix := strings.TrimSpace(s[:idx])
		rest := strings.TrimSpace(s[idx+len(sep):])
		if rest == "" {
			continue
		}
		if matchesAuthorCandidate(prefix, author) || matchesAuthorCandidate(prefix, cleanName(parent)) {
			return rest
		}
	}
	return s
}

func matchesAuthorCandidate(prefix, candidate string) bool {
	p := cleanName(prefix)
	c := cleanName(candidate)
	if p == "" || c == "" {
		return false
	}
	if strings.EqualFold(p, c) {
		return true
	}
	if last, first, ok := strings.Cut(c, ","); ok {
		flipped := strings.TrimSpace(first) + " " + strings.TrimSpace(last)
		if strings.EqualFold(p, flipped) {
			return true
		}
	}
	return false
}

// cleanBookFolderTitle is a book folder's display title under the folder
// grammar (parseFolderName), with any remaining noise suffix removed.
func cleanBookFolderTitle(raw, author, parent string) string {
	return stripNoiseSuffixes(parseFolderName(raw, author, parent).Title)
}

func cleanAlbumTitle(raw, author, parent string) string {
	cleaned, _ := cleanAlbumAndDisc(raw, author, parent)
	return cleaned
}

func cleanAlbumAndDisc(raw, author, parent string) (string, int) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0
	}
	disc := 0
	stripStep := func(in string) string {
		for {
			s1 := stripNoiseSuffixes(in)
			s2, d := stripAndExtractDisc(s1)
			if disc == 0 && d > 0 {
				disc = d
			}
			if s2 == in {
				return s2
			}
			in = s2
		}
	}
	s = stripStep(s)
	s = stripAuthorPrefix(s, author, parent)
	s = stripStep(s)
	return strings.TrimSpace(s), disc
}

func albumComparisonKey(raw, author, parent string) string {
	cleaned := cleanAlbumTitle(raw, author, parent)
	return strings.ToLower(cleanName(cleaned))
}

func parseFilenameDiscTrack(stem string) (disc, track int, ok bool) {
	m := reFilenameDiscTrack.FindStringSubmatch(stem)
	if m == nil {
		return 0, 0, false
	}
	d := atoi(m[1])
	t := atoi(m[2])
	if d < 1 || d > 999 || t < 0 {
		return 0, 0, false
	}
	return d, t, true
}

func commonStemBookTitle(paths []string, author string) string {
	common := ""
	for _, path := range paths {
		base := filepath.Base(path)
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		candidate := stripAuthorPrefix(cleanName(stem), author, "")
		candidate = stripNoiseSuffixes(candidate)
		candidate = cleanName(stripLeadingOrdinal(candidate))
		candidate = strings.TrimSpace(reTrailingStemPart.ReplaceAllString(candidate, ""))
		if candidate == "" {
			continue
		}
		if common == "" {
			common = candidate
		} else if !strings.EqualFold(common, candidate) {
			return ""
		}
	}
	return common
}

// unrelatedFiles reports whether nothing says that the files of a folder are
// parts of one book: no track or disc tag, no digit in any name and no word,
// articles aside, that all the names share. An author's folder of single-file
// books looks like this ("The Martian.m4b" beside "Artemis.m4b").
func unrelatedFiles(paths []string, probes map[string]sdk.ParseProbe) bool {
	var shared map[string]bool
	for _, path := range paths {
		tags := probes[path].Tags
		stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if track, _ := trackTag(tags); track != "" || discTag(tags) > 0 || strings.ContainsFunc(stem, unicode.IsDigit) {
			return false
		}
		words := map[string]bool{}
		for _, word := range strings.FieldsFunc(strings.ToLower(stem), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) }) {
			if word != "the" && word != "a" && word != "an" && (shared == nil || shared[word]) {
				words[word] = true
			}
		}
		shared = words
	}
	return len(shared) == 0
}

func cleanOrdinalStemLabel(stem string) string {
	trimmed := strings.TrimSpace(strings.TrimRight(stem, " ._-"))
	if m := reKeywordOrdinalOnly.FindStringSubmatch(trimmed); m != nil {
		return normalizeOrdinalKeyword(m[1]) + " " + strconv.Itoa(atoi(m[2]))
	}
	if m := reDigitsOnly.FindStringSubmatch(trimmed); m != nil {
		return "Part " + strconv.Itoa(atoi(m[1]))
	}
	return cleanName(stem)
}

func normalizeOrdinalKeyword(kw string) string {
	switch strings.ToLower(kw) {
	case "cd":
		return "CD"
	case "pt", "part":
		return "Part"
	case "ch", "chapter":
		return "Chapter"
	case "track":
		return "Track"
	case "disc", "disk":
		return "Disc"
	default:
		return "Part"
	}
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func isASCIIDigit(r rune) bool {
	return r >= '0' && r <= '9'
}

func naturalCompare(a, b string) int {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		ra, wa := utf8.DecodeRuneInString(a[ia:])
		rb, wb := utf8.DecodeRuneInString(b[ib:])
		if isASCIIDigit(ra) && isASCIIDigit(rb) {
			endA := ia + wa
			for endA < len(a) {
				r, w := utf8.DecodeRuneInString(a[endA:])
				if !isASCIIDigit(r) {
					break
				}
				endA += w
			}
			endB := ib + wb
			for endB < len(b) {
				r, w := utf8.DecodeRuneInString(b[endB:])
				if !isASCIIDigit(r) {
					break
				}
				endB += w
			}
			na := strings.TrimLeft(a[ia:endA], "0")
			nb := strings.TrimLeft(b[ib:endB], "0")
			if len(na) != len(nb) {
				return cmpInt(len(na), len(nb))
			}
			if na != nb {
				return strings.Compare(na, nb)
			}
			// Longer zero-padded token after equal numeric value gets deterministic order.
			if endA-ia != endB-ib {
				return cmpInt(endA-ia, endB-ib)
			}
			ia, ib = endA, endB
			continue
		}
		la, lb := unicode.ToLower(ra), unicode.ToLower(rb)
		if la != lb {
			if la < lb {
				return -1
			}
			return 1
		}
		ia += wa
		ib += wb
	}
	return cmpInt(len(a)-ia, len(b)-ib)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" {
			return v
		}
	}
	return ""
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}
