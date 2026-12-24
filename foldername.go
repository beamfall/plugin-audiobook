package audiobook

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// folderName is what one book folder's name says about the book, read with
// Audiobookshelf's folder grammar plus the noise real libraries carry
// (CORE-3483). It is folder evidence only: every field ranks below embedded
// tags and sidecars, so callers use a field only when no tag supplies it.
type folderName struct {
	Title     string
	Subtitle  string
	Authors   []string
	Narrators []string
	Series    string
	Sequence  string
	Year      int
	ASIN      string
	ISBN      string
	// Abridged is "abridged", "unabridged" or "" when the name does not say.
	Abridged string
	// Preset marks the naming presets' layout, whose author text is exact.
	Preset bool
}

var (
	reFolderGroup = regexp.MustCompile(`[\[\(\{]([^\[\]\(\)\{\}]*)[\]\)\}]`)
	reFolderASIN  = regexp.MustCompile(`^B0[0-9A-Z]{8}$`)
	reFolderISBN  = regexp.MustCompile(`^(?:\d{9}[\dX]|97[89]\d{10})$`)
	reFolderYear  = regexp.MustCompile(`^(?:1[5-9]|20)\d{2}$`)
	// A format or quality marker: "M4B", "M4B - 64 Kbps", "V0", "What.cd".
	reFolderNoise = regexp.MustCompile(`(?i)^(?:[\s,/-]*(?:mp3|m4b|m4a|aac|flac|ogg|opus|wma|cbr|vbr|v[0-9]|retail|audiobook|audio\s*book|what\.cd|\d+\s*k(?:bps)?|kbps))+[\s,/-]*$`)
	// The same markers trailing an unbracketed name: "Title - mp3", "Title_mp3".
	reFolderTrailingNoise = regexp.MustCompile(`(?i)(?:\s*[-–—]\s*|\s+)(?:mp3|m4b|m4a|aac|flac|audiobook|unabridged|abridged|retail)$`)
	reFolderAbridged      = regexp.MustCompile(`(?i)^(un)?abridged$`)
	reFolderReadBy        = regexp.MustCompile(`(?i)^(?:read|narrated)\s+by\s+(.+)$`)
	// A series label in brackets: "Part of Your World, Book 2", "It Ends with
	// Us #2", "Throne of Glass 5", "Book 2".
	reFolderSeries = regexp.MustCompile(`(?i)^(.*?)[\s,]*(?:(?:book|bk|vol(?:ume)?)\.?\s*|#)?(\d{1,3}(?:\.\d{1,2})?)$`)
	// A whole segment that is a series position: "1", "Book 1", "Vol. 2".
	reFolderSequenceSegment = regexp.MustCompile(`(?i)^(?:(?:book|bk|vol(?:ume)?)\.?\s*)?(\d{1,3}(?:\.\d{1,2})?)$`)
	reFolderKeywordSequence = regexp.MustCompile(`(?i)^(?:book|bk|vol(?:ume)?)\.?\s*(\d{1,3}(?:\.\d{1,2})?)$`)
	// ABS "1. Title".
	reFolderDottedSequence = regexp.MustCompile(`^(\d{1,3})\.\s+(.+)$`)
	reFolderSeparator      = regexp.MustCompile(`\s+[-–—]+\s+`)
	reFolderBy             = regexp.MustCompile(`^(.+?)\s+by\s+(.+)$`)
	reFolderPartSegment    = regexp.MustCompile(`(?i)^(?:part|disc|disk|cd|chapter|vol(?:ume)?)\s*\d+$`)
	reFolderCredential     = regexp.MustCompile(`(?i)\s*,\s*(?:ph\.?\s?d\.?|m\.?d\.?|dr\.?|jr\.?|sr\.?)$`)
	reFolderInitial        = regexp.MustCompile(`(?:^|\s)\p{Lu}\.(?:\s|$)`)
)

// seriesLabelStopwords are bracket labels that read like a series position
// but number a part of one book.
var seriesLabelStopwords = map[string]bool{"part": true, "disc": true, "disk": true, "cd": true, "chapter": true, "pt": true}

// titleWords are lowercase words that mark a phrase as a title, not a name.
var titleWords = map[string]bool{
	"the": true, "of": true, "and": true, "a": true, "an": true, "in": true, "on": true,
	"to": true, "for": true, "with": true, "my": true, "your": true, "how": true,
	"why": true, "what": true, "is": true, "at": true, "from": true, "book": true,
}

