package audiobook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	sdk "github.com/beamfall/plugin-sdk"
)

const (
	// AudiobookshelfImporterID is the stable bundle-local Migration Wizard ID.
	AudiobookshelfImporterID = "audiobookshelf"
	// ImporterID is the domain-neutral composition-root name for this plugin's
	// sole Migration Wizard source.
	ImporterID = AudiobookshelfImporterID

	maxAudiobookshelfExportBytes = 64 << 20
	audiobookshelfPageItems      = 256
	audiobookshelfIDScheme       = "audiobookshelf"
	maxAudiobookshelfRecords     = 250_000
	maxAudiobookshelfJSONDepth   = 128
	maxAudiobookshelfIDBytes     = 4 << 10
	maxAudiobookshelfPathBytes   = 16 << 10
	maxAudiobookshelfTimeBytes   = 256
)

var errAudiobookshelfExportTooLarge = errors.New("audiobookshelf export exceeds 64 MB size limit")
var errAudiobookshelfMultipleProgressSources = errors.New("audiobookshelf export contains progress for multiple users or sections")
var errAudiobookshelfLimit = errors.New("audiobookshelf export exceeds an ingestion limit")
var errAudiobookshelfUnsafeFile = errors.New("audiobookshelf export must be one regular non-symlink file")
var errAudiobookshelfConflictingPath = errors.New("audiobookshelf item id maps to conflicting paths")

func newAudiobookshelfJSONDecoder(r io.Reader) *json.Decoder {
	decoder := json.NewDecoder(r)
	decoder.UseNumber()
	return decoder
}

type audiobookshelfSource struct {
	path string
}

func (audiobookshelfSource) Categories() []string {
	return []string{sdk.CategoryWatchState}
}

func (s audiobookshelfSource) Items(ctx context.Context) ([]sdk.ForeignItem, error) {
	items := make([]sdk.ForeignItem, 0)
	err := s.Stream(ctx, "", func(_ context.Context, page []sdk.ForeignItem, _ string) error {
		items = append(items, page...)
		return nil
	})
	return items, err
}

