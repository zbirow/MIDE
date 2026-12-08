package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"sort"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
)

// Tłumaczenia: ui/i18n/<kod>.json – wspólne dla interfejsu (wstrzykiwane w stronę)
// i dla tekstów z Go (instalacja, błędy, kategorie sprzątania, menu kontekstowe).
// Język: wybór z ustawień ("lang") albo język wyświetlania Windows; gdy nie mamy
// takiego tłumaczenia – angielski. Brakujące klucze też biorą się z angielskiego.

const fallbackLang = "en"

type langInfo struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type dictSet struct {
	dicts map[string]map[string]string
	langs []langInfo
}

var (
	embeddedDictsOnce sync.Once
	embeddedDicts     *dictSet
)

// uiRoot zwraca pliki interfejsu: wbudowane albo – w trybie deweloperskim – z dysku.
func uiRoot() fs.FS {
	if dir := os.Getenv("MIDE_UI_DIR"); dir != "" {
		return os.DirFS(dir)
	}
	sub, _ := fs.Sub(uiFS, "ui")
	return sub
}

func loadDicts(fsys fs.FS) *dictSet {
	ds := &dictSet{dicts: map[string]map[string]string{}}
	entries, _ := fs.ReadDir(fsys, "i18n")
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		data, err := fs.ReadFile(fsys, "i18n/"+name)
		if err != nil {
			continue
		}
		var m map[string]string
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		code := strings.TrimSuffix(name, ".json")
		ds.dicts[code] = m
		ds.langs = append(ds.langs, langInfo{Code: code, Name: m["_name"]})
	}
	sort.Slice(ds.langs, func(i, j int) bool { return ds.langs[i].Code < ds.langs[j].Code })
	return ds
}

// currentDicts: w trybie deweloperskim czytane za każdym razem (edycja bez przebudowy).
func currentDicts() *dictSet {
	if os.Getenv("MIDE_UI_DIR") != "" {
		return loadDicts(uiRoot())
	}
	embeddedDictsOnce.Do(func() { embeddedDicts = loadDicts(uiRoot()) })
	return embeddedDicts
}

// systemLang dopasowuje języki wyświetlania Windows (w kolejności preferencji)
// do dostępnych tłumaczeń.
func systemLang(ds *dictSet) string {
	tags, _ := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	for _, t := range tags {
		if c := matchLang(t, ds); c != "" {
			return c
		}
	}
	return fallbackLang
}

func matchLang(tag string, ds *dictSet) string {
	t := strings.ToLower(strings.ReplaceAll(tag, "_", "-"))
	if t == "" {
		return ""
	}
	if strings.HasPrefix(t, "zh") {
		// mamy tylko chiński uproszczony
		if strings.Contains(t, "hant") || strings.HasSuffix(t, "-tw") || strings.HasSuffix(t, "-hk") || strings.HasSuffix(t, "-mo") {
			return ""
		}
		t = "zh"
	}
	if _, ok := ds.dicts[t]; ok {
		return t
	}
	if i := strings.IndexByte(t, '-'); i > 0 {
		if _, ok := ds.dicts[t[:i]]; ok {
			return t[:i]
		}
	}
	return ""
}

// curLang: język z ustawień, a gdy "system" lub nieznany – język Windows.
func curLang() string {
	ds := currentDicts()
	if p := appPrefs().get("lang"); p != "" && p != "system" {
		if _, ok := ds.dicts[p]; ok {
			return p
		}
	}
	return systemLang(ds)
}

// mergedDict: słownik języka uzupełniony brakującymi kluczami z angielskiego.
func mergedDict(ds *dictSet, lang string) map[string]string {
	out := make(map[string]string, len(ds.dicts[fallbackLang]))
	for k, v := range ds.dicts[fallbackLang] {
		out[k] = v
	}
	for k, v := range ds.dicts[lang] {
		out[k] = v
	}
	return out
}

// tr tłumaczy klucz; kv to pary nazwa/wartość wstawiane w miejsce {nazwa}.
func tr(key string, kv ...string) string {
	ds := currentDicts()
	s, ok := ds.dicts[curLang()][key]
	if !ok {
		if s, ok = ds.dicts[fallbackLang][key]; !ok {
			s = key
		}
	}
	for i := 0; i+1 < len(kv); i += 2 {
		s = strings.ReplaceAll(s, "{"+kv[i]+"}", kv[i+1])
	}
	return s
}

// menuTitle: tekst wpisu w menu kontekstowym Eksploratora ("Open in MIDE").
func menuTitle() string { return tr("menu.title") }
