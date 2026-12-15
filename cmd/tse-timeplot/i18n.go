package main

import (
	_ "embed"
	"net/http"
)

//go:embed i18n.js
var localeJS []byte

//go:embed locales.json
var localeCatalog []byte

//go:embed assets/model_selection_en.svg
var modelSelectionEnglishSVG []byte

func englishUI(r *http.Request) bool {
	return r.Header.Get("X-TimePlot-Language") == "en"
}
