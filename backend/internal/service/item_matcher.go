package service

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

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
	dateMatchCode    = regexp.MustCompile(`(?:^|[^0-9])([0-9]{6})[-_\s]+([0-9]{2,4})(?:[^0-9]|$)`)
	fc2MatchCode     = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])fc2[-_\s]*(?:ppv[-_\s]*)?([0-9]{4,10})(?:[^0-9]|$)`)
	heyzoMatchCode   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])heyzo[-_\s]*(?:hd[-_\s]*)?([0-9]{3,5})(?:[^0-9]|$)`)
	catalogMatchCode = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])([a-z]{1,12})[-_\s]*([0-9]{2,10})(?:[^a-z0-9]|$)`)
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
func nameCode(value, category string) string {
	if match := dateMatchCode.FindStringSubmatch(value); match != nil {
		return "date:" + match[1] + ":" + match[2]
	}
	if match := fc2MatchCode.FindStringSubmatch(value); match != nil {
		return "fc2:" + match[1]
	}
	if match := heyzoMatchCode.FindStringSubmatch(value); match != nil {
		return "heyzo:" + match[1]
	}
	if match := catalogMatchCode.FindStringSubmatch(value); match != nil {
		if _, brand := studioAliases[strings.ToLower(match[1])]; !brand {
			return "catalog:" + strings.ToLower(match[1]) + ":" + match[2]
		}
	}
	compact := compactMatchName(value)
	namespace := categoryNamespace(category)
	if namespace == "fc2" {
		compact = strings.TrimPrefix(compact, "ppv")
	}
	if digitsOnly.MatchString(compact) && (namespace == "fc2" || namespace == "heyzo") {
		return namespace + ":" + compact
	}
	return ""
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
}
type itemMatcher struct {
	full    map[string][]indexedMatchItem
	codes   map[string][]indexedMatchItem
	phrases map[string][]indexedMatchItem
}

func newItemMatcher(items []repository.MatchItem) *itemMatcher {
	m := &itemMatcher{full: map[string][]indexedMatchItem{}, codes: map[string][]indexedMatchItem{}, phrases: map[string][]indexedMatchItem{}}
	for _, item := range items {
		indexed := indexedMatchItem{item: item, studio: nameStudio(item.Name)}
		key := compactMatchName(item.Name)
		if key == "" {
			continue
		}
		m.full[key] = append(m.full[key], indexed)
		if code := nameCode(item.Name, item.Category); code != "" {
			m.codes[code] = append(m.codes[code], indexed)
		}
		if utf8.RuneCountInString(key) >= 3 {
			phrase := strings.Join(matchWords(item.Name), " ")
			m.phrases[phrase] = append(m.phrases[phrase], indexed)
		}
		// A numeric name is complete, not a substring of a longer identifier.
		if digitsOnly.MatchString(key) && len(key) >= 4 {
			m.codes["digits:"+key] = append(m.codes["digits:"+key], indexed)
		}
	}
	return m
}
func (m *itemMatcher) Candidates(folder string) []MatchCandidate {
	studio := nameStudio(folder)
	words := matchWords(folder)
	code := nameCode(folder, "")
	found := map[int64]MatchCandidate{}
	add := func(items []indexedMatchItem, strength int, reason string) {
		for _, indexed := range items {
			if studio != "" && indexed.studio != "" && studio != indexed.studio {
				continue
			}
			if prior, ok := found[indexed.item.ID]; ok && prior.strength >= strength {
				continue
			}
			category := categoryNamespace(indexed.item.Category)
			categoryMatched := category != "" && (category == studio || strings.Contains(" "+strings.Join(words, " ")+" ", " "+strings.Join(matchWords(indexed.item.Category), " ")+" "))
			found[indexed.item.ID] = MatchCandidate{MatchItem: indexed.item, MatchedBy: reason, CategoryMatched: categoryMatched, strength: strength}
		}
	}
	add(m.full[compactMatchName(folder)], 3, "name")
	if code != "" {
		add(m.codes[code], 2, "code")
		if strings.HasPrefix(code, "fc2:") || strings.HasPrefix(code, "heyzo:") {
			add(m.codes["digits:"+strings.SplitN(code, ":", 2)[1]], 2, "code")
		}
	}
	// Names match whole words, including separators, never digit fragments.
	for start := 0; start < len(words); start++ {
		for end := start + 1; end <= len(words) && end <= start+8; end++ {
			add(m.phrases[strings.Join(words[start:end], " ")], 1, "nameWords")
		}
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
