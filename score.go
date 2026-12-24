package audiobook

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	sdk "github.com/beamfall/plugin-sdk"
	"golang.org/x/text/unicode/norm"
)

// AutoApplyThreshold is the Audiobook plugin's match-confidence cut for
// unattended identification: candidates at or above it auto-apply, below it
// queue for manual review.
const AutoApplyThreshold = 0.75

const (
	// titleWeight, authorWeight, narratorWeight, yearWeight sum to 1.0 when all
	// four signals are available.
	titleWeight    = 0.44
	authorWeight   = 0.28
	narratorWeight = 0.12
	yearWeight     = 0.16

	containmentScore       = 0.85
	noCorroborationPenalty = 0.25
	letterlessScale        = 0.70
	reissueYearScore       = 0.25
)

var _ sdk.MatchScorer = Scorer{}

// Scorer implements sdk.MatchScorer for audiobook Media, weighting ISBN/ASIN
// exact match, title similarity, author similarity, narrator similarity, and
// publication year corroboration.
type Scorer struct{}

// NewScorer returns a ready Scorer.
func NewScorer() *Scorer { return &Scorer{} }

// Score returns a deterministic match confidence in [0, 1] for candidate against
// parsed.
func (Scorer) Score(candidate sdk.Candidate, parsed sdk.ParsedMedia) float64 {
	title := titleScore(parsed.Title, candidate.Title)
	if hasExactIdentifierMatch(candidate, parsed) {
		if title > 0 {
			return 1
		}
		if strings.TrimSpace(parsed.Title) == "" || strings.TrimSpace(candidate.Title) == "" {
			return 0.90
		}
		return 0.85
	}
	if title == 0 {
		return 0
	}

	totalWeight := titleWeight
	weightedSum := titleWeight * title
	corroborated := false

	if score, available := creditScore(parsed.Hints["author"], candidate.Summary, candidate.Title, pairedByline, authorCredit); available {
		totalWeight += authorWeight
		weightedSum += authorWeight * score
		corroborated = true
	}

	if score, available := creditScore(parsed.Hints["narrator"], candidate.Summary, "", narratorCredit); available {
		totalWeight += narratorWeight
		weightedSum += narratorWeight * score
		corroborated = true
	}

	if parsed.Year != 0 {
		totalWeight += yearWeight
		weightedSum += yearWeight * yearScore(parsed.Year, candidate.Year)
		corroborated = true
	}

	var score float64
	if !corroborated {
		score = noCorroborationScore(title)
	} else {
		score = weightedSum / totalWeight
	}

	score = applySequenceAdjustment(score, candidate, parsed)
	if score > 0 && candidate.Popularity > 0 && !math.IsNaN(candidate.Popularity) && !math.IsInf(candidate.Popularity, 0) {
		score += math.Min(candidate.Popularity, 100) * 1e-5
	}
	if !hasLetter(parsed.Title) {
		score *= letterlessScale
	}
	return clamp01(score)
}

func hasExactIdentifierMatch(candidate sdk.Candidate, parsed sdk.ParsedMedia) bool {
	if len(parsed.Hints) == 0 {
		return false
	}
	isbn := normalizedISBN(parsed.Hints["isbn"])
	asin := strings.ToUpper(strings.TrimSpace(parsed.Hints["asin"]))
	if !reFolderASIN.MatchString(asin) {
		asin = ""
	}
	if isbn == "" && asin == "" {
		return false
	}
	matches := func(raw string) bool {
		s := strings.ToUpper(strings.TrimSpace(raw))
		switch {
		case strings.HasPrefix(s, "ISBN:") || strings.HasPrefix(s, "ISBN-"):
			return isbn != "" && compactISBN(s[5:]) == isbn
		case strings.HasPrefix(s, "ASIN:") || strings.HasPrefix(s, "ASIN-"):
			return asin != "" && strings.TrimSpace(s[5:]) == asin
		}
		return (asin != "" && s == asin) || (isbn != "" && compactISBN(s) == isbn)
	}
	if matches(candidate.ID) {
		return true
	}
	if candidate.Summary != "" {
		for _, tok := range strings.Fields(candidate.Summary) {
			if matches(strings.Trim(tok, ".,;:()[]{}<>\"'")) {
				return true
			}
		}
	}
	return false
}

