package audiobook

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// SidecarSignatureField is the declared text Media field Core's sidecar seam
// records each applied sidecar parse in, so a rescan re-reads a book whose
// sidecars appeared, changed or went away (CORE-3020).
const SidecarSignatureField = "sidecar-signature"

// Audiobookshelf's sidecar files, read from the book folder. Any ".opf" file
// counts as the OPF; metadata.opf wins when there are several.
const (
	sidecarMetadataJSON = "metadata.json"
	sidecarMetadataOPF  = "metadata.opf"
	sidecarDescription  = "desc.txt"
	sidecarReader       = "reader.txt"
)

// maxSidecarBytes bounds one sidecar file; a larger one is unreadable.
const maxSidecarBytes = 1 << 20

var errSidecarTooLarge = errors.New("audiobook sidecar too large")

// SidecarField carries a Media value in its canonical text form, including
// "true"/"false" for abridged and YYYY-MM-DD for release-date.
type SidecarField struct {
	Name string
	Text string
}

// SidecarRelationKind names a relation the sidecar format owns.
type SidecarRelationKind struct {
	FromKind string
	Name     string
}

// SidecarHydration is one parse of a book's Audiobookshelf sidecars. The zero
// value (empty Signature) means the book has none. Unreadable reports
// sidecars that exist but could not be read or parsed.
type SidecarHydration struct {
	Unreadable  bool
	Signature   string
	Title       string
	Summary     string
	Year        int
	MediaFields []SidecarField
	Relations   []HydrationRelation
}

// SidecarOwnedRelations lists every relation a sidecar plan can carry, so
// Core replaces what an earlier parse wrote under each of them.
func SidecarOwnedRelations() []SidecarRelationKind {
	return []SidecarRelationKind{
		{FromKind: KindPerson, Name: RelationCreditedOn},
		{FromKind: KindSeries, Name: RelationContainsBook},
		{FromKind: KindGenre, Name: RelationGenreOf},
	}
}

// sidecarSeries is one series membership a sidecar names.
type sidecarSeries struct {
	name     string
	sequence string
}

// sidecarValues are the values one sidecar source supplies.
type sidecarValues struct {
	title, summary, publisher, isbn string
	subtitle, asin, language        string
	abridged, releaseDate           string
	year                            int
	authors, narrators, genres      []string
	series                          []sidecarSeries
}

// LocalSidecar reads the Audiobookshelf sidecars in mediaPath's book folder
// (a disc or wrapper subfolder resolves to its book folder). Each value comes
// from the first source that has it, in Audiobookshelf's order:
// metadata.json, then the OPF, then desc.txt (description) and reader.txt
// (narrator). Core applies the result at the locked local tier, so these
// values beat embedded tags.
func LocalSidecar(mediaPath string) SidecarHydration {
	files, err := sidecarFiles(mediaPath)
	if err != nil {
		return SidecarHydration{Unreadable: true}
	}
	if len(files) == 0 {
		return SidecarHydration{}
	}
	signature, err := filesSignature(files)
	if err != nil {
		return SidecarHydration{Unreadable: true}
	}
	var sources []sidecarValues
	for _, kind := range []string{sidecarMetadataJSON, sidecarMetadataOPF} {
		path, ok := files[kind]
		if !ok {
			continue
		}
		data, err := readSidecar(path)
		if err != nil {
			return SidecarHydration{Unreadable: true}
		}
		parse := parseMetadataJSON
		if kind == sidecarMetadataOPF {
			parse = parseOPF
		}
		values, err := parse(data)
		if err != nil {
			return SidecarHydration{Unreadable: true}
		}
		sources = append(sources, values)
	}
	description, err := readSidecarText(files[sidecarDescription])
	if err != nil {
		return SidecarHydration{Unreadable: true}
	}
	reader, err := readSidecarText(files[sidecarReader])
	if err != nil {
		return SidecarHydration{Unreadable: true}
	}
	text := sidecarValues{summary: description}
	if reader != "" {
		text.narrators = []string{reader}
	}
	sources = append(sources, text)
	out := mergeSidecarValues(sources)
	out.Signature = signature
	return out
}

// SidecarSignature identifies the sidecars LocalSidecar reads for mediaPath by
// path, size and modification time, without reading them: "" when there are
// none, an error when the lookup failed.
func SidecarSignature(mediaPath string) (string, error) {
	files, err := sidecarFiles(mediaPath)
	if err != nil || len(files) == 0 {
		return "", err
	}
	return filesSignature(files)
}