func (s audiobookshelfSource) Stream(
	ctx context.Context,
	checkpoint string,
	emit func(context.Context, []sdk.ForeignItem, string) error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := openAudiobookshelfImport(s.path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	pager, err := newAudiobookshelfPageEmitter(ctx, checkpoint, emit)
	if err != nil {
		return err
	}
	return streamAudiobookshelfReader(ctx, f, pager)
}

func streamAudiobookshelfReader(
	ctx context.Context,
	reader io.ReadSeeker,
	pager *audiobookshelfPageEmitter,
) error {
	row := 0
	kind, err := audiobookshelfRootKind(ctx, reader)
	if err != nil {
		return err
	}
	if kind == 0 || kind == 'n' {
		return pager.finish()
	}
	if kind == '[' {
		paths, err := inspectAudiobookshelfRootArray(ctx, reader)
		if err != nil {
			return err
		}
		if err := streamAudiobookshelfArray(ctx, reader, paths, pager, &row); err != nil {
			return err
		}
		return pager.finish()
	}
	if kind != '{' {
		return errors.New("audiobookshelf export must be a JSON array or object")
	}
	paths, section, err := inspectAudiobookshelfEnvelope(ctx, reader)
	if err != nil {
		return err
	}
	if section != audiobookshelfNoProgress {
		if err := streamAudiobookshelfEnvelopeSection(ctx, reader, section, paths, pager, &row); err != nil {
			return err
		}
	}
	return pager.finish()
}

func inspectAudiobookshelfRootArray(ctx context.Context, reader io.ReadSeeker) (map[string]string, error) {
	if err := resetAudiobookshelfImport(ctx, reader); err != nil {
		return nil, err
	}
	decoder := newAudiobookshelfJSONDecoder(io.LimitReader(reader, maxAudiobookshelfExportBytes+1))
	paths := make(map[string]string)
	if _, err := countAudiobookshelfArray(ctx, decoder, paths); err != nil {
		return nil, err
	}
	if err := audiobookshelfJSONEOF(decoder); err != nil {
		return nil, err
	}
	return paths, nil
}

type audiobookshelfProgressSection uint8

const (
	audiobookshelfNoProgress audiobookshelfProgressSection = iota
	audiobookshelfTopProgress
	audiobookshelfSingleUser
	audiobookshelfUsers
)

func audiobookshelfRootKind(ctx context.Context, reader io.ReadSeeker) (byte, error) {
	if err := resetAudiobookshelfImport(ctx, reader); err != nil {
		return 0, err
	}
	decoder := newAudiobookshelfJSONDecoder(io.LimitReader(reader, maxAudiobookshelfExportBytes+1))
	token, err := decoder.Token()
	if err == io.EOF {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if token == nil {
		if err := audiobookshelfJSONEOF(decoder); err != nil {
			return 0, err
		}
		return 'n', nil
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return 0, errors.New("audiobookshelf export must be a JSON array or object")
	}
	return byte(delim), nil
}

func inspectAudiobookshelfEnvelope(
	ctx context.Context,
	reader io.ReadSeeker,
) (map[string]string, audiobookshelfProgressSection, error) {
	if err := resetAudiobookshelfImport(ctx, reader); err != nil {
		return nil, 0, err
	}
	decoder := newAudiobookshelfJSONDecoder(io.LimitReader(reader, maxAudiobookshelfExportBytes+1))
	start, err := decoder.Token()
	if err != nil {
		return nil, 0, err
	}
	if start != json.Delim('{') {
		return nil, 0, errors.New("audiobookshelf export must be a JSON object")
	}
	libraryPaths := map[string]string{}
	itemPaths := map[string]string{}
	progressUsers := 0
	selected := audiobookshelfNoProgress
	seen := map[string]bool{}
	itemRows := 0
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		key, err := decoder.Token()
		if err != nil {
			return nil, 0, err
		}
		field := audiobookshelfField(key, "libraryItems", "items", "users", "mediaProgress", "user")
		// encoding/json keeps only the last of a repeated key, which the
		// forward-only streaming passes cannot honor, so refuse the export.
		if field != "" && seen[field] {
			return nil, 0, errAudiobookshelfDuplicateKey
		}
		seen[field] = true
		var count int
		var section audiobookshelfProgressSection
		switch field {
		case "libraryItems":
			err = collectAudiobookshelfPaths(ctx, decoder, libraryPaths, &itemRows)
		case "items":
			err = collectAudiobookshelfPaths(ctx, decoder, itemPaths, &itemRows)
		case "mediaProgress":
			section = audiobookshelfTopProgress
			count, err = countAudiobookshelfArray(ctx, decoder, libraryPaths)
			count = min(count, 1)
		case "user":
			section = audiobookshelfSingleUser
			var hasProgress bool
			hasProgress, err = audiobookshelfUserHasProgress(ctx, decoder, libraryPaths)
			if hasProgress {
				count = 1
			}
		case "users":
			section = audiobookshelfUsers
			count, err = countAudiobookshelfProgressUsers(ctx, decoder, libraryPaths)
		default:
			err = skipAudiobookshelfJSONValue(ctx, decoder)
		}
		if err != nil {
			return nil, 0, err
		}
		if count > 0 {
			progressUsers += count
			selected = section
		}
	}
	if _, err := decoder.Token(); err != nil {
		return nil, 0, err
	}
	if err := audiobookshelfJSONEOF(decoder); err != nil {
		return nil, 0, err
	}
	if progressUsers > 1 {
		return nil, audiobookshelfNoProgress, errAudiobookshelfMultipleProgressSources
	}
	for id, path := range itemPaths {
		if err := addAudiobookshelfPath(libraryPaths, id, path); err != nil {
			return nil, 0, err
		}
	}
	return libraryPaths, selected, nil
}

func collectAudiobookshelfPaths(
	ctx context.Context,
	decoder *json.Decoder,
	paths map[string]string,
	rows *int,
) error {
	start, err := decoder.Token()
	if err != nil {
		return err
	}
	if start == nil {
		return nil
	}
	if start != json.Delim('[') {
		return errors.New("audiobookshelf items must be an array")
	}
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return err
		}
		item, err := decodeAudiobookshelfItem(ctx, decoder)
		if err != nil {
			return err
		}
		(*rows)++
		if *rows > maxAudiobookshelfRecords {
			return fmt.Errorf("%w: item mappings > %d", errAudiobookshelfLimit, maxAudiobookshelfRecords)
		}
		if item.ID != "" {
			if err := validateAudiobookshelfIdentifier(item.ID); err != nil {
				return err
			}
		}
		if item.Path != "" {
			if err := validateAudiobookshelfPath(item.Path); err != nil {
				return err
			}
		}
		if item.ID != "" && item.Path != "" {
			if err := addAudiobookshelfPath(paths, item.ID, item.Path); err != nil {
				return err
			}
		}
	}
	_, err = decoder.Token()
	return err
}

