package audiobook

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	DocumentSchemaVersion = 1

	hardMaxDocumentBytes           = 64 << 20
	hardMaxDocumentCharacters      = 16_000_000
	hardMaxDocumentSections        = 100_000
	hardMaxDocumentParagraphs      = 1_000_000
	maxDocumentTitleBytes          = 4 << 10
	maxDocumentTitleCharacters     = 1_024
	maxDocumentHeadingCharacters   = 4_096
	maxDocumentParagraphCharacters = 1_000_000
)

const (
	DocumentFormatText     DocumentFormat = "text"
	DocumentFormatMarkdown DocumentFormat = "markdown"
)

var (
	ErrDocumentFormat       = errors.New("audiobook: unsupported document format")
	ErrDocumentLimit        = errors.New("audiobook: document limit exceeded")
	ErrDocumentInvalidUTF8  = errors.New("audiobook: document is not valid UTF-8")
	ErrDocumentBinary       = errors.New("audiobook: document contains binary control characters")
	ErrDocumentEmpty        = errors.New("audiobook: document has no readable text")
	ErrDocumentInvalidLimit = errors.New("audiobook: invalid document limits")
)

// DocumentFormat names one source format handled by the native normalizer.
type DocumentFormat string

// Document is the deterministic, format-neutral input to later audiobook
// generation stages. SourceSHA256 hashes the exact admitted bytes, while
// ContentSHA256 hashes only the canonical semantic fields.
type Document struct {
	SchemaVersion int
	Format        DocumentFormat
	SourceSHA256  string
	ContentSHA256 string
	Title         string
	Sections      []DocumentSection
}

// DocumentSection is one ordered, heading-derived group of paragraphs. Level
// is zero for introductory or plain-text content and 1..6 for Markdown headings.
type DocumentSection struct {
	ID         string
	Heading    string
	Level      int
	Paragraphs []DocumentParagraph
}

// DocumentParagraph is one normalized unit of text that can later be split
// into bounded synthesis segments.
type DocumentParagraph struct {
	ID   string
	Text string
}

// DocumentLimits bounds admission and normalized shape. Zero uses the default;
// negative values and values above the fixed hard ceilings are refused.
type DocumentLimits struct {
	MaxBytes      int
	MaxCharacters int
	MaxSections   int
	MaxParagraphs int
}

// DefaultDocumentLimits returns conservative limits suitable for ordinary
// books and long text documents.
func DefaultDocumentLimits() DocumentLimits {
	return DocumentLimits{
		MaxBytes:      8 << 20,
		MaxCharacters: 4_000_000,
		MaxSections:   10_000,
		MaxParagraphs: 100_000,
	}
}

