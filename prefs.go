package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"html"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

// Ustawienia interfejsu (motyw, miara, ostatnie foldery…) w %LOCALAPPDATA%\MIDE\settings.json.
// localStorage się do tego nie nadaje: serwer UI startuje na losowym porcie, więc dla
// WebView2 każde uruchomienie to inne źródło (origin) i zapisane dane by przepadały.

type prefStore struct {
	mu   sync.Mutex
	path string
	m    map[string]string
}

func prefsPath() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), appName, "settings.json")
}

// appPrefs: jedna kopia ustawień na proces (okno, serwer, instalacja z wiersza poleceń).
var appPrefs = sync.OnceValue(loadPrefs)

func loadPrefs() *prefStore {
	p := &prefStore{path: prefsPath(), m: map[string]string{}}
	if data, err := os.ReadFile(p.path); err == nil {
		json.Unmarshal(data, &p.m)
		if p.m == nil {
			p.m = map[string]string{}
		}
	}
	return p
}

func (p *prefStore) get(k string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.m[k]
}

func (p *prefStore) snapshot() map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := make(map[string]string, len(p.m))
	for k, v := range p.m {
		c[k] = v
	}
	return c
}

// update zmienia podane klucze (null usuwa klucz) i zapisuje plik.
func (p *prefStore) update(kv map[string]*string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, v := range kv {
		if v == nil {
			delete(p.m, k)
		} else {
			p.m[k] = *v
		}
	}
	if len(p.m) > 200 {
		return errors.New(tr("err.tooManyPrefs"))
	}
	data, err := json.MarshalIndent(p.m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		return err
	}
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p.path)
}

// darkTheme mówi, czy okno ma być ciemne: wybór użytkownika albo motyw Windows.
func (p *prefStore) darkTheme() bool {
	switch p.get("theme") {
	case "dark":
		return true
	case "light":
		return false
	}
	return systemUsesDarkTheme()
}

func (a *App) apiPrefs(r *http.Request) (any, error) {
	if r.Method == http.MethodPost {
		kv, err := body[map[string]*string](r)
		if err != nil {
			return nil, err
		}
		if err := a.prefs.update(kv); err != nil {
			return nil, err
		}
		if _, ok := kv["lang"]; ok {
			applyMenuLanguage() // tekst „Open in MIDE” w Eksploratorze w nowym języku
		}
		return map[string]bool{"ok": true}, nil
	}
	return a.prefs.snapshot(), nil
}

// i18nPayload: dane języka dla interfejsu (słownik z uzupełnieniami z angielskiego).
type i18nPayload struct {
	Lang  string            `json:"lang"`
	Pref  string            `json:"pref"`
	Sys   string            `json:"sys"`
	Langs []langInfo        `json:"langs"`
	Dict  map[string]string `json:"dict"`
}

var (
	placeholderRe = regexp.MustCompile(`\{\{([A-Za-z0-9_.]+)\}\}`)
	htmlTagRe     = regexp.MustCompile(`<html[^>]*>`)
)

// scriptJSON: JSON do wstawienia w <script type="application/json"> – json.Marshal
// zamienia < > & na sekwencje \u00XX, więc "</script>" nie może się pojawić.
func scriptJSON(id string, v any) []byte {
	data, _ := json.Marshal(v)
	return append(append([]byte(`<script id="`+id+`" type="application/json">`), data...), "</script>\n"...)
}

// serveIndex podaje index.html przetłumaczony ({{klucz}}), z motywem i językiem w <html>
// oraz z ustawieniami i słownikiem dla app.js – pierwsze malowanie jest od razu właściwe.
// Ustawienia trafiają do strony tylko przy poprawnym tokenie w adresie.
func (a *App) serveIndex(w http.ResponseWriter, r *http.Request, ui fs.FS) {
	page, err := fs.ReadFile(ui, "index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	ds := currentDicts()
	lang := curLang()
	dict := mergedDict(ds, lang)
	page = placeholderRe.ReplaceAllFunc(page, func(m []byte) []byte {
		key := string(m[2 : len(m)-2])
		if s, ok := dict[key]; ok {
			return []byte(html.EscapeString(s))
		}
		return []byte(html.EscapeString(key))
	})
	theme := "light"
	if a.prefs.darkTheme() {
		theme = "dark"
	}
	page = htmlTagRe.ReplaceAll(page, []byte(`<html lang="`+lang+`" data-theme="`+theme+`">`))
	head := scriptJSON("i18nData", i18nPayload{Lang: lang, Pref: a.prefs.get("lang"), Sys: systemLang(ds), Langs: ds.langs, Dict: dict})
	if r.URL.Query().Get("t") == a.token {
		head = append(head, scriptJSON("prefsData", a.prefs.snapshot())...)
	}
	page = bytes.Replace(page, []byte(`</head>`), append(head, "</head>"...), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(page)
}