func compactISBN(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "-", ""), " ", "")
}

// An identifier overrides even a completely different title. Check both the
// ISBN shape and its check digit before allowing that override.
func normalizedISBN(raw string) string {
	s := compactISBN(strings.ToUpper(strings.TrimSpace(raw)))
	if !reFolderISBN.MatchString(s) || s == "0000000000" {
		return ""
	}
	sum := 0
	if len(s) == 10 {
		for i, r := range s {
			digit := int(r - '0')
			if r == 'X' {
				digit = 10
			}
			sum += (10 - i) * digit
		}
		if sum%11 == 0 {
			return s
		}
	} else {
		for i, r := range s {
			sum += (1 + 2*(i%2)) * int(r-'0')
		}
		if sum%10 == 0 {
			return s
		}
	}
	return ""
}

func noCorroborationScore(title float64) float64 {
	if title == 1 {
		return 1
	}
	return math.Max(0, title-noCorroborationPenalty)
}

func titleScore(parsedTitle, candTitle string) float64 {
	// "Pride & Prejudice" and "Pride and Prejudice" are one title.
	return bothApostrophes(titleSimilarity, strings.ReplaceAll(parsedTitle, "&", " and "), strings.ReplaceAll(candTitle, "&", " and "))
}

var dropApostrophes = strings.NewReplacer("'", "", "\u2019", "", "\u2018", "", "\u02bc", "", "`", "")

// bothApostrophes scores a against b with an apostrophe as a word break, as in
// a folder named "Ender_s Game", and with it dropped, as in "Enders Game". It
// returns the better score.
func bothApostrophes(score func(a, b string) float64, a, b string) float64 {
	return max(score(a, b), score(dropApostrophes.Replace(a), dropApostrophes.Replace(b)))
}

func titleSimilarity(parsedTitle, candTitle string) float64 {
	a := normalizeText(parsedTitle)
	b := normalizeText(candTitle)
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	if strings.Contains(" "+a+" ", " "+b+" ") || strings.Contains(" "+b+" ", " "+a+" ") {
		return containmentScore
	}
	return jaccardTokens(strings.Fields(a), strings.Fields(b))
}

// Credit lists use the same punctuation between names and roles. Only a known
// role ("Sound design:", "foreword by") begins a new one, so that plot text such
// as "haunted by" is never read as a credit.
const (
	contributionLabel = `(?:with[ \t]+(?:an?[ \t]+)?)?(?:(?:original|new|special|additional)[ \t]+)?` +
		`(?:authors?|narrators?|narration|narrated|read|written|foreword|afterword|introduction|preface|` +
		`translat(?:ion|ed|or)|edit(?:ed|or|ing)|illustrat(?:ed|ions?|or)|adapt(?:ed|ation)|` +
		`produc(?:ed|er|tion)|direct(?:ed|or|ion)|perform(?:ed|er|ance)|compos(?:ed|er)|music|` +
		`sound[ \t]+design(?:ed|er)?|cover[ \t]+(?:art|design))(?:[ \t]*:|[ \t]+by\b)`
	personName = `\p{Lu}[\p{L}.'’-]*(?:[ \t]+(?:\p{Lu}[\p{L}.'’-]*|and|&|de|van|von|le|la))*`
	lowerName  = `\p{Ll}[\p{L}.'’-]*(?:[ \t]+\p{Ll}[\p{L}.'’-]*){0,3}`
	bylineName = `(?:` + personName + `|` + lowerName + `)`
)