func countAudiobookshelfProgressUsers(
	ctx context.Context,
	decoder *json.Decoder,
	paths map[string]string,
) (int, error) {
	start, err := decoder.Token()
	if err != nil {
		return 0, err
	}
	if start == nil {
		return 0, nil
	}
	if start != json.Delim('[') {
		return 0, errors.New("audiobookshelf users must be an array")
	}
	users := 0
	rows := 0
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		rows++
		if rows > maxAudiobookshelfRecords {
			return 0, fmt.Errorf("%w: users > %d", errAudiobookshelfLimit, maxAudiobookshelfRecords)
		}
		hasProgress, err := audiobookshelfUserHasProgress(ctx, decoder, paths)
		if err != nil {
			return 0, err
		}
		if hasProgress {
			users++
		}
	}
	_, err = decoder.Token()
	return users, err
}

func audiobookshelfUserHasProgress(
	ctx context.Context,
	decoder *json.Decoder,
	paths map[string]string,
) (bool, error) {
	start, err := decoder.Token()
	if err != nil {
		return false, err
	}
	if start == nil {
		return false, nil
	}
	if start != json.Delim('{') {
		return false, errors.New("audiobookshelf user must be an object")
	}
	hasProgress := false
	seenProgress := false
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		key, err := decoder.Token()
		if err != nil {
			return false, err
		}
		if audiobookshelfField(key, "mediaProgress") != "" {
			if seenProgress {
				return false, errAudiobookshelfDuplicateKey
			}
			seenProgress = true
			var count int
			count, err = countAudiobookshelfArray(ctx, decoder, paths)
			hasProgress = count > 0
		} else {
			err = skipAudiobookshelfJSONValue(ctx, decoder)
		}
		if err != nil {
			return false, err
		}
	}
	_, err = decoder.Token()
	return hasProgress, err
}

func countAudiobookshelfArray(
	ctx context.Context,
	decoder *json.Decoder,
	paths map[string]string,
) (int, error) {
	start, err := decoder.Token()
	if err != nil {
		return 0, err
	}
	if start == nil {
		return 0, nil
	}
	if start != json.Delim('[') {
		return 0, errors.New("audiobookshelf progress must be an array")
	}
	count := 0
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		progress, err := decodeAudiobookshelfProgress(ctx, decoder)
		if err != nil {
			return 0, err
		}
		count++
		if count > maxAudiobookshelfRecords {
			return 0, fmt.Errorf("%w: progress rows > %d", errAudiobookshelfLimit, maxAudiobookshelfRecords)
		}
		if _, err := progress.foreignItem(paths); err != nil {
			return 0, fmt.Errorf("audiobookshelf progress row %d: %w", count, err)
		}
	}
	_, err = decoder.Token()
	return count, err
}

func streamAudiobookshelfArray(
	ctx context.Context,
	reader io.ReadSeeker,
	paths map[string]string,
	pager *audiobookshelfPageEmitter,
	row *int,
) error {
	if err := resetAudiobookshelfImport(ctx, reader); err != nil {
		return err
	}
	decoder := newAudiobookshelfJSONDecoder(io.LimitReader(reader, maxAudiobookshelfExportBytes+1))
	if err := streamAudiobookshelfProgress(ctx, decoder, paths, pager, row); err != nil {
		return err
	}
	return audiobookshelfJSONEOF(decoder)
}