// parseFolderName reads one book folder name. tagAuthor is the embedded
// author tag (album_artist, else artist) and parent the enclosing folder,
// which in "Author/Title/" layouts names the author; either may be "".
//
// Grammar, in order: bracket groups anywhere ("{Narrator}", "[ASIN]",
// "[ISBN]", "(1994)", "(Unabridged)", "[Series, Book 2]", "(M4B)") are
// classified and removed; trailing format noise ("- mp3") is removed; the rest
// splits on " - " into segments, where a year segment ("Author - 2023 -
// Title") and a leading series position ("1 - Title", "Book 1 - Title") are
// taken out. The author segment is the one matching tagAuthor or parent, else
// the one that reads as a person's name; the next segment is the title and
// any further segments the subtitle. A single segment "Title by Author" is
// split when the author reads as a name.
func parseFolderName(raw, tagAuthor, parent string) folderName {
	var out folderName
	s := normalizeFolderName(raw)
	if s == "" {
		return out
	}
	s = out.takeGroups(s)
	for {
		loc := reFolderTrailingNoise.FindStringIndex(s)
		if loc == nil || loc[0] == 0 {
			break
		}
		if word := strings.TrimLeft(s[loc[0]:], " -–—"); reFolderAbridged.MatchString(word) {
			out.setAbridged(word)
		}
		s = strings.TrimSpace(s[:loc[0]])
	}
	if m := reFolderDottedSequence.FindStringSubmatch(s); m != nil {
		out.Sequence, s = m[1], m[2]
	}

	parts := reFolderSeparator.Split(s, -1)
	var segments []string
	for i, seg := range parts {
		seg = strings.TrimSpace(seg)
		switch {
		case seg == "":
			continue
		case len(parts) > 1 && i < 2 && out.Year == 0 && reFolderYear.MatchString(seg):
			out.Year, _ = strconv.Atoi(seg)
			continue
		}
		segments = append(segments, seg)
	}
	if len(segments) > 1 && out.Sequence == "" {
		if m := reFolderSequenceSegment.FindStringSubmatch(segments[0]); m != nil {
			out.Sequence, segments = m[1], segments[1:]
		} else if m := reFolderKeywordSequence.FindStringSubmatch(segments[len(segments)-1]); m != nil {
			out.Sequence, segments = m[1], segments[:len(segments)-1]
		}
	}
	if len(segments) == 0 {
		return out
	}

	segments = out.takeAuthor(segments, tagAuthor, parent)
	if len(segments) == 1 && len(out.Authors) == 0 {
		if m := reFolderBy.FindStringSubmatch(segments[0]); m != nil {
			if sameAuthor(m[2], tagAuthor) || personScore(m[2]) > 0 {
				out.Authors = splitFolderAuthors(m[2])
				segments = []string{m[1]}
			}
		}
	}
	out.Title = segments[0]
	rest := segments[1:]
	// A part or disc marker numbers the book's pieces: it stays in the title
	// so sibling folders "Book - Part 1" and "Book - Part 2" keep apart.
	for len(rest) > 0 && reFolderPartSegment.MatchString(rest[0]) {
		out.Title += " - " + rest[0]
		rest = rest[1:]
	}
	out.Subtitle = strings.Join(rest, " - ")
	return out
}

// normalizeFolderName collapses whitespace and turns "_" into spaces; a name
// with no spaces at all ("Some.Book.Title") also has its dots replaced, while
// a spaced name keeps them ("Robert T. Kiyosaki"). "--" separates like " - ".
func normalizeFolderName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "." || raw == string(filepath.Separator) {
		return ""
	}
	s := strings.ReplaceAll(raw, "_", " ")
	if !strings.ContainsRune(s, ' ') {
		s = strings.ReplaceAll(s, ".", " ")
	}
	s = strings.ReplaceAll(s, "--", " - ")
	return strings.Join(strings.Fields(s), " ")
}

// takeGroups classifies and removes every bracket group it recognises; an
// unrecognised group stays in the name.
func (out *folderName) takeGroups(s string) string {
	var b strings.Builder
	last := 0
	for _, loc := range reFolderGroup.FindAllStringSubmatchIndex(s, -1) {
		if out.takeGroup(s[loc[0]], strings.TrimSpace(s[loc[2]:loc[3]])) {
			b.WriteString(s[last:loc[0]])
			b.WriteByte(' ')
			last = loc[1]
		}
	}
	b.WriteString(s[last:])
	cleaned := strings.Join(strings.Fields(b.String()), " ")
	return strings.Trim(cleaned, " ,-–—")
}