var (
	creditBoundary = regexp.MustCompile(`(?im)(?:^|[.;,|])[ \t]*` + contributionLabel)
	authorCredit   = regexp.MustCompile(`(?im)(?:^|[.;,|])[ \t]*(?:authors?:[ \t]*|written by[ \t]+)([^\n]+)`)
	narratorCredit = regexp.MustCompile(`(?im)(?:^|[.;,|])[ \t]*(?:narrators?:[ \t]*|(?:narrated|read) by[ \t]+)([^\n]+)`)
	// A bare "By" can start a plot sentence. Only treat it as a byline when a
	// list of names, each all capitalized or all lowercase, is followed directly
	// by another credit and no lowercase word marks it as prose.
	pairedByline = regexp.MustCompile(`(?m)^[ \t]*[Bb][Yy][ \t]+(` + bylineName + `(?:(?:[;,][ \t]*|[ \t]+(?:and|&)[ \t]+)` + bylineName + `)*)[.;,|]\s*(?i:` + contributionLabel + `)`)
	proseWords   = regexp.MustCompile(`\b(?:the|a|an|is|are|was|were|he|she|it|they|we|his|her|their|himself|herself|of|to|in|on|at|then|now|far|day|night|dawn|dusk|noon|morning|evening)\b`)
)

// Candidate has no structured credits. Only a labelled credit can conflict;
// ordinary prose and the title can corroborate a name but cannot rule it out.
func creditScore(person, summary, title string, labels ...*regexp.Regexp) (float64, bool) {
	if strings.TrimSpace(person) == "" {
		return 0, false
	}
	for _, label := range labels {
		if match := label.FindStringSubmatch(summary); match != nil && (label != pairedByline || !proseWords.MatchString(match[1])) {
			// A semicolon can separate people within a role. Stop only
			// when a new labelled credit begins.
			names := match[1]
			if loc := creditBoundary.FindStringIndex(names); loc != nil {
				names = names[:loc[0]]
			}
			return personMentionScore(person, names), true
		}
	}
	// Don't use a different contributor's name as evidence for a missing role.
	if personMentionScore(person, title) == 1 || (!creditBoundary.MatchString(summary) && personMentionScore(person, summary) == 1) {
		return 1, true
	}
	return 0, false
}

func personMentionScore(person, candidateText string) float64 {
	return bothApostrophes(mentionSimilarity, person, candidateText)
}

func mentionSimilarity(person, candidateText string) float64 {
	normPerson := normalizeText(person)
	normText := normalizeText(candidateText)
	if normPerson == "" || normText == "" {
		return 0
	}
	if strings.Contains(" "+normText+" ", " "+normPerson+" ") {
		return 1
	}
	pTokens := strings.Fields(normPerson)
	if len(pTokens) == 0 {
		return 0
	}
	textSet := make(map[string]struct{})
	for _, t := range strings.Fields(normText) {
		textSet[t] = struct{}{}
	}
	hits := 0
	for _, t := range pTokens {
		if _, ok := textSet[t]; ok {
			hits++
		}
	}
	return float64(hits) / float64(len(pTokens))
}

func yearScore(parsedYear, candYear int) float64 {
	if candYear == 0 {
		return 0
	}
	diff := parsedYear - candYear
	if diff == 0 {
		return 1
	}
	if diff == 1 || diff == -1 {
		return 0.5
	}
	if diff > 1 {
		return reissueYearScore
	}
	return 0
}

func applySequenceAdjustment(score float64, candidate sdk.Candidate, parsed sdk.ParsedMedia) float64 {
	if parsed.Sequence == "" || (!candidate.SequencePresent && candidate.Sequence == 0) {
		return score
	}
	seq, err := strconv.Atoi(strings.TrimSpace(parsed.Sequence))
	if err != nil {
		return score
	}
	if seq == candidate.Sequence {
		return score + 0.03
	}
	return score - 0.05
}

func normalizeText(s string) string {
	nfkd := norm.NFKD.String(s)
	var b strings.Builder
	b.Grow(len(nfkd))
	lastSpace := true
	for _, r := range nfkd {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
			lastSpace = false
		} else if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func jaccardTokens(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	setA := make(map[string]struct{}, len(a))
	for _, t := range a {
		setA[t] = struct{}{}
	}
	setB := make(map[string]struct{}, len(b))
	for _, t := range b {
		setB[t] = struct{}{}
	}
	inter := 0
	for t := range setA {
		if _, ok := setB[t]; ok {
			inter++
		}
	}
	union := len(setA) + len(setB) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return v
}