func streamAudiobookshelfEnvelopeSection(
	ctx context.Context,
	reader io.ReadSeeker,
	section audiobookshelfProgressSection,
	paths map[string]string,
	pager *audiobookshelfPageEmitter,
	row *int,
) error {
	if err := resetAudiobookshelfImport(ctx, reader); err != nil {
		return err
	}
	decoder := newAudiobookshelfJSONDecoder(io.LimitReader(reader, maxAudiobookshelfExportBytes+1))
	start, err := decoder.Token()
	if err != nil {
		return err
	}
	if start != json.Delim('{') {
		return errors.New("audiobookshelf export must be a JSON object")
	}
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return err
		}
		key, err := decoder.Token()
		if err != nil {
			return err
		}
		field := audiobookshelfField(key, "mediaProgress", "user", "users")
		switch {
		case section == audiobookshelfTopProgress && field == "mediaProgress":
			err = streamAudiobookshelfProgress(ctx, decoder, paths, pager, row)
		case section == audiobookshelfSingleUser && field == "user":
			err = streamAudiobookshelfUser(ctx, decoder, paths, pager, row)
		case section == audiobookshelfUsers && field == "users":
			err = streamAudiobookshelfUsers(ctx, decoder, paths, pager, row)
		default:
			err = skipAudiobookshelfJSONValue(ctx, decoder)
		}
		if err != nil {
			return err
		}
	}
	if _, err = decoder.Token(); err != nil {
		return err
	}
	return audiobookshelfJSONEOF(decoder)
}

var errAudiobookshelfDuplicateKey = errors.New("audiobookshelf export repeats a JSON key")

// audiobookshelfField returns the entry of fields that the object key token
// names, or "" when it names none. It ignores case like encoding/json so all
// streaming inspection and emission passes interpret field names identically.
func audiobookshelfField(key json.Token, fields ...string) string {
	name, ok := key.(string)
	if !ok {
		return ""
	}
	for _, field := range fields {
		if strings.EqualFold(name, field) {
			return field
		}
	}
	return ""
}

func audiobookshelfJSONEOF(decoder *json.Decoder) error {
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return errors.New("audiobookshelf export has a trailing JSON value")
		}
		return err
	}
	return nil
}

func streamAudiobookshelfUsers(
	ctx context.Context,
	decoder *json.Decoder,
	paths map[string]string,
	pager *audiobookshelfPageEmitter,
	row *int,
) error {
	start, err := decoder.Token()
	if err != nil {
		return err
	}
	if start == nil {
		return nil
	}
	if start != json.Delim('[') {
		return errors.New("audiobookshelf users must be an array")
	}
	for decoder.More() {
		if err := streamAudiobookshelfUser(ctx, decoder, paths, pager, row); err != nil {
			return err
		}
	}
	_, err = decoder.Token()
	return err
}

func streamAudiobookshelfUser(
	ctx context.Context,
	decoder *json.Decoder,
	paths map[string]string,
	pager *audiobookshelfPageEmitter,
	row *int,
) error {
	start, err := decoder.Token()
	if err != nil {
		return err
	}
	if start == nil {
		return nil
	}
	if start != json.Delim('{') {
		return errors.New("audiobookshelf user must be an object")
	}
	seenProgress := false
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return err
		}
		key, err := decoder.Token()
		if err != nil {
			return err
		}
		if audiobookshelfField(key, "mediaProgress") != "" {
			if seenProgress {
				return errAudiobookshelfDuplicateKey
			}
			seenProgress = true
			err = streamAudiobookshelfProgress(ctx, decoder, paths, pager, row)
		} else {
			err = skipAudiobookshelfJSONValue(ctx, decoder)
		}
		if err != nil {
			return err
		}
	}
	_, err = decoder.Token()
	return err
}

func streamAudiobookshelfProgress(
	ctx context.Context,
	decoder *json.Decoder,
	paths map[string]string,
	pager *audiobookshelfPageEmitter,
	row *int,
) error {
	start, err := decoder.Token()
	if err != nil {
		return err
	}
	if start == nil {
		return nil
	}
	if start != json.Delim('[') {
		return errors.New("audiobookshelf progress must be an array")
	}
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if *row >= maxAudiobookshelfRecords {
			return fmt.Errorf("%w: progress rows > %d", errAudiobookshelfLimit, maxAudiobookshelfRecords)
		}
		progress, err := decodeAudiobookshelfProgress(ctx, decoder)
		if err != nil {
			return err
		}
		(*row)++
		item, err := progress.foreignItem(paths)
		if err != nil {
			return fmt.Errorf("audiobookshelf progress row %d: %w", *row, err)
		}
		if err := pager.add(item); err != nil {
			return err
		}
	}
	_, err = decoder.Token()
	return err
}