// sidecarFiles finds the sidecar files in mediaPath's book folder, keyed by
// kind. An edition folder without any uses its title folder's, unless that
// folder also holds another edition they could describe. A missing folder has
// none; any other listing failure is an error.
func sidecarFiles(mediaPath string) (map[string]string, error) {
	book, _ := bookDir(mediaPath)
	entries, err := listSidecarFolder(book)
	if err != nil {
		return nil, err
	}
	files := sidecarEntries(book, entries)
	work := workDir(book)
	if len(files) > 0 || work == book {
		return files, nil
	}
	if entries, err = listSidecarFolder(work); err != nil {
		return nil, err
	}
	if slices.ContainsFunc(entries, func(entry fs.DirEntry) bool {
		return entry.IsDir() && entry.Name() != filepath.Base(book) && folderAbridgement(entry.Name()) != ""
	}) {
		return nil, nil
	}
	return sidecarEntries(work, entries), nil
}

func listSidecarFolder(dir string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}

func sidecarEntries(dir string, entries []fs.DirEntry) map[string]string {
	files := map[string]string{}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		name := strings.ToLower(entry.Name())
		path := filepath.Join(dir, entry.Name())
		switch {
		case name == sidecarMetadataJSON || name == sidecarDescription || name == sidecarReader:
			files[name] = path
		case filepath.Ext(name) == ".opf":
			// ReadDir lists by name: the first OPF holds unless metadata.opf follows.
			if _, ok := files[sidecarMetadataOPF]; !ok || name == sidecarMetadataOPF {
				files[sidecarMetadataOPF] = path
			}
		}
	}
	return files
}

func filesSignature(files map[string]string) (string, error) {
	kinds := make([]string, 0, len(files))
	for kind := range files {
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	parts := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		path := files[kind]
		info, err := os.Stat(path)
		if err != nil {
			return "", fmt.Errorf("audiobook sidecar %q: %w", path, err)
		}
		if absolute, err := filepath.Abs(path); err == nil {
			path = absolute
		}
		parts = append(parts, path+":"+strconv.FormatInt(info.Size(), 10)+":"+strconv.FormatInt(info.ModTime().UnixNano(), 10))
	}
	return strings.Join(parts, "|"), nil
}

// readSidecarText is a plain-text sidecar's trimmed text, "" when path is.
func readSidecarText(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	data, err := readSidecar(path)
	return strings.TrimSpace(string(data)), err
}

func readSidecar(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxSidecarBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSidecarBytes {
		return nil, errSidecarTooLarge
	}
	// Windows editors start UTF-8 files with a byte order mark.
	return bytes.TrimPrefix(data, []byte("\ufeff")), nil
}

// mergeSidecarValues takes each value from the first source that has it and
// maps the people, series and genres through the tag mapper's rules.
func mergeSidecarValues(sources []sidecarValues) SidecarHydration {
	var merged sidecarValues
	for _, source := range sources {
		merged.title = firstNonEmpty(merged.title, source.title)
		merged.summary = firstNonEmpty(merged.summary, source.summary)
		merged.publisher = firstNonEmpty(merged.publisher, source.publisher)
		merged.isbn = firstNonEmpty(merged.isbn, source.isbn)
		merged.subtitle = firstNonEmpty(merged.subtitle, source.subtitle)
		merged.asin = firstNonEmpty(merged.asin, source.asin)
		merged.language = firstNonEmpty(merged.language, source.language)
		merged.abridged = firstNonEmpty(merged.abridged, source.abridged)
		if merged.year == 0 {
			merged.year = source.year
		}
		// A lower-priority date may refine a year but must not contradict it.
		if source.year == merged.year {
			merged.releaseDate = firstNonEmpty(merged.releaseDate, source.releaseDate)
		}
		if len(merged.authors) == 0 {
			merged.authors = source.authors
		}
		if len(merged.narrators) == 0 {
			merged.narrators = source.narrators
		}
		if len(merged.genres) == 0 {
			merged.genres = source.genres
		}
		if len(merged.series) == 0 {
			merged.series = source.series
		}
	}
	out := SidecarHydration{Title: merged.title, Summary: merged.summary, Year: merged.year}
	narrators := strings.Join(merged.narrators, "; ")
	var names []string
	for _, entry := range parsePeople(narrators, RoleNarrator) {
		names = append(names, entry.name)
	}
	out.Relations = credits(map[string]string{"author": strings.Join(merged.authors, "; "), "narrator": narrators}, nil)
	for _, field := range []SidecarField{
		{Name: "author", Text: authorNames(out.Relations)},
		{Name: "narrator", Text: strings.Join(names, ", ")},
		{Name: "publisher", Text: merged.publisher},
		{Name: "isbn", Text: merged.isbn},
		{Name: "subtitle", Text: merged.subtitle},
		{Name: "asin", Text: merged.asin},
		{Name: "language", Text: merged.language},
		{Name: "abridged", Text: merged.abridged},
		{Name: "release-date", Text: merged.releaseDate},
	} {
		if field.Text != "" {
			out.MediaFields = append(out.MediaFields, field)
		}
	}
	for _, series := range merged.series {
		if relation, ok := seriesRelation(map[string]string{"series": series.name, "series-part": series.sequence}, "", folderName{}); ok {
			out.Relations = append(out.Relations, relation)
		}
	}
	for _, genre := range splitGenres(strings.Join(merged.genres, "; ")) {
		out.Relations = append(out.Relations, HydrationRelation{
			From: HydrationEntity{Kind: KindGenre, Title: genre},
			Name: RelationGenreOf,
		})
	}
	return out
}