func (out *folderName) takeGroup(open byte, inner string) bool {
	compact := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(inner, "-", ""), " ", ""))
	compact = strings.TrimPrefix(compact, "ISBN:")
	compact = strings.TrimPrefix(compact, "ISBN")
	switch {
	case inner == "":
		return true
	case open == '{':
		out.Narrators = append(out.Narrators, splitFolderAuthors(inner)...)
	case reFolderASIN.MatchString(compact):
		out.ASIN = compact
	case reFolderISBN.MatchString(compact):
		out.ISBN = compact
	case reFolderYear.MatchString(inner):
		if out.Year == 0 {
			out.Year, _ = strconv.Atoi(inner)
		}
	case reFolderAbridged.MatchString(inner):
		out.setAbridged(inner)
	case reFolderNoise.MatchString(inner):
	case reFolderReadBy.MatchString(inner):
		out.Narrators = append(out.Narrators, splitFolderAuthors(reFolderReadBy.FindStringSubmatch(inner)[1])...)
	default:
		m := reFolderSeries.FindStringSubmatch(inner)
		if m == nil || out.Sequence != "" {
			return false
		}
		name := strings.TrimSpace(m[1])
		if seriesLabelStopwords[strings.ToLower(name)] || (name == "" && !strings.ContainsAny(strings.ToLower(inner), "#bv")) {
			return false
		}
		out.Series, out.Sequence = name, m[2]
	}
	return true
}

func (out *folderName) setAbridged(word string) {
	if out.Abridged == "" {
		out.Abridged = strings.ToLower(strings.TrimSpace(word))
	}
}

// takeAuthor removes the author segment and records it. Matching tagAuthor or
// parent decides first ("Title - Author" and "Author - Title" alike); else the
// end that reads as a person's name is the author, the first winning a tie
// ("Author - Title" is the common order). The fallback ignores whether a tag
// exists, so a tagless rescan titles the folder the same way. When neither end
// reads as a name, the folder is "Title - Subtitle".
func (out *folderName) takeAuthor(segments []string, tagAuthor, parent string) []string {
	if len(segments) < 2 {
		return segments
	}
	first, last := segments[0], segments[len(segments)-1]
	for _, candidate := range []string{tagAuthor, parent} {
		switch {
		case candidate == "":
		case sameAuthor(first, candidate):
			out.Authors = splitFolderAuthors(first)
			return segments[1:]
		case sameAuthor(last, candidate):
			out.Authors = splitFolderAuthors(last)
			return segments[:len(segments)-1]
		}
	}
	firstScore, lastScore := personScore(first), personScore(last)
	switch {
	case lastScore == 2 && firstScore < 2:
		out.Authors = splitFolderAuthors(last)
		return segments[:len(segments)-1]
	case firstScore > 0:
		out.Authors = splitFolderAuthors(first)
		return segments[1:]
	}
	return segments
}

// personScore rates how much s reads as a person's name: 2 for strong
// evidence ("Last, First", an initial "T.", a credential ", PhD"), 1 for two
// or three capitalised words with no title words or digits, else 0.
func personScore(s string) int {
	s = strings.TrimSpace(reFolderGroup.ReplaceAllString(s, " "))
	if s == "" || strings.ContainsFunc(s, unicode.IsDigit) {
		return 0
	}
	if names := personNonSlashSeparators.Split(s, -1); len(names) > 1 {
		score := 2
		for _, name := range names {
			score = min(score, personScore(name))
		}
		return score
	}
	if reFolderCredential.MatchString(s) {
		return 2
	}
	words := strings.Fields(s)
	if len(words) > 5 {
		return 0
	}
	if last, first, ok := strings.Cut(s, ","); ok && !strings.Contains(first, ",") {
		if n, m := len(strings.Fields(last)), len(strings.Fields(first)); n >= 1 && n <= 2 && m >= 1 && m <= 3 && capitalised(strings.Fields(s)) {
			return 2
		}
		return 0
	}
	if !capitalised(words) {
		return 0
	}
	if len(words) >= 2 && reFolderInitial.MatchString(s) {
		return 2
	}
	if len(words) >= 2 && len(words) <= 3 {
		return 1
	}
	return 0
}

func capitalised(words []string) bool {
	for _, word := range words {
		word = strings.Trim(word, ",.'’")
		if word == "" || titleWords[strings.ToLower(word)] {
			return false
		}
		if r := []rune(word)[0]; !unicode.IsUpper(r) {
			return false
		}
	}
	return true
}