func openAudiobookshelfImport(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect audiobookshelf export: %w", err)
	}
	if before.Mode()&os.ModeSymlink != 0 || !before.Mode().IsRegular() {
		return nil, errAudiobookshelfUnsafeFile
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open audiobookshelf export: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(before, info) {
		_ = f.Close()
		return nil, errAudiobookshelfUnsafeFile
	}
	after, err := os.Lstat(path)
	if err != nil || after.Mode()&os.ModeSymlink != 0 || !after.Mode().IsRegular() ||
		!os.SameFile(after, info) {
		_ = f.Close()
		return nil, errAudiobookshelfUnsafeFile
	}
	if info.Size() < 0 || info.Size() > maxAudiobookshelfExportBytes {
		_ = f.Close()
		return nil, errAudiobookshelfExportTooLarge
	}
	return f, nil
}

func resetAudiobookshelfImport(ctx context.Context, reader io.ReadSeeker) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind audiobookshelf export: %w", err)
	}
	return nil
}

func addAudiobookshelfPath(paths map[string]string, id, path string) error {
	if err := validateAudiobookshelfIdentifier(id); err != nil {
		return err
	}
	if err := validateAudiobookshelfPath(path); err != nil {
		return err
	}
	if existing, ok := paths[id]; ok && existing != path {
		return fmt.Errorf("%w: %q", errAudiobookshelfConflictingPath, id)
	}
	paths[id] = path
	return nil
}

func validateAudiobookshelfIdentifier(id string) error {
	if id == "" || !utf8.ValidString(id) || len(id) > maxAudiobookshelfIDBytes {
		return fmt.Errorf("%w: invalid item id", errAudiobookshelfLimit)
	}
	for _, r := range id {
		if unicode.IsControl(r) {
			return fmt.Errorf("%w: item id contains a control character", errAudiobookshelfLimit)
		}
	}
	return nil
}

func validateAudiobookshelfPath(path string) error {
	if path == "" || !utf8.ValidString(path) || len(path) > maxAudiobookshelfPathBytes {
		return fmt.Errorf("%w: invalid item path", errAudiobookshelfLimit)
	}
	for _, r := range path {
		if unicode.IsControl(r) {
			return fmt.Errorf("%w: item path contains a control character", errAudiobookshelfLimit)
		}
	}
	for _, segment := range strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' }) {
		if segment == ".." {
			return fmt.Errorf("%w: item path contains parent traversal", errAudiobookshelfLimit)
		}
	}
	return nil
}

type audiobookshelfPageEmitter struct {
	ctx    context.Context
	emit   func(context.Context, []sdk.ForeignItem, string) error
	resume int
	seen   int
	page   []sdk.ForeignItem
}

func newAudiobookshelfPageEmitter(
	ctx context.Context,
	checkpoint string,
	emit func(context.Context, []sdk.ForeignItem, string) error,
) (*audiobookshelfPageEmitter, error) {
	resume, err := importCheckpoint(checkpoint)
	if err != nil {
		return nil, err
	}
	return &audiobookshelfPageEmitter{
		ctx:    ctx,
		emit:   emit,
		resume: resume,
		page:   make([]sdk.ForeignItem, 0, audiobookshelfPageItems),
	}, nil
}

func (p *audiobookshelfPageEmitter) add(item sdk.ForeignItem) error {
	if err := p.ctx.Err(); err != nil {
		return err
	}
	p.seen++
	if p.seen <= p.resume {
		return nil
	}
	p.page = append(p.page, item)
	if len(p.page) < audiobookshelfPageItems {
		return nil
	}
	return p.flush()
}

func (p *audiobookshelfPageEmitter) finish() error {
	if err := p.ctx.Err(); err != nil {
		return err
	}
	if p.seen < p.resume {
		return fmt.Errorf("invalid audiobookshelf checkpoint %d: beyond source", p.resume)
	}
	return p.flush()
}