var (
	reSidecarYear      = regexp.MustCompile(`^\s*(\d{4})`)
	reSidecarSeries    = regexp.MustCompile(`^(.*?)\s*#\s*(\d[^#]*)$`)
	reSidecarBlockTag  = regexp.MustCompile(`(?i)^</?(?:p|div|li|br|h[1-6]|tr|blockquote)\b`)
	reSidecarISBNValue = regexp.MustCompile(`(?i)^(?:urn:)?isbn:?\s*`)
)

// absMetadata is the subset of Audiobookshelf's metadata.json that maps onto
// a book. List fields accept a string, a string list or a list of objects
// with a name (and, for series, a sequence).
type absMetadata struct {
	Title          string          `json:"title"`
	Authors        json.RawMessage `json:"authors"`
	Narrators      json.RawMessage `json:"narrators"`
	Series         json.RawMessage `json:"series"`
	SeriesSequence json.RawMessage `json:"seriesSequence"`
	Genres         json.RawMessage `json:"genres"`
	PublishedYear  json.RawMessage `json:"publishedYear"`
	PublishedDate  json.RawMessage `json:"publishedDate"`
	Abridged       json.RawMessage `json:"abridged"`
	Publisher      string          `json:"publisher"`
	Description    string          `json:"description"`
	ISBN           string          `json:"isbn"`
	Subtitle       json.RawMessage `json:"subtitle"`
	ASIN           json.RawMessage `json:"asin"`
	Language       json.RawMessage `json:"language"`
}

func parseMetadataJSON(data []byte) (sidecarValues, error) {
	var doc absMetadata
	if err := json.Unmarshal(data, &doc); err != nil {
		return sidecarValues{}, err
	}
	values := sidecarValues{
		title:     strings.TrimSpace(doc.Title),
		summary:   cleanSidecarHTML(doc.Description),
		publisher: strings.TrimSpace(doc.Publisher),
		isbn:      strings.TrimSpace(doc.ISBN),
		subtitle:  jsonScalar(doc.Subtitle),
		asin:      jsonScalar(doc.ASIN),
		language:  jsonScalar(doc.Language),
		abridged:  sidecarAbridged(firstNonEmpty(jsonScalar(doc.Abridged), string(doc.Abridged))),
		authors:   names(jsonEntries(doc.Authors)),
		narrators: names(jsonEntries(doc.Narrators)),
		genres:    names(jsonEntries(doc.Genres)),
	}
	values.addDate(jsonScalar(doc.PublishedDate))
	values.addDate(jsonScalar(doc.PublishedYear))
	topSeq := jsonScalar(doc.SeriesSequence)
	rawSeries := jsonEntries(doc.Series)
	for i, entry := range rawSeries {
		if entry.sequence == "" {
			if m := reSidecarSeries.FindStringSubmatch(entry.name); m != nil {
				entry = sidecarSeries{name: m[1], sequence: strings.TrimSpace(m[2])}
			} else if i == 0 && topSeq != "" {
				entry.sequence = topSeq
			}
		}
		if entry.name = strings.TrimSpace(entry.name); entry.name != "" {
			values.series = append(values.series, entry)
		}
	}
	return values, nil
}