// NormalizeDocument validates and normalizes UTF-8 plain text or Markdown.
// It performs no I/O and returns no partial Document on failure.
func NormalizeDocument(format DocumentFormat, source []byte, title string, limits DocumentLimits) (Document, error) {
	if format != DocumentFormatText && format != DocumentFormatMarkdown {
		return Document{}, fmt.Errorf("%w: %q", ErrDocumentFormat, format)
	}
	limits, err := normalizedDocumentLimits(limits)
	if err != nil {
		return Document{}, err
	}
	if len(source) > limits.MaxBytes {
		return Document{}, fmt.Errorf("%w: bytes %d > %d", ErrDocumentLimit, len(source), limits.MaxBytes)
	}
	if len(title) > maxDocumentTitleBytes {
		return Document{}, fmt.Errorf("%w: title bytes %d > %d", ErrDocumentLimit, len(title), maxDocumentTitleBytes)
	}

	sourceDigest := sha256.Sum256(source)
	text := source
	if bytes.HasPrefix(text, []byte{0xef, 0xbb, 0xbf}) {
		text = text[3:]
	}
	if !utf8.Valid(text) {
		return Document{}, ErrDocumentInvalidUTF8
	}
	if err := validateDocumentText(string(text)); err != nil {
		return Document{}, err
	}
	if !utf8.ValidString(title) {
		return Document{}, fmt.Errorf("%w: title", ErrDocumentInvalidUTF8)
	}
	if err := validateDocumentText(title); err != nil {
		return Document{}, fmt.Errorf("%w: title", err)
	}
	if count := utf8.RuneCountInString(title); count > maxDocumentTitleCharacters {
		return Document{}, fmt.Errorf("%w: title characters %d > %d", ErrDocumentLimit, count, maxDocumentTitleCharacters)
	}
	if count := utf8.RuneCount(text); count > limits.MaxCharacters {
		return Document{}, fmt.Errorf("%w: characters %d > %d", ErrDocumentLimit, count, limits.MaxCharacters)
	}

	normalized := norm.NFC.String(normalizeNewlines(string(text)))
	title = norm.NFC.String(normalizeInlineText(title))
	var sections []DocumentSection
	switch format {
	case DocumentFormatText:
		sections, err = normalizePlainText(normalized, limits)
	case DocumentFormatMarkdown:
		sections, err = normalizeMarkdown(normalized, limits)
	}
	if err != nil {
		return Document{}, err
	}
	paragraphs := 0
	for i := range sections {
		paragraphs += len(sections[i].Paragraphs)
	}
	if paragraphs == 0 {
		return Document{}, ErrDocumentEmpty
	}
	if title == "" {
		for _, section := range sections {
			if section.Level == 1 && section.Heading != "" {
				title = section.Heading
				break
			}
		}
	}
	if err := validateNormalizedDocument(title, sections, limits); err != nil {
		return Document{}, err
	}

	assignDocumentIDs(sections)
	doc := Document{
		SchemaVersion: DocumentSchemaVersion,
		Format:        format,
		SourceSHA256:  hex.EncodeToString(sourceDigest[:]),
		Title:         title,
		Sections:      sections,
	}
	doc.ContentSHA256 = canonicalDocumentDigest(doc)
	return doc, nil
}

func normalizedDocumentLimits(limits DocumentLimits) (DocumentLimits, error) {
	defaults := DefaultDocumentLimits()
	values := []*int{&limits.MaxBytes, &limits.MaxCharacters, &limits.MaxSections, &limits.MaxParagraphs}
	defaultValues := []int{defaults.MaxBytes, defaults.MaxCharacters, defaults.MaxSections, defaults.MaxParagraphs}
	hardValues := []int{hardMaxDocumentBytes, hardMaxDocumentCharacters, hardMaxDocumentSections, hardMaxDocumentParagraphs}
	for i, value := range values {
		if *value == 0 {
			*value = defaultValues[i]
		}
		if *value < 0 || *value > hardValues[i] {
			return DocumentLimits{}, fmt.Errorf("%w: value %d outside 1..%d", ErrDocumentInvalidLimit, *value, hardValues[i])
		}
	}
	return limits, nil
}

func validateDocumentText(text string) error {
	for _, r := range text {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) || unsafeDocumentFormatRune(r) {
			return fmt.Errorf("%w: U+%04X", ErrDocumentBinary, r)
		}
	}
	return nil
}

// unsafeDocumentFormatRune rejects invisible directional controls and legacy
// default-ignorable characters that can make displayed headings disagree with
// their stored/hash order. ZWNJ/ZWJ and variation selectors remain accepted
// because they are meaningful in natural-language and emoji text.
func unsafeDocumentFormatRune(r rune) bool {
	switch r {
	case '\u00ad', '\u034f', '\u061c', '\u180e', '\u200b', '\u200e', '\u200f', '\u2060', '\ufeff':
		return true
	}
	return r >= '\u202a' && r <= '\u202e' ||
		r >= '\u2066' && r <= '\u206f' ||
		r >= '\ufff9' && r <= '\ufffb'
}