func (p *audiobookshelfPageEmitter) flush() error {
	if len(p.page) == 0 {
		return nil
	}
	if err := p.emit(p.ctx, p.page, strconv.Itoa(p.seen)); err != nil {
		return err
	}
	if err := p.ctx.Err(); err != nil {
		return err
	}
	p.page = make([]sdk.ForeignItem, 0, audiobookshelfPageItems)
	return nil
}

func skipAudiobookshelfJSONValue(ctx context.Context, decoder *json.Decoder) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	if delim != '{' && delim != '[' {
		return errors.New("audiobookshelf export has an unexpected JSON delimiter")
	}
	depth := 1
	for depth > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		token, err = decoder.Token()
		if err != nil {
			return err
		}
		nested, ok := token.(json.Delim)
		if !ok {
			continue
		}
		switch nested {
		case '{', '[':
			depth++
			if depth > maxAudiobookshelfJSONDepth {
				return fmt.Errorf("%w: JSON depth > %d", errAudiobookshelfLimit, maxAudiobookshelfJSONDepth)
			}
		case '}', ']':
			depth--
		default:
			return errors.New("audiobookshelf export has an unexpected JSON delimiter")
		}
	}
	return nil
}

func importCheckpoint(checkpoint string) (int, error) {
	if checkpoint == "" {
		return 0, nil
	}
	index, err := strconv.Atoi(checkpoint)
	if err != nil || index < 0 || index > maxAudiobookshelfRecords {
		return 0, fmt.Errorf("invalid audiobookshelf checkpoint %q", checkpoint)
	}
	return index, nil
}

// NewAudiobookshelfSource returns a Migration Wizard source for an
// Audiobookshelf user/progress JSON export.
func NewAudiobookshelfSource(path string) sdk.Source { //nolint:staticcheck // deliberate SDK 0.x compatibility path for pre-streaming consumers
	return audiobookshelfSource{path: path}
}

// NewImportSource is the domain-neutral composition-root constructor.
func NewImportSource(path string) sdk.Source { //nolint:staticcheck // deliberate SDK 0.x compatibility path for pre-streaming consumers
	return NewAudiobookshelfSource(path)
}

// MigrationSource lets Core discover this plugin's compiled importer through
// the same Parser value it already registers for scanning, without teaching
// the domain-agnostic composition root any source-system names.
func (*Parser) MigrationSource(importerID string, _ []string, path string) (sdk.Source, bool) { //nolint:staticcheck // deliberate SDK 0.x compatibility path for pre-streaming consumers
	if importerID != ImporterID {
		return nil, false
	}
	return NewImportSource(path), true
}

type audiobookshelfItem struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

type audiobookshelfProgress struct {
	LibraryItemID string          `json:"libraryItemId"`
	MediaItemID   string          `json:"mediaItemId"`
	Path          string          `json:"path"`
	MediaPath     string          `json:"mediaPath"`
	CurrentTime   float64         `json:"currentTime"`
	Duration      float64         `json:"duration"`
	IsFinished    bool            `json:"isFinished"`
	LastUpdate    json.RawMessage `json:"lastUpdate"`
}

func decodeAudiobookshelfItem(ctx context.Context, decoder *json.Decoder) (audiobookshelfItem, error) {
	start, err := decoder.Token()
	if err != nil {
		return audiobookshelfItem{}, err
	}
	if start == nil {
		return audiobookshelfItem{}, nil
	}
	if start != json.Delim('{') {
		return audiobookshelfItem{}, errors.New("audiobookshelf item must be an object")
	}
	var item audiobookshelfItem
	var seen uint8
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return audiobookshelfItem{}, err
		}
		key, err := decoder.Token()
		if err != nil {
			return audiobookshelfItem{}, err
		}
		field := audiobookshelfField(key, "id", "path")
		var bit uint8
		switch field {
		case "id":
			bit = 1 << 0
		case "path":
			bit = 1 << 1
		}
		if bit != 0 && seen&bit != 0 {
			return audiobookshelfItem{}, errAudiobookshelfDuplicateKey
		}
		seen |= bit
		switch field {
		case "id":
			item.ID, err = decodeAudiobookshelfString(decoder)
		case "path":
			item.Path, err = decodeAudiobookshelfString(decoder)
		default:
			err = skipAudiobookshelfJSONValue(ctx, decoder)
		}
		if err != nil {
			return audiobookshelfItem{}, err
		}
	}
	if _, err := decoder.Token(); err != nil {
		return audiobookshelfItem{}, err
	}
	return item, nil
}