func names(entries []sidecarSeries) []string {
	var out []string
	for _, entry := range entries {
		if name := strings.TrimSpace(entry.name); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// jsonEntries decodes a string, a list of strings or a list of
// {name, sequence} objects; anything else yields nothing.
func jsonEntries(raw json.RawMessage) []sidecarSeries {
	if len(raw) == 0 {
		return nil
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		items = []json.RawMessage{raw}
	}
	var out []sidecarSeries
	for _, item := range items {
		var text string
		if json.Unmarshal(item, &text) == nil {
			out = append(out, sidecarSeries{name: text})
			continue
		}
		var object struct {
			Name     string          `json:"name"`
			Sequence json.RawMessage `json:"sequence"`
		}
		if json.Unmarshal(item, &object) == nil {
			out = append(out, sidecarSeries{name: object.Name, sequence: jsonScalar(object.Sequence)})
		}
	}
	return out
}

// jsonScalar is a JSON string's text or a number's literal, else "".
func jsonScalar(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	var number json.Number
	if json.Unmarshal(raw, &number) == nil {
		return number.String()
	}
	return ""
}

func sidecarAbridged(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "yes", "abridged":
		return "true"
	case "false", "0", "no", "unabridged":
		return "false"
	}
	return ""
}

func (v *sidecarValues) addDate(raw string) {
	year := sidecarYear(raw)
	if year == 0 || v.year != 0 && v.year != year {
		return
	}
	v.year = year
	if v.releaseDate != "" {
		return
	}
	for _, layout := range []string{time.DateOnly, time.RFC3339} {
		if date, err := time.Parse(layout, raw); err == nil {
			v.releaseDate = date.Format(time.DateOnly)
			return
		}
	}
}

func sidecarYear(raw string) int {
	if m := reSidecarYear.FindStringSubmatch(raw); m != nil {
		return atoi(m[1])
	}
	return 0
}

// cleanSidecarHTML drops markup from a description and decodes entities,
// keeping block elements and source lines as paragraph breaks.
func cleanSidecarHTML(raw string) string {
	// Escaped markup is text, but a complete script or comment is not prose.
	text := stripSidecarMarkup(html.UnescapeString(stripSidecarMarkup(raw, false)), true)
	var lines []string
	blank := false
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			blank = len(lines) > 0
			continue
		}
		if blank {
			lines = append(lines, "")
			blank = false
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

const (
	// maxSidecarTag bounds the search for a tag's end past quoted ">" characters.
	maxSidecarTag = 4096
	// maxSidecarUnclosed bounds the rescans after escaped markup left open.
	maxSidecarUnclosed = 16
)

// stripSidecarMarkup removes comments and active elements with their content,
// and every other tag, turning block tags into line breaks. CDATA sections are
// cleaned on their own, so markup left open in one cannot hide what follows. A
// "<" that opens no tag stays. When escaped is set only complete comments and
// active elements go.
func stripSidecarMarkup(raw string, escaped bool) string {
	const cdata = "<![CDATA["
	var out strings.Builder
	unclosed := 0
	for {
		start := strings.IndexByte(raw, '<')
		if start < 0 || unclosed > maxSidecarUnclosed {
			out.WriteString(raw)
			return out.String()
		}
		out.WriteString(raw[:start])
		raw = raw[start:]
		if inner, ok := strings.CutPrefix(raw, cdata); ok && !escaped {
			// Sections do not nest.
			inner, raw, _ = strings.Cut(inner, "]]>")
			out.WriteString(stripSidecarMarkup(strings.ReplaceAll(inner, cdata, ""), false))
			continue
		}
		end, hidden := sidecarHiddenEnd(raw)
		switch {
		case hidden && end >= 0:
		case hidden && !escaped:
			return out.String()
		case !hidden && !escaped && len(raw) > 1 && (isASCIIAlpha(raw[1]) || strings.IndexByte("/!?", raw[1]) >= 0):
			if end = findHTMLTagEnd(raw[:min(len(raw), maxSidecarTag)], 0); end < 0 {
				end = strings.IndexByte(raw, '>') + 1
			}
			if end == 0 {
				// Without a ">" nothing further is markup.
				out.WriteString(raw)
				return out.String()
			}
			if reSidecarBlockTag.MatchString(raw) {
				out.WriteByte('\n')
			}
		default:
			if hidden {
				unclosed++
			}
			out.WriteByte('<')
			end = 1
		}
		raw = raw[end:]
	}
}

// sidecarHiddenEnd reports whether raw starts with a comment or an active
// element, and where that ends: -1 when it is never closed.
func sidecarHiddenEnd(raw string) (int, bool) {
	if comment, ok := strings.CutPrefix(raw, "<!--"); ok {
		// ">" and "->" end a comment only at its start.
		for _, mark := range []string{">", "->"} {
			if strings.HasPrefix(comment, mark) {
				return len("<!--") + len(mark), true
			}
		}
		for end := 0; ; end++ {
			next := strings.Index(comment[end:], "--")
			if next < 0 {
				return -1, true
			}
			end += next
			for _, mark := range []string{"-->", "--!>"} {
				if strings.HasPrefix(comment[end:], mark) {
					return len("<!--") + end + len(mark), true
				}
			}
		}
	}
	tag := activeHTMLTagAt(raw, 0)
	if tag == "" {
		return 0, false
	}
	end := findHTMLTagEnd(raw, 0)
	if end < 0 || tag == "embed" || strings.HasSuffix(raw[:end], "/>") {
		return end, true
	}
	return findActiveHTMLClose(raw, end, tag), true
}

// parseOPF reads an OPF package's Dublin Core metadata the way
// Audiobookshelf does: creators with role "aut" (or none) are authors, "nrt"
// narrators; calibre:series and calibre:series_index name the series.
func parseOPF(data []byte) (sidecarValues, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = false
	decoder.AutoClose = xml.HTMLAutoClose
	decoder.Entity = xml.HTMLEntity
	var values sidecarValues
	var series sidecarSeries
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return sidecarValues{}, err
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local == "meta" {
			switch strings.ToLower(xmlAttr(start, "name")) {
			case "abridged":
				values.abridged = firstNonEmpty(values.abridged, sidecarAbridged(xmlAttr(start, "content")))
			case "calibre:subtitle":
				values.subtitle = firstNonEmpty(values.subtitle, strings.TrimSpace(xmlAttr(start, "content")))
			case "calibre:series":
				series.name = strings.TrimSpace(xmlAttr(start, "content"))
			case "calibre:series_index":
				series.sequence = strings.TrimSpace(xmlAttr(start, "content"))
			}
			continue
		}
		if !slices.Contains([]string{"title", "creator", "description", "publisher", "date", "identifier", "subject", "language"}, start.Name.Local) {
			continue
		}
		var element struct {
			Text     string     `xml:",chardata"`
			Inner    string     `xml:",innerxml"`
			Children []struct{} `xml:",any"`
		}
		if err := decoder.DecodeElement(&element, &start); err != nil {
			return sidecarValues{}, err
		}
		text := strings.TrimSpace(element.Text)
		if start.Name.Local == "description" && len(element.Children) > 0 {
			text = element.Inner
		}
		if text == "" {
			continue
		}
		switch start.Name.Local {
		case "title":
			values.title = firstNonEmpty(values.title, text)
		case "creator":
			switch strings.ToLower(xmlAttr(start, "role")) {
			case "", "aut":
				values.authors = append(values.authors, text)
			case "nrt":
				values.narrators = append(values.narrators, text)
			}
		case "description":
			values.summary = firstNonEmpty(values.summary, cleanSidecarHTML(text))
		case "publisher":
			values.publisher = firstNonEmpty(values.publisher, text)
		case "language":
			values.language = firstNonEmpty(values.language, text)
		case "date":
			values.addDate(text)
		case "identifier":
			scheme := strings.ToLower(xmlAttr(start, "scheme"))
			if scheme == "asin" {
				values.asin = firstNonEmpty(values.asin, text)
			} else if scheme == "isbn" || strings.HasPrefix(strings.ToLower(text), "urn:isbn:") {
				values.isbn = firstNonEmpty(values.isbn, reSidecarISBNValue.ReplaceAllString(text, ""))
			}
		case "subject":
			values.genres = append(values.genres, text)
		}
	}
	if series.name != "" {
		values.series = []sidecarSeries{series}
	}
	return values, nil
}

// xmlAttr returns the value of the attribute with the given local name in
// any namespace.
func xmlAttr(start xml.StartElement, local string) string {
	for _, attr := range start.Attr {
		if attr.Name.Local == local {
			return attr.Value
		}
	}
	return ""
}