func validateNormalizedDocument(title string, sections []DocumentSection, limits DocumentLimits) error {
	if err := validateNormalizedField("title", title, maxDocumentTitleCharacters); err != nil {
		return err
	}
	totalCharacters := utf8.RuneCountInString(title)
	paragraphs := 0
	for _, section := range sections {
		if err := validateNormalizedField("heading", section.Heading, maxDocumentHeadingCharacters); err != nil {
			return err
		}
		totalCharacters += utf8.RuneCountInString(section.Heading)
		for _, paragraph := range section.Paragraphs {
			if err := validateNormalizedField("paragraph", paragraph.Text, maxDocumentParagraphCharacters); err != nil {
				return err
			}
			paragraphs++
			totalCharacters += utf8.RuneCountInString(paragraph.Text)
		}
	}
	if len(sections) > limits.MaxSections || paragraphs > limits.MaxParagraphs {
		return fmt.Errorf("%w: normalized shape", ErrDocumentLimit)
	}
	if totalCharacters > limits.MaxCharacters+maxDocumentTitleCharacters {
		return fmt.Errorf("%w: normalized characters %d > %d", ErrDocumentLimit, totalCharacters, limits.MaxCharacters+maxDocumentTitleCharacters)
	}
	return nil
}

func validateNormalizedField(name, value string, maxCharacters int) error {
	if !utf8.ValidString(value) {
		return fmt.Errorf("%w: normalized %s", ErrDocumentInvalidUTF8, name)
	}
	if err := validateDocumentText(value); err != nil {
		return fmt.Errorf("%w: normalized %s", err, name)
	}
	if count := utf8.RuneCountInString(value); count > maxCharacters {
		return fmt.Errorf("%w: %s characters %d > %d", ErrDocumentLimit, name, count, maxCharacters)
	}
	return nil
}

func normalizeNewlines(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	return strings.ReplaceAll(value, "\r", "\n")
}

func normalizePlainText(text string, limits DocumentLimits) ([]DocumentSection, error) {
	var paragraphs []DocumentParagraph
	var current strings.Builder
	flush := func() error {
		value := normalizeInlineText(current.String())
		current.Reset()
		if value == "" {
			return nil
		}
		if len(paragraphs) == limits.MaxParagraphs {
			return fmt.Errorf("%w: paragraphs > %d", ErrDocumentLimit, limits.MaxParagraphs)
		}
		paragraphs = append(paragraphs, DocumentParagraph{Text: value})
		return nil
	}
	var parseErr error
	visitDocumentLines(text, func(line string) bool {
		if strings.TrimSpace(line) == "" {
			parseErr = flush()
			return parseErr == nil
		}
		if current.Len() != 0 {
			current.WriteByte(' ')
		}
		current.WriteString(line)
		return true
	})
	if parseErr == nil {
		parseErr = flush()
	}
	if parseErr != nil {
		return nil, parseErr
	}
	if len(paragraphs) == 0 {
		return nil, nil
	}
	return []DocumentSection{{Paragraphs: paragraphs}}, nil
}

