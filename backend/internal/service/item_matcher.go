package service

import (
	"regexp"
	"sort"
	"strings"
	"unicode"

	"lsdb-go/backend/internal/repository"
)

var studioAliases = map[string]string{
	"10mu": "10musume", "10musume": "10musume", "1pon": "1pondo", "1pondo": "1pondo",
	"carib": "caribbeancom", "caribbean": "caribbeancom", "caribbeancom": "caribbeancom",
	"caribpr": "caribbeancom-premium", "caribbeancompremium": "caribbeancom-premium",
	"paco": "pacopacomama", "pacopacomama": "pacopacomama", "heyzo": "heyzo",
	"fc2": "fc2", "fc2ppv": "fc2",
}
var (
	dateMatchCode    = regexp.MustCompile(`(?:^|[^0-9])([0-9]{6})([-_\s]+)([0-9]{2,4})(?:[^0-9]|$)`)
	fc2MatchCode     = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(fc2[-_\s]*(?:ppv[-_\s]*)?([0-9]{4,10}))(?:[^0-9]|$)`)
	heyzoMatchCode   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(heyzo[-_\s]*(?:hd[-_\s]*)?([0-9]{3,5}))(?:[^0-9]|$)`)
	catalogMatchCode = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])([a-z]{1,12})([-_\s]*)([0-9]{2,10})(?:[^a-z0-9]|$)`)
	digitsOnly       = regexp.MustCompile(`^[0-9]+$`)
)

func matchWords(value string) []string {
	return strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
func compactMatchName(value string) string { return strings.Join(matchWords(value), "") }
func categoryNamespace(value string) string {
	value = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), "-avi")
	key := compactMatchName(value)
	if alias, ok := studioAliases[key]; ok {
		return alias
	}
	return key
}
func nameStudio(value string) string {
	words := matchWords(value)
	for i, word := range words {
		if i+1 < len(words) {
			if alias, ok := studioAliases[word+words[i+1]]; ok {
				return alias
			}
		}
		if alias, ok := studioAliases[word]; ok {
			return alias
		}
	}
	return ""
}
func codeSeparator(sep string) string {
	switch {
	case strings.Contains(sep, "_"):
		return "_"
	case strings.Contains(sep, "-"):
		return "-"
	default:
		return ""
	}
}
func extractNameCode(value, category string) (string, string) {
	if loc := dateMatchCode.FindStringSubmatchIndex(value); loc != nil {
		code := "date:" + value[loc[2]:loc[3]] + ":" + codeSeparator(value[loc[4]:loc[5]]) + ":" + value[loc[6]:loc[7]]
		return code, value[:loc[2]] + " " + value[loc[7]:]
	}
	if loc := fc2MatchCode.FindStringSubmatchIndex(value); loc != nil {
		return "fc2:" + value[loc[4]:loc[5]], value[:loc[2]] + " " + value[loc[3]:]
	}
	if loc := heyzoMatchCode.FindStringSubmatchIndex(value); loc != nil {
		return "heyzo:" + value[loc[4]:loc[5]], value[:loc[2]] + " " + value[loc[3]:]
	}
	if loc := catalogMatchCode.FindStringSubmatchIndex(value); loc != nil {
		prefix := strings.ToLower(value[loc[2]:loc[3]])
		if _, brand := studioAliases[prefix]; !brand {
			code := "catalog:" + prefix + ":" + codeSeparator(value[loc[4]:loc[5]]) + ":" + value[loc[6]:loc[7]]
			return code, value[:loc[2]] + " " + value[loc[7]:]
		}
	}
	compact := compactMatchName(value)
	namespace := categoryNamespace(category)
	if namespace == "fc2" {
		compact = strings.TrimPrefix(compact, "ppv")
	}
	if digitsOnly.MatchString(compact) && (namespace == "fc2" || namespace == "heyzo") {
		return namespace + ":" + compact, ""
	}
	return "", value
}
func nameCode(value, category string) string {
	code, _ := extractNameCode(value, category)
	return code
}
func extraWordsMatchItem(remainder string, extraWords []string, indexed indexedMatchItem) bool {
	if len(extraWords) == 0 {
		return true
	}
	if extraStudio := nameStudio(remainder); extraStudio != "" {
		if categoryNamespace(indexed.item.Category) == extraStudio || indexed.studio == extraStudio {
			return true
		}
	}
	extraPhrase := " " + strings.Join(extraWords, " ") + " "
	if catWords := matchWords(indexed.item.Category); len(catWords) > 0 && strings.Contains(" "+strings.Join(catWords, " ")+" ", extraPhrase) {
		return true
	}
	if nameWords := matchWords(indexed.item.Name); len(nameWords) > 0 && strings.Contains(" "+strings.Join(nameWords, " ")+" ", extraPhrase) {
		return true
	}
	return false
}

type MatchCandidate struct {
	repository.MatchItem
	Subcategory     string   `json:"subcategory"`
	Thumbnail       *string  `json:"thumbnail"`
	Tags            []string `json:"tags"`
	MatchedBy       string   `json:"matchedBy"`
	CategoryMatched bool     `json:"categoryMatched"`
	strength        int
}

type indexedMatchItem struct {
	item   repository.MatchItem
	studio string
	code   string
}
type itemMatcher struct {
	codes map[string][]indexedMatchItem
}

func newItemMatcher(items []repository.MatchItem) *itemMatcher {
	m := &itemMatcher{codes: map[string][]indexedMatchItem{}}
	for _, item := range items {
		code := nameCode(item.Name, item.Category)
		indexed := indexedMatchItem{item: item, studio: nameStudio(item.Name), code: code}
		key := compactMatchName(item.Name)
		if key == "" {
			continue
		}
		if code != "" {
			m.codes[code] = append(m.codes[code], indexed)
		}
		// A numeric name is complete, not a substring of a longer identifier.
		if digitsOnly.MatchString(key) && len(key) >= 4 {
			m.codes["digits:"+key] = append(m.codes["digits:"+key], indexed)
		}
	}
	return m
}
func (m *itemMatcher) Candidates(folder string) []MatchCandidate {
	code, remainder := extractNameCode(folder, "")
	if code == "" {
		return []MatchCandidate{}
	}
	studio := nameStudio(folder)
	words := matchWords(folder)
	extraWords := matchWords(remainder)
	compactFolder := compactMatchName(folder)
	found := map[int64]MatchCandidate{}
	add := func(items []indexedMatchItem, strength int, reason string) {
		for _, indexed := range items {
			if studio != "" && indexed.studio != "" && studio != indexed.studio {
				continue
			}
			if indexed.code != "" && code != indexed.code {
				continue
			}
			if !extraWordsMatchItem(remainder, extraWords, indexed) {
				continue
			}
			itemStrength, itemReason := strength, reason
			if compactFolder != "" && compactMatchName(indexed.item.Name) == compactFolder {
				itemStrength, itemReason = 3, "name"
			}
			if prior, ok := found[indexed.item.ID]; ok && prior.strength >= itemStrength {
				continue
			}
			category := categoryNamespace(indexed.item.Category)
			categoryMatched := category != "" && (category == studio || strings.Contains(" "+strings.Join(words, " ")+" ", " "+strings.Join(matchWords(indexed.item.Category), " ")+" "))
			found[indexed.item.ID] = MatchCandidate{MatchItem: indexed.item, MatchedBy: itemReason, CategoryMatched: categoryMatched, strength: itemStrength}
		}
	}
	add(m.codes[code], 2, "code")
	if strings.HasPrefix(code, "fc2:") || strings.HasPrefix(code, "heyzo:") {
		add(m.codes["digits:"+strings.SplitN(code, ":", 2)[1]], 2, "code")
	}
	result := []MatchCandidate{}
	for _, candidate := range found {
		result = append(result, candidate)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].strength != result[j].strength {
			return result[i].strength > result[j].strength
		}
		if result[i].CategoryMatched != result[j].CategoryMatched {
			return result[i].CategoryMatched
		}
		return result[i].ID < result[j].ID
	})
	return result
}