func decodeAudiobookshelfProgress(
	ctx context.Context,
	decoder *json.Decoder,
) (audiobookshelfProgress, error) {
	start, err := decoder.Token()
	if err != nil {
		return audiobookshelfProgress{}, err
	}
	if start == nil {
		return audiobookshelfProgress{}, nil
	}
	if start != json.Delim('{') {
		return audiobookshelfProgress{}, errors.New("audiobookshelf progress row must be an object")
	}
	var progress audiobookshelfProgress
	var seen uint16
	for decoder.More() {
		if err := ctx.Err(); err != nil {
			return audiobookshelfProgress{}, err
		}
		key, err := decoder.Token()
		if err != nil {
			return audiobookshelfProgress{}, err
		}
		field := audiobookshelfField(
			key, "libraryItemId", "mediaItemId", "path", "mediaPath",
			"currentTime", "duration", "isFinished", "lastUpdate")
		var bit uint16
		switch field {
		case "libraryItemId":
			bit = 1 << 0
		case "mediaItemId":
			bit = 1 << 1
		case "path":
			bit = 1 << 2
		case "mediaPath":
			bit = 1 << 3
		case "currentTime":
			bit = 1 << 4
		case "duration":
			bit = 1 << 5
		case "isFinished":
			bit = 1 << 6
		case "lastUpdate":
			bit = 1 << 7
		}
		if bit != 0 && seen&bit != 0 {
			return audiobookshelfProgress{}, errAudiobookshelfDuplicateKey
		}
		seen |= bit
		switch field {
		case "libraryItemId":
			progress.LibraryItemID, err = decodeAudiobookshelfString(decoder)
		case "mediaItemId":
			progress.MediaItemID, err = decodeAudiobookshelfString(decoder)
		case "path":
			progress.Path, err = decodeAudiobookshelfString(decoder)
		case "mediaPath":
			progress.MediaPath, err = decodeAudiobookshelfString(decoder)
		case "currentTime":
			progress.CurrentTime, err = decodeAudiobookshelfFloat(decoder)
		case "duration":
			progress.Duration, err = decodeAudiobookshelfFloat(decoder)
		case "isFinished":
			progress.IsFinished, err = decodeAudiobookshelfBool(decoder)
		case "lastUpdate":
			progress.LastUpdate, err = decodeAudiobookshelfTimestamp(decoder)
			if err == nil && len(progress.LastUpdate) > maxAudiobookshelfTimeBytes {
				err = fmt.Errorf("%w: lastUpdate bytes > %d", errAudiobookshelfLimit, maxAudiobookshelfTimeBytes)
			}
		default:
			err = skipAudiobookshelfJSONValue(ctx, decoder)
		}
		if err != nil {
			return audiobookshelfProgress{}, err
		}
	}
	if _, err := decoder.Token(); err != nil {
		return audiobookshelfProgress{}, err
	}
	return progress, nil
}

func decodeAudiobookshelfString(decoder *json.Decoder) (string, error) {
	token, err := decoder.Token()
	if err != nil || token == nil {
		return "", err
	}
	value, ok := token.(string)
	if !ok {
		return "", errors.New("audiobookshelf field must be a string")
	}
	return value, nil
}

func decodeAudiobookshelfFloat(decoder *json.Decoder) (float64, error) {
	token, err := decoder.Token()
	if err != nil || token == nil {
		return 0, err
	}
	value, ok := token.(json.Number)
	if !ok {
		return 0, errors.New("audiobookshelf field must be a number")
	}
	return value.Float64()
}

func decodeAudiobookshelfBool(decoder *json.Decoder) (bool, error) {
	token, err := decoder.Token()
	if err != nil || token == nil {
		return false, err
	}
	value, ok := token.(bool)
	if !ok {
		return false, errors.New("audiobookshelf field must be a boolean")
	}
	return value, nil
}