func normalizeMarkdown(text string, limits DocumentLimits) ([]DocumentSection, error) {
	text = suppressActiveHTMLMarkdown(text)
	sections := make([]DocumentSection, 0)
	current := DocumentSection{}
	var paragraph strings.Builder
	paragraphLineCount := 0
	paragraphCount := 0
	inFence := false
	fenceMarker := byte(0)
	fenceWidth := 0
	var parseErr error

	flushParagraph := func() {
		if parseErr != nil || paragraphLineCount == 0 {
			return
		}
		value, err := markdownInlineText(paragraph.String())
		paragraph.Reset()
		paragraphLineCount = 0
		if err != nil {
			parseErr = err
			return
		}
		if value != "" {
			if paragraphCount == limits.MaxParagraphs {
				parseErr = fmt.Errorf("%w: paragraphs > %d", ErrDocumentLimit, limits.MaxParagraphs)
				return
			}
			current.Paragraphs = append(current.Paragraphs, DocumentParagraph{Text: value})
			paragraphCount++
		}
	}
	flushSection := func(force bool) {
		flushParagraph()
		if parseErr != nil {
			return
		}
		if force || current.Heading != "" || len(current.Paragraphs) != 0 {
			if len(sections) == limits.MaxSections {
				parseErr = fmt.Errorf("%w: sections > %d", ErrDocumentLimit, limits.MaxSections)
				return
			}
			sections = append(sections, current)
		}
		current = DocumentSection{}
	}
	appendParagraphLine := func(line string) {
		if paragraph.Len() != 0 {
			paragraph.WriteByte(' ')
		}
		paragraph.WriteString(line)
		paragraphLineCount++
	}

	visitDocumentLines(text, func(raw string) bool {
		trimmed := strings.TrimSpace(raw)
		if marker, width, ok := markdownFence(trimmed); ok {
			flushParagraph()
			if !inFence {
				inFence, fenceMarker, fenceWidth = true, marker, width
			} else if marker == fenceMarker && width >= fenceWidth {
				inFence = false
			}
			return true
		}
		if inFence {
			if trimmed == "" {
				flushParagraph()
			} else {
				appendParagraphLine(raw)
			}
			return parseErr == nil
		}
		if isMarkdownReferenceDefinition(trimmed) {
			return true
		}
		if level, heading, ok := markdownATXHeading(raw); ok {
			flushSection(current.Heading != "" || len(current.Paragraphs) != 0)
			if parseErr != nil {
				return false
			}
			current.Heading, parseErr = markdownInlineText(heading)
			current.Level = level
			return parseErr == nil
		}
		if level, ok := markdownSetextLevel(trimmed); ok && paragraphLineCount == 1 {
			heading, err := markdownInlineText(paragraph.String())
			if err != nil {
				parseErr = err
				return false
			}
			paragraph.Reset()
			paragraphLineCount = 0
			flushSection(current.Heading != "" || len(current.Paragraphs) != 0)
			current.Heading = heading
			current.Level = level
			return parseErr == nil
		}
		if trimmed == "" || isMarkdownThematicBreak(trimmed) {
			flushParagraph()
			return parseErr == nil
		}
		appendParagraphLine(stripMarkdownBlockPrefix(raw))
		return true
	})
	if parseErr != nil {
		return nil, parseErr
	}
	flushSection(current.Heading != "" || len(current.Paragraphs) != 0)
	if parseErr != nil {
		return nil, parseErr
	}
	return sections, nil
}

func visitDocumentLines(text string, visit func(string) bool) {
	for start := 0; start <= len(text); {
		end := strings.IndexByte(text[start:], '\n')
		if end < 0 {
			visit(text[start:])
			return
		}
		end += start
		if !visit(text[start:end]) {
			return
		}
		start = end + 1
	}
}

func markdownFence(line string) (byte, int, bool) {
	if len(line) < 3 || (line[0] != '`' && line[0] != '~') {
		return 0, 0, false
	}
	marker := line[0]
	width := 0
	for width < len(line) && line[width] == marker {
		width++
	}
	return marker, width, width >= 3
}

func markdownATXHeading(line string) (int, string, bool) {
	line = strings.TrimLeft(line, " ")
	if len(line) == 0 || len(line) > 0 && line[0] != '#' {
		return 0, "", false
	}
	level := 0
	for level < len(line) && level < 6 && line[level] == '#' {
		level++
	}
	if level == 0 || level < len(line) && line[level] != ' ' && line[level] != '\t' {
		return 0, "", false
	}
	heading := strings.TrimSpace(line[level:])
	heading = strings.TrimSpace(strings.TrimRight(heading, "#"))
	return level, heading, true
}

func markdownSetextLevel(line string) (int, bool) {
	if len(line) == 0 {
		return 0, false
	}
	marker := line[0]
	if marker != '=' && marker != '-' {
		return 0, false
	}
	for _, r := range line {
		if r != rune(marker) && r != ' ' && r != '\t' {
			return 0, false
		}
	}
	if marker == '=' {
		return 1, true
	}
	return 2, true
}