// splitFolderAuthors splits a folder's author text on "&", "and", ";" and
// commas between full names, flipping "Last, First" and dropping credentials.
func splitFolderAuthors(raw string) []string {
	var names []string
	for _, entry := range parsePeople(raw, RoleAuthor) {
		if name := displayAuthor(entry.name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// displayAuthor turns "Erikson, Thomas" into "Thomas Erikson" and drops a
// credential suffix and any bracketed aside ("Mate (Mate), Gabor").
func displayAuthor(name string) string {
	name = strings.Join(strings.Fields(reFolderGroup.ReplaceAllString(name, " ")), " ")
	name = strings.TrimSpace(reFolderCredential.ReplaceAllString(name, ""))
	if last, first, ok := strings.Cut(name, ","); ok && !strings.Contains(first, ",") {
		name = strings.TrimSpace(first) + " " + strings.TrimSpace(last)
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(name, ".", ". ")), " ")
}

// sameAuthor reports whether two author texts name the same person, ignoring
// case, "Last, First" order, credentials, brackets and punctuation spacing.
func sameAuthor(a, b string) bool {
	ka, kb := authorKey(a), authorKey(b)
	return ka != "" && ka == kb
}

func authorKey(s string) string {
	s = cleanName(displayAuthor(s))
	return strings.ToLower(s)
}

var (
	rePresetPart     = regexp.MustCompile(` - Part \d{2,}$`)
	rePresetSuffix   = regexp.MustCompile(`^(?: \((\d{4})\))?(?: \(Read by (.+)\))?$`)
	rePresetPosition = regexp.MustCompile(`^\d{2,}(?:\.\d+)? - `)
)

const unknownAuthorFolder = "Unknown Author"

// generatedBook recognizes the layout of the naming presets, where the file
// name repeats the title that the book folder carries after the author. The
// repeat marks where the title starts and ends, so a title holding " - " (as
// "Dune: Messiah" renders) is not split into title and subtitle.
func generatedBook(path string) (folderName, bool) {
	dir, disc := bookDir(path)
	if disc > 0 {
		return folderName{}, false
	}
	return presetBook(dir, path)
}

// presetBook matches the file name of path against one book folder.
func presetBook(dir, path string) (folderName, bool) {
	name, parent := filepath.Base(dir), filepath.Dir(dir)
	series := strings.HasPrefix(filepath.Base(parent), seriesFolderPrefix)
	if series {
		parent = filepath.Dir(parent)
	}
	author := filepath.Base(parent)
	names := []string{name}
	if loc := rePresetPosition.FindStringIndex(name); series && loc != nil {
		names = []string{name[loc[1]:], name}
	}
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	for _, rest := range names {
		out := folderName{Preset: true}
		if author != unknownAuthorFolder {
			after, ok := strings.CutPrefix(rest, author)
			if !ok {
				continue
			}
			// A folder loses the trailing dot of "Jr."; the prefix keeps it.
			undotted := strings.TrimLeft(after, ".")
			exact := rest[:len(rest)-len(undotted)]
			if rest, ok = strings.CutPrefix(undotted, " - "); !ok {
				continue
			}
			for _, entry := range parsePeople(exact, RoleAuthor) {
				out.Authors = append(out.Authors, entry.name)
			}
		}
		for _, title := range []string{stem, rePresetPart.ReplaceAllString(stem, "")} {
			if title == "" {
				continue
			}
			suffix, ok := strings.CutPrefix(rest, title)
			if !ok && rest == strings.TrimRight(title, ". ") {
				// A folder ending in the title loses its trailing dots.
				suffix, ok = "", true
			}
			group := rePresetSuffix.FindStringSubmatch(suffix)
			if !ok || group == nil {
				continue
			}
			out.Title = title
			out.Year = atoi(group[1])
			// The narrator text is exact, brackets included.
			for _, entry := range parsePeople(group[2], RoleNarrator) {
				out.Narrators = append(out.Narrators, entry.name)
			}
			return out, true
		}
	}
	return folderName{}, false
}

// folderEvidence parses the book folder that holds path, with the parent
// folder as the author candidate.
func folderEvidence(path string, tags map[string]string) folderName {
	if book, ok := generatedBook(path); ok {
		return book
	}
	dir, _ := bookDir(path)
	_, sequence := seriesFromFolder(path)
	author, parent := tagValue(tags, "album_artist", "artist", "author"), bookParentFolder(dir, sequence)
	out := parseFolderName(filepath.Base(dir), author, parent)
	if work := workDir(dir); work != dir {
		out.fillFrom(parseFolderName(filepath.Base(work), author, parent))
	}
	return out
}

// fillFrom takes from the title folder what an edition folder does not say.
func (out *folderName) fillFrom(work folderName) {
	if len(out.Authors) == 0 {
		out.Authors = work.Authors
	}
	if len(out.Narrators) == 0 {
		out.Narrators = work.Narrators
	}
	if out.Series == "" && out.Sequence == "" {
		out.Series, out.Sequence = work.Series, work.Sequence
	}
	if out.Year == 0 {
		out.Year = work.Year
	}
	out.ASIN = firstNonEmpty(out.ASIN, work.ASIN)
	out.ISBN = firstNonEmpty(out.ISBN, work.ISBN)
}
