package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	b "github.com/reve-llc/reve/server/integration"
)

func TestListingTranslations(t *testing.T) {
	draft := b.ListingContent{Fields: map[string]string{"title": "Home", "policies": "New rules"}, Translations: map[string]map[string]b.ListingTranslation{
		"es": {"title": {Text: "Casa", Source: "Home"}, "policies": {Text: "Antiguas", Source: "Private old rules"}},
	}}
	if !validTranslations(draft) {
		t.Fatal("rejected a supported language")
	}
	public := publication(draft).Translations["es"]
	if len(public) != 1 || public["title"].Text != "Casa" || public["title"].Source != "" || len(draft.Translations["es"]) != 2 {
		t.Fatalf("unexpected published fields %#v", public)
	}
	draft.Translations["es"]["nightly"] = b.ListingTranslation{Text: "1"}
	if validTranslations(draft) {
		t.Fatal("accepted price translation")
	}
	draft.Translations = map[string]map[string]b.ListingTranslation{"xx": {}}
	if validTranslations(draft) {
		t.Fatal("accepted unknown language")
	}
}

func TestLocalizedFeedbackEnvelope(t *testing.T) {
	recorder := httptest.NewRecorder()
	writeError(recorder, 401, "Incorrect email or password.")
	var got struct {
		Error  string
		Code   string
		Params map[string]int
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Error != "Incorrect email or password." || got.Code != "invalid_credentials" || got.Params["status"] != recorder.Code {
		t.Fatalf("unexpected error response %s", recorder.Body)
	}
}