func isMarkdownThematicBreak(line string) bool {
	compact := strings.NewReplacer(" ", "", "\t", "").Replace(line)
	if len(compact) < 3 {
		return false
	}
	for _, marker := range []byte{'-', '*', '_'} {
		if strings.Trim(compact, string(marker)) == "" {
			return true
		}
	}
	return false
}

func stripMarkdownBlockPrefix(line string) string {
	line = strings.TrimSpace(line)
	for strings.HasPrefix(line, ">") {
		line = strings.TrimSpace(strings.TrimPrefix(line, ">"))
	}
	if len(line) >= 2 && (line[0] == '-' || line[0] == '*' || line[0] == '+') && unicode.IsSpace(rune(line[1])) {
		return strings.TrimSpace(line[2:])
	}
	index := 0
	for index < len(line) && line[index] >= '0' && line[index] <= '9' {
		index++
	}
	if index > 0 && index+1 < len(line) && (line[index] == '.' || line[index] == ')') && unicode.IsSpace(rune(line[index+1])) {
		return strings.TrimSpace(line[index+2:])
	}
	return line
}

// suppressActiveHTMLMarkdown strips active HTML elements from the prose and,
// separately, from each fenced code block, so an unclosed <script> inside a
// code fence cannot swallow prose outside the fence.
func suppressActiveHTMLMarkdown(text string) string {
	var out, fenced strings.Builder
	var fenceMarker byte
	var fenceWidth int
	// A fence marker inside an active element is that element's content.
	offset, scanned, hiddenUntil := 0, 0, 0
	for line := range strings.SplitAfterSeq(text, "\n") {
		start := offset
		offset += len(line)
		marker, width, ok := markdownFence(strings.TrimSpace(line))
		if ok && fenceMarker == 0 {
			for scanned < start {
				open, tag := nextActiveHTMLOpen(text[:start], scanned)
				if open < 0 {
					scanned = start
					break
				}
				end := findHTMLTagEnd(text, open)
				if end >= 0 && tag != "embed" && !strings.HasSuffix(strings.TrimSpace(text[open:end]), "/>") {
					end = findActiveHTMLClose(text, end, tag)
				}
				if end < 0 {
					end = len(text)
				}
				scanned, hiddenUntil = end, end
			}
			ok = start >= hiddenUntil
		}
		if ok {
			if fenceMarker == 0 {
				fenceMarker, fenceWidth = marker, width
			} else if marker == fenceMarker && width >= fenceWidth {
				fenceMarker = 0
				scanned = offset
				out.WriteString(inertFencedText(fenced.String()))
				fenced.Reset()
			} else {
				// The block parser reads a shorter or other fence line as a
				// paragraph break.
				fenced.WriteByte('\n')
				continue
			}
		} else if fenceMarker != 0 {
			fenced.WriteString(line)
			continue
		}
		out.WriteString(line)
	}
	out.WriteString(inertFencedText(fenced.String()))
	return suppressActiveHTML(out.String())
}

