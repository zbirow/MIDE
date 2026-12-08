// MIDE (Memory IDE) – analiza zajętości katalogów z GUI (WebView2) i integracją z menu kontekstowym.
//
//	MIDE.exe [katalog]     – otwiera okno (i od razu skanuje katalog)
//	MIDE.exe --install     – instaluje do %LOCALAPPDATA%\Programs\MIDE i dodaje wpis do menu
//	MIDE.exe --uninstall   – usuwa integrację i pliki
//	  --quiet              – wynik na stdout zamiast okienka
//	  --no-trust           – przy instalacji nie proś o zaufanie certyfikatowi samopodpisanemu
//	MIDE.exe --serve [kat] – tylko serwer HTTP (do testów w przeglądarce)
package main

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jchv/go-webview2"
	"github.com/ncruces/zenity"
)

//go:embed ui
var uiFS embed.FS

func main() {
	runtime.LockOSThread()

	var path string
	serve := false
	trust := true
	for _, a := range os.Args[1:] {
		if strings.EqualFold(a, "--quiet") {
			quiet = true
		}
		if strings.EqualFold(a, "--no-trust") {
			trust = false
		}
	}
	for _, a := range os.Args[1:] {
		switch strings.ToLower(a) {
		case "--quiet", "--no-trust":
		case "--install", "/install":
			res, err := install(trust)
			report(tr("rep.install"), res, err)
			return
		case "--uninstall", "/uninstall":
			res, err := uninstall(trust)
			report(tr("rep.uninstall"), res, err)
			return
		case "--serve":
			serve = true
		default:
			if path == "" {
				path = normalizeDirArg(a)
			}
		}
	}

	app := newApp()
	if path != "" {
		if err := app.startScan(path); err != nil {
			zenity.Error(err.Error(), zenity.Title(appName))
		}
	}
	addr, err := app.listen()
	if err != nil {
		zenity.Error(tr("main.uiServerFail", "err", err.Error()), zenity.Title(appName))
		return
	}
	url := "http://" + addr + "/?t=" + app.token

	if serve {
		fmt.Println(url)
		select {}
	}

	scale := float64(systemDPI()) / 96
	sw, sh := screenSize()
	width := int(1400 * scale)
	height := int(900 * scale)
	if width > sw*92/100 {
		width = sw * 92 / 100
	}
	if height > sh*88/100 {
		height = sh * 88 / 100
	}

	// go-webview2 przekazuje ścieżkę danych do loadera WebView2 bez ochrony przed GC:
	// przy równoległym skanowaniu bufor bywał nadpisany i WebView2 zakładało folder
	// o przypadkowej nazwie w bieżącym katalogu. Zmienna środowiskowa ma pierwszeństwo
	// przed parametrem, a po utworzeniu okna jest usuwana, żeby nie dziedziczyły jej
	// programy otwierane z MIDE.
	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), appName, "WebView2")
	os.Setenv("WEBVIEW2_USER_DATA_FOLDER", dataDir)
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:  dataDir,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  appName,
			Width:  uint(width),
			Height: uint(height),
			IconId: 1,
			Center: true,
		},
	})
	os.Unsetenv("WEBVIEW2_USER_DATA_FOLDER")
	if w == nil {
		zenity.Error(tr("main.webview"), zenity.Title(appName))
		return
	}
	defer w.Destroy()

	hwnd := uintptr(w.Window())
	app.hwnd = hwnd
	setDarkTitleBar(hwnd, app.prefs.darkTheme())
	w.SetSize(int(760*scale), int(520*scale), webview2.HintMin)
	w.Bind("mideSetTitle", func(t string) {
		w.Dispatch(func() { w.SetTitle(t) })
	})
	w.Bind("mideSetDark", func(dark bool) {
		w.Dispatch(func() { setDarkTitleBar(hwnd, dark) })
	})
	w.Navigate(url)
	w.Run()
}

// quiet: wynik instalacji na stdout zamiast okienka (do skryptów).
var quiet bool

func report(title string, res InstallResult, err error) {
	if quiet {
		for _, s := range res.Steps {
			fmt.Println("OK:", s)
		}
		if res.Warning != "" {
			fmt.Println("WARNING:", res.Warning)
		}
		if err != nil {
			fmt.Println("ERROR:", err)
			os.Exit(1)
		}
		return
	}
	if err != nil {
		zenity.Error(tr("rep.failed", "title", title, "err", err.Error()), zenity.Title(appName))
		return
	}
	msg := "• " + strings.Join(res.Steps, "\n• ")
	if res.Warning != "" {
		zenity.Warning(msg+"\n\n"+tr("rep.warning")+": "+res.Warning, zenity.Title(appName+" – "+title))
		return
	}
	zenity.Info(msg, zenity.Title(appName+" – "+title))
}
