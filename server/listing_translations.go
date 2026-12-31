package main

import (
	"slices"
	"strings"

	b "github.com/reve-llc/reve/server/integration"
)

var listingLanguages = []string{"en", "es", "fr", "de", "it", "ht", "pt", "nl", "ru", "zh-Hans", "zh-Hant", "ar", "hi", "ja", "ko"}
var translatedFields = []string{"title", "description", "amenities", "policies"}

func validTranslations(content b.ListingContent) bool {
	for language, fields := range content.Translations {
		if !slices.Contains(listingLanguages, language) {
			return false
		}
		for key, value := range fields {
			if !slices.Contains(translatedFields, key) || len(value.Text) > 4000 || len(value.Source) > 4000 ||
				strings.ContainsRune(value.Text, 0) || strings.ContainsRune(value.Source, 0) {
				return false
			}
		}
	}
	return true
}

// Publishing a revision must never disclose an earlier draft through Source.
// Keep stale translations in the editor, including on subsequent reopens.
func publication(draft b.ListingContent) b.ListingContent {
	result := draft
	result.Translations = make(map[string]map[string]b.ListingTranslation)
	for lang, fields := range draft.Translations {
		for _, key := range translatedFields {
			value := fields[key]
			if strings.TrimSpace(value.Text) == "" || value.Source == "" || value.Source != draft.Fields[key] {
				continue
			}
			if result.Translations[lang] == nil {
				result.Translations[lang] = make(map[string]b.ListingTranslation)
			}
			result.Translations[lang][key] = b.ListingTranslation{Text: value.Text}
		}
	}
	return result
}