func decodeAudiobookshelfTimestamp(decoder *json.Decoder) (json.RawMessage, error) {
	token, err := decoder.Token()
	if err != nil || token == nil {
		return nil, err
	}
	switch value := token.(type) {
	case string:
		encoded, err := json.Marshal(value)
		return encoded, err
	case json.Number:
		return json.RawMessage(value.String()), nil
	default:
		return nil, errors.New("audiobookshelf lastUpdate must be a string or number")
	}
}

// ParseAudiobookshelfExport parses either the MediaProgress array returned by
// Audiobookshelf or an export envelope containing mediaProgress. A server
// backup with more than one progress-bearing user is rejected: one Migration
// Wizard run targets one Beamfall Profile and must not merge users silently.
func ParseAudiobookshelfExport(r io.Reader) ([]sdk.ForeignItem, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxAudiobookshelfExportBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read audiobookshelf export: %w", err)
	}
	if len(data) > maxAudiobookshelfExportBytes {
		return nil, errAudiobookshelfExportTooLarge
	}
	items := make([]sdk.ForeignItem, 0)
	pager, err := newAudiobookshelfPageEmitter(
		context.Background(), "",
		func(_ context.Context, page []sdk.ForeignItem, _ string) error {
			items = append(items, page...)
			return nil
		})
	if err != nil {
		return nil, err
	}
	if err := streamAudiobookshelfReader(context.Background(), bytes.NewReader(data), pager); err != nil {
		return nil, err
	}
	return items, nil
}

func (p audiobookshelfProgress) foreignItem(paths map[string]string) (sdk.ForeignItem, error) {
	id := p.LibraryItemID
	if id == "" {
		id = p.MediaItemID
	}
	path := p.Path
	if path == "" {
		path = p.MediaPath
	}
	if path == "" {
		path = paths[id]
	}
	if path == "" && id == "" {
		return sdk.ForeignItem{}, errors.New("missing path and library item id")
	}
	if id != "" {
		if err := validateAudiobookshelfIdentifier(id); err != nil {
			return sdk.ForeignItem{}, err
		}
	}
	if path != "" {
		if err := validateAudiobookshelfPath(path); err != nil {
			return sdk.ForeignItem{}, err
		}
	}
	if id != "" && path != "" {
		if err := addAudiobookshelfPath(paths, id, path); err != nil {
			return sdk.ForeignItem{}, err
		}
	}

	item := sdk.ForeignItem{
		Path: path,
		WatchState: sdk.WatchState{
			Present:         true,
			PositionSeconds: wholeSeconds(p.CurrentTime),
			DurationSeconds: wholeSeconds(p.Duration),
			Watched:         p.IsFinished,
		},
	}
	if id != "" {
		item.ExternalIDs = []sdk.ExternalID{{Scheme: audiobookshelfIDScheme, Value: id}}
	}
	if len(p.LastUpdate) > 0 && string(p.LastUpdate) != "null" {
		occurredAt, err := parseAudiobookshelfTime(p.LastUpdate)
		if err != nil {
			return sdk.ForeignItem{}, fmt.Errorf("lastUpdate: %w", err)
		}
		item.WatchState.OccurredAt = occurredAt
	}
	return item, nil
}

func wholeSeconds(value float64) int {
	if value <= 0 {
		return 0
	}
	maxInt := int(^uint(0) >> 1)
	if value >= float64(maxInt) {
		return maxInt
	}
	return int(value)
}

func parseAudiobookshelfTime(raw json.RawMessage) (time.Time, error) {
	var text string
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return time.Time{}, err
		}
		if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil {
			return parsed, nil
		}
	} else {
		text = string(raw)
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("unsupported timestamp %q", text)
	}
	// Audiobookshelf timestamps are milliseconds since Unix epoch. Accept
	// second-resolution fixtures as well for older exports.
	var parsed time.Time
	if value < -10_000_000_000 || value > 10_000_000_000 {
		parsed = time.UnixMilli(value)
	} else {
		parsed = time.Unix(value, 0)
	}
	if year := parsed.Year(); year < 0 || year > 9999 {
		return time.Time{}, errors.New("timestamp is outside the supported year range")
	}
	return parsed, nil
}