var (
	fencedTextEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", "`", "&#96;", "~", "&#126;")
	lineBreakReplacer = strings.NewReplacer("\n", " ", "\r", " ")
)

// inertFencedText removes active elements from a whole fence body, as the
// inline pass that decodes entities sees one paragraph at a time. What remains
// is escaped so it can neither open an element nor close the fence.
func inertFencedText(body string) string {
	var decoded strings.Builder
	for line := range strings.SplitAfterSeq(body, "\n") {
		text, newline := strings.CutSuffix(line, "\n")
		decoded.WriteString(lineBreakReplacer.Replace(html.UnescapeString(text)))
		if newline {
			decoded.WriteByte('\n')
		}
	}
	return fencedTextEscaper.Replace(suppressActiveHTML(decoded.String()))
}

// suppressActiveHTML removes active-element tags and their contents before
// Markdown block parsing. It operates on the whole source so mixed-case tags
// spanning lines or paragraph boundaries cannot leak their body into speech.
// Newlines are retained to keep the surrounding document structure stable.
func suppressActiveHTML(value string) string {
	var out strings.Builder
	for cursor := 0; cursor < len(value); {
		start, tag := nextActiveHTMLOpen(value, cursor)
		if start < 0 {
			out.WriteString(value[cursor:])
			break
		}
		out.WriteString(value[cursor:start])
		openEnd := findHTMLTagEnd(value, start)
		if openEnd < 0 {
			writeSuppressedNewlines(&out, value[start:])
			break
		}
		opening := strings.TrimSpace(value[start:openEnd])
		if tag == "embed" || strings.HasSuffix(opening, "/>") {
			writeSuppressedNewlines(&out, value[start:openEnd])
			cursor = openEnd
			continue
		}
		closeEnd := findActiveHTMLClose(value, openEnd, tag)
		if closeEnd < 0 {
			writeSuppressedNewlines(&out, value[start:])
			break
		}
		writeSuppressedNewlines(&out, value[start:closeEnd])
		cursor = closeEnd
	}
	return out.String()
}

func nextActiveHTMLOpen(value string, start int) (int, string) {
	for cursor := start; cursor < len(value); {
		offset := strings.IndexByte(value[cursor:], '<')
		if offset < 0 {
			return -1, ""
		}
		candidate := cursor + offset
		if tag := activeHTMLTagAt(value, candidate); tag != "" {
			return candidate, tag
		}
		cursor = candidate + 1
	}
	return -1, ""
}

// activeHTMLTagAt names the active element that opens at start, "" for none.
func activeHTMLTagAt(value string, start int) string {
	for _, tag := range []string{"script", "style", "object", "embed", "iframe"} {
		if htmlTagNameAt(value, start, tag, false) {
			return tag
		}
	}
	return ""
}

// findActiveHTMLClose returns the end of a boundary-valid, balanced close.
// Treating nested active tags as balanced is deliberately stricter than an
// HTML renderer and prevents malformed input from exposing a tail as speech.
func findActiveHTMLClose(value string, start int, tag string) int {
	depth := 1
	for cursor := start; cursor < len(value); {
		offset := strings.IndexByte(value[cursor:], '<')
		if offset < 0 {
			return -1
		}
		candidate := cursor + offset
		if htmlTagNameAt(value, candidate, tag, true) {
			end := findHTMLTagEnd(value, candidate)
			if end < 0 {
				return -1
			}
			depth--
			if depth == 0 {
				return end
			}
			cursor = end
			continue
		}
		if htmlTagNameAt(value, candidate, tag, false) {
			end := findHTMLTagEnd(value, candidate)
			if end < 0 {
				return -1
			}
			if !strings.HasSuffix(strings.TrimSpace(value[candidate:end]), "/>") {
				depth++
			}
			cursor = end
			continue
		}
		cursor = candidate + 1
	}
	return -1
}

func htmlTagNameAt(value string, start int, name string, closing bool) bool {
	nameStart := start + 1
	if closing {
		if nameStart >= len(value) || value[nameStart] != '/' {
			return false
		}
		nameStart++
	} else if nameStart < len(value) && value[nameStart] == '/' {
		return false
	}
	nameEnd := nameStart + len(name)
	return nameEnd <= len(value) && strings.EqualFold(value[nameStart:nameEnd], name) &&
		(nameEnd == len(value) || isHTMLTagBoundary(value[nameEnd]))
}

func isHTMLTagBoundary(value byte) bool {
	return value == '>' || value == '/' || value == ' ' || value == '\t' || value == '\r' || value == '\n'
}

func writeSuppressedNewlines(dst *strings.Builder, value string) {
	for _, r := range value {
		if r == '\n' {
			dst.WriteByte('\n')
		}
	}
}

// findHTMLTagEnd returns the index immediately after a greater-than sign that
// is outside quoted attribute values.
func findHTMLTagEnd(value string, start int) int {
	var quote byte
	for i := start + 1; i < len(value); i++ {
		if quote != 0 {
			if value[i] == quote {
				quote = 0
			}
			continue
		}
		switch value[i] {
		case '\'', '"':
			quote = value[i]
		case '>':
			return i + 1
		}
	}
	return -1
}

func isMarkdownReferenceDefinition(line string) bool {
	if !strings.HasPrefix(line, "[") {
		return false
	}
	close := strings.Index(line, "]:")
	return close > 1
}

func markdownInlineText(value string) (string, error) {
	value = suppressActiveHTML(html.UnescapeString(value))
	work := len(value)*4 + 1_024
	var out strings.Builder
	for i := 0; i < len(value); {
		if value[i] == '<' {
			if end, ok := inertHTMLTagOrAutolinkEnd(value, i); ok {
				i = end
				continue
			}
		}
		image := value[i] == '!' && i+1 < len(value) && value[i+1] == '['
		if value[i] == '[' || image {
			open := i
			if image {
				open++
			}
			if close := findClosingBracket(value, open+1, &work); work >= 0 && close >= 0 {
				label := value[open+1 : close]
				next := close + 1
				if next < len(value) && value[next] == '(' {
					if end := findClosingParen(value, next+1, &work); work >= 0 && end >= 0 {
						labelText, err := markdownLabelText(label, &work)
						if err != nil {
							return "", err
						}
						out.WriteString(labelText)
						i = end + 1
						continue
					}
				}
				if next < len(value) && value[next] == '[' {
					if end := findUnescapedByte(value, next+1, ']', &work); work >= 0 && end >= 0 {
						labelText, err := markdownLabelText(label, &work)
						if err != nil {
							return "", err
						}
						out.WriteString(labelText)
						i = end + 1
						continue
					}
				}
			}
			if work < 0 {
				return "", fmt.Errorf("%w: Markdown inline work", ErrDocumentLimit)
			}
		}
		if value[i] == '\\' && i+1 < len(value) {
			out.WriteByte(value[i+1])
			i += 2
			continue
		}
		if strings.ContainsRune("*_~`", rune(value[i])) {
			i++
			continue
		}
		out.WriteByte(value[i])
		i++
	}
	return normalizeInlineText(out.String()), nil
}

// markdownLabelText flattens a link label in one pass. It does not recursively
// parse nested brackets: a closing bracket consumes any immediately following
// inline/reference destination, keeping adversarial nesting linear while
// retaining inert human-readable label text.
func markdownLabelText(value string, work *int) (string, error) {
	value = suppressActiveHTML(html.UnescapeString(value))
	var out strings.Builder
	for i := 0; i < len(value); {
		if value[i] == '<' {
			if end, ok := inertHTMLTagOrAutolinkEnd(value, i); ok {
				i = end
				continue
			}
		}
		if value[i] == ']' && i+1 < len(value) {
			switch value[i+1] {
			case '(':
				if end := findClosingParen(value, i+2, work); *work >= 0 && end >= 0 {
					i = end + 1
					continue
				}
			case '[':
				if end := findUnescapedByte(value, i+2, ']', work); *work >= 0 && end >= 0 {
					i = end + 1
					continue
				}
			}
			if *work < 0 {
				return "", fmt.Errorf("%w: Markdown inline work", ErrDocumentLimit)
			}
		}
		if value[i] == '\\' && i+1 < len(value) {
			out.WriteByte(value[i+1])
			i += 2
			continue
		}
		if strings.ContainsRune("![]*_~`", rune(value[i])) {
			i++
			continue
		}
		out.WriteByte(value[i])
		i++
	}
	return normalizeInlineText(out.String()), nil
}

func inertHTMLTagOrAutolinkEnd(value string, start int) (int, bool) {
	end := findHTMLTagEnd(value, start)
	if end < 0 {
		return 0, false
	}
	inside := value[start+1 : end-1]
	lower := strings.ToLower(strings.TrimSpace(inside))
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "mailto:") {
		return end, true
	}
	name := strings.TrimPrefix(inside, "/")
	if name == "" || !isASCIIAlpha(name[0]) {
		return 0, false
	}
	index := 1
	for index < len(name) && (isASCIIAlphaNumeric(name[index]) || name[index] == '-') {
		index++
	}
	if index < len(name) && !isHTMLTagBoundary(name[index]) {
		return 0, false
	}
	return end, true
}

func isASCIIAlpha(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}

func isASCIIAlphaNumeric(value byte) bool {
	return isASCIIAlpha(value) || value >= '0' && value <= '9'
}

func findUnescapedByte(value string, start int, target byte, work *int) int {
	escaped := false
	for i := start; i < len(value); i++ {
		if !consumeMarkdownInlineWork(work) {
			return -1
		}
		if escaped {
			escaped = false
			continue
		}
		if value[i] == '\\' {
			escaped = true
			continue
		}
		if value[i] == target {
			return i
		}
	}
	return -1
}

func findClosingBracket(value string, start int, work *int) int {
	depth := 1
	escaped := false
	for i := start; i < len(value); i++ {
		if !consumeMarkdownInlineWork(work) {
			return -1
		}
		if escaped {
			escaped = false
			continue
		}
		switch value[i] {
		case '\\':
			escaped = true
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func findClosingParen(value string, start int, work *int) int {
	depth := 1
	escaped := false
	for i := start; i < len(value); i++ {
		if !consumeMarkdownInlineWork(work) {
			return -1
		}
		if escaped {
			escaped = false
			continue
		}
		switch value[i] {
		case '\\':
			escaped = true
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func consumeMarkdownInlineWork(work *int) bool {
	if *work <= 0 {
		*work = -1
		return false
	}
	*work--
	return true
}

func normalizeInlineText(value string) string {
	var safe strings.Builder
	for _, r := range value {
		if unicode.IsControl(r) {
			safe.WriteByte(' ')
			continue
		}
		safe.WriteRune(r)
	}
	return strings.Join(strings.Fields(safe.String()), " ")
}

func assignDocumentIDs(sections []DocumentSection) {
	for sectionIndex := range sections {
		section := &sections[sectionIndex]
		section.ID = stableDocumentID("s", sectionIndex, section.Level, section.Heading)
		for paragraphIndex := range section.Paragraphs {
			paragraph := &section.Paragraphs[paragraphIndex]
			paragraph.ID = stableDocumentID("p", sectionIndex, paragraphIndex, paragraph.Text)
		}
	}
}

func stableDocumentID(prefix string, values ...any) string {
	var canonical bytes.Buffer
	writeCanonicalString(&canonical, prefix)
	for _, value := range values {
		switch value := value.(type) {
		case int:
			_ = binary.Write(&canonical, binary.BigEndian, uint64(value))
		case string:
			writeCanonicalString(&canonical, value)
		}
	}
	digest := sha256.Sum256(canonical.Bytes())
	return prefix + "-" + hex.EncodeToString(digest[:16])
}

// canonicalDocumentDigest uses length-prefixed UTF-8 fields and fixed-width
// integers. It intentionally excludes format, source hash and derived IDs, so
// semantically equal normalized sources have the same content digest.
func canonicalDocumentDigest(doc Document) string {
	canonical := sha256.New()
	writeCanonicalString(canonical, "beamfall-document")
	_ = binary.Write(canonical, binary.BigEndian, uint32(DocumentSchemaVersion))
	writeCanonicalString(canonical, doc.Title)
	_ = binary.Write(canonical, binary.BigEndian, uint64(len(doc.Sections)))
	for _, section := range doc.Sections {
		_ = binary.Write(canonical, binary.BigEndian, uint32(section.Level))
		writeCanonicalString(canonical, section.Heading)
		_ = binary.Write(canonical, binary.BigEndian, uint64(len(section.Paragraphs)))
		for _, paragraph := range section.Paragraphs {
			writeCanonicalString(canonical, paragraph.Text)
		}
	}
	return hex.EncodeToString(canonical.Sum(nil))
}

func writeCanonicalString(dst io.Writer, value string) {
	_ = binary.Write(dst, binary.BigEndian, uint64(len(value)))
	_, _ = io.WriteString(dst, value)
}
