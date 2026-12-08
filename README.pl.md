# MIDE – Memory IDE

**Szybka analiza zajętości dysku dla Windows.** MIDE pokazuje, ile miejsca zajmują foldery, i pomaga
znaleźć te, które zjadają dysk – lista z sortowaniem, mapa (treemap), tryb „znajdź winowajcę” i lista
typowych folderów do sprzątania. Prawy przycisk na dowolnym folderze w Eksploratorze → **Otwórz w MIDE**.

[English README](README.md)

![MIDE – interfejs po polsku](docs/screenshots/polish-ui.png)

## Funkcje

- **Szybkie, równoległe skanowanie** dysku lub folderu (bez wchodzenia w junction/symlinki – nic nie jest liczone podwójnie).
- **Lista + mapa** bieżącego folderu: paski udziału, rozmiary, liczba plików, data modyfikacji.
- **Znajdź winowajcę** – sam schodzi w głąb, zawsze do podfolderu, który zajmuje ponad połowę rodzica.
- **Największe foldery** – tam, gdzie faktycznie leżą dane (bez folderów-„przejściówek”), z filtrem „nieruszane od”.
- **Największe pliki**, **Typy plików** (miejsce wg rozszerzenia) i **Sprzątanie** (`node_modules`, cache, Temp, pobrane aktualizacje Windows, środowiska Pythona…).
- Przełącznik **Na dysku / Rozmiar** – jak „Rozmiar na dysku” / „Rozmiar” we Właściwościach.
- Przenoszenie do Kosza, otwieranie w Eksploratorze, kopiowanie ścieżki, ponowny skan folderu – z menu lub klawiatury.
- Wpis **„Otwórz w MIDE” w menu kontekstowym Windows 11** dla folderów i tła folderu (dyski: w „Pokaż więcej opcji”).
- **Motyw jasny / ciemny / systemowy.**
- **12 języków** – automatycznie język wyświetlania Windows, a gdy go nie ma – angielski; zmiana w ⚙ Ustawieniach.
- Jeden plik `MIDE.exe` (Go + WebView2, w Windows 11 nic nie trzeba doinstalowywać). Wszystko zostaje na komputerze – bez sieci i telemetrii.

## Zrzuty ekranu

| | |
|---|---|
| ![Okno główne – ciemny motyw](docs/screenshots/main-dark.png) | ![Okno główne – jasny motyw](docs/screenshots/main-light.png) |
| **Ciemny motyw** – lista folderów i mapa | **Jasny motyw** |
| ![Znajdź winowajcę](docs/screenshots/culprit.png) | ![Największe foldery](docs/screenshots/biggest-folders.png) |
| **Znajdź winowajcę** – ścieżka do folderu, który zajmuje najwięcej | **Największe foldery** – z filtrami głębokości i „nieruszane od” |
| ![Typy plików](docs/screenshots/file-types.png) | ![Sprzątanie](docs/screenshots/cleanup.png) |
| **Typy plików** – miejsce wg rozszerzenia | **Sprzątanie** – typowe foldery z cache i plikami tymczasowymi |

![Ustawienia](docs/screenshots/settings.png)
<p align="center"><em>Ustawienia – język, motyw i integracja z systemem.</em></p>

## Języki

English, Čeština, Deutsch, Español, Français, Italiano, Nederlands, Polski, Português (Brasil),
Українська, 日本語, 简体中文.

Domyślnie MIDE bierze pierwszy język wyświetlania Windows, dla którego ma tłumaczenie, a w ostateczności
angielski. Język zmienisz w ⚙ **Ustawienia → Język**; za nim podąża też wpis „Otwórz w MIDE” w menu.

Tłumaczenia to pliki JSON w [`ui/i18n/`](ui/i18n), wspólne dla interfejsu i kodu w Go. Nowy język:
skopiuj `en.json` do `<kod>.json` (np. `sv.json`), przetłumacz wartości i ustaw `"_name"` na nazwę
języka w tym języku. Klucze z końcówką `.one` / `.few` / `.many` / `.other` to formy liczby mnogiej
([reguły CLDR](https://www.unicode.org/cldr/charts/latest/supplemental/language_plural_rules.html)),
`{zmienne}` zostają bez zmian. Brakujące klucze są brane z angielskiego.

## Pobieranie i instalacja

1. Pobierz `MIDE.exe` ze strony [Releases](../../releases) (albo zbuduj – niżej).
2. Uruchom. Żeby dodać wpis do menu kontekstowego, kliknij ⚙ → **Zainstaluj i dodaj do menu**
   (albo `MIDE.exe --install`). Program kopiuje się do `%LOCALAPPDATA%\Programs\MIDE` – bez uprawnień administratora.
3. Odinstalowanie: ⚙ → **Odinstaluj**, *Ustawienia → Aplikacje* w Windows albo `MIDE.exe --uninstall`.

Wymagania: Windows 11 x64 ([WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/) jest wbudowany).
Windows 10 z zainstalowanym WebView2 powinien działać, ale nie był testowany i nie ma nowego menu kontekstowego.

> **Nowe menu Windows 11** przyjmuje wpisy tylko z *podpisanego* pakietu. Przy podpisie własnym MIDE
> raz prosi (okno UAC) o zaufanie swojemu certyfikatowi; wersja niepodpisana wymaga Trybu dewelopera.
> Bez tego wpis i tak jest w „Pokaż więcej opcji”. Szczegóły: [PODPISYWANIE.md](PODPISYWANIE.md).
>
> Pobrany z internetu exe bez zaufanego podpisu wywołuje ostrzeżenie SmartScreen
> („System Windows ochronił ten komputer” → *Więcej informacji* → *Uruchom mimo to*).

## Użycie

- Prawy przycisk na folderze, w tle folderu albo na dysku → **Otwórz w MIDE**.
- `MIDE.exe [ścieżka]` – otwiera okno i od razu skanuje.
- `MIDE.exe --install` / `--uninstall` – integracja z systemem (`--quiet` – wynik w konsoli zamiast okienka,
  `--no-trust` – bez prośby o zaufanie certyfikatowi).
- Klawiatura: Enter – otwórz · Backspace – w górę · Alt+← – wstecz · Del – do Kosza · F5 – ponowny skan ·
  Ctrl+F – filtr · Ctrl+G – znajdź winowajcę · Ctrl+O – wybierz folder.
- Ustawienia, ostatnie foldery i układ okna: `%LOCALAPPDATA%\MIDE\settings.json`.

## Budowanie

Wymagania:

- [Go](https://go.dev/dl/) 1.26 lub nowszy
- Visual Studio 2022 (albo Build Tools) z **Programowaniem aplikacji klasycznych w C++** i **Windows 10/11 SDK** –
  do DLL menu Windows 11, `signtool` i `makeappx`
- `go-winres` (skrypt instaluje go sam)

```powershell
.\build.ps1                       # kompilacja -> dist\MIDE.exe (bez podpisu)
.\build.ps1 -SelfSigned           # podpis certyfikatem własnym (tworzony przy pierwszym użyciu)
.\build.ps1 -Version 1.2.0        # wersja programu i pakietu
.\build.ps1 -SelfSigned -Install  # kompilacja i instalacja na tym komputerze
```

Skrypt kompiluje `shellext\MIDEShell.cpp`, przygotowuje pakiet menu w `shellext\out` (wbudowywany w exe),
generuje zasoby Windows i uruchamia `go build`. Samo `go build` działa dopiero po jednokrotnym
uruchomieniu `build.ps1`, które tworzy `shellext\out`.

Praca nad interfejsem bez przebudowy: `$env:MIDE_UI_DIR = "ui"; dist\MIDE.exe --serve C:\jakis\folder`
i otwórz wypisany adres w przeglądarce – zmiany w HTML, CSS, JS i tłumaczeniach widać po odświeżeniu strony.

## Jak działa wpis w nowym menu Windows 11

`shellext\MIDEShell.cpp` to rozszerzenie `IExplorerCommand`, rejestrowane przez pakiet MSIX typu *sparse*
(`shellext\AppxManifest.xml`), wskazujący folder instalacji. Instalator próbuje kolejno:

1. podpisany `MIDE.msix` (`Add-AppxPackage -ExternalLocation`) – przy certyfikacie własnym najpierw,
   za zgodą użytkownika (UAC), dodaje `MIDE.cer` do „Zaufanych osób”;
2. niepodpisany manifest (`Add-AppxPackage -Register`) – tylko w Trybie dewelopera;
3. w ostateczności klasyczny wpis w rejestrze (widoczny w „Pokaż więcej opcji”).

Tekst wpisu jest czytany z `HKCU\Software\MIDE\MenuTitle`, więc zmienia się razem z językiem MIDE.

## Pliki

| Ścieżka | Co robi |
|---|---|
| `main.go` | start programu, wiersz poleceń, okno WebView2 |
| `scanner.go` | równoległe skanowanie (`GetFileInformationByHandleEx`, bez wchodzenia w junction/symlinki) |
| `api.go` | lokalne API HTTP dla interfejsu (127.0.0.1, losowy port i token) |
| `i18n.go` | wykrywanie języka i tłumaczenia tekstów z Go |
| `prefs.go` | ustawienia (`settings.json`), pierwsze malowanie strony z motywem i językiem |
| `install.go` | instalacja/odinstalowanie, rejestr, pakiet menu Windows 11, zaufanie certyfikatowi |
| `winapi.go` | Kosz, Eksplorator, dyski, ciemny pasek tytułu |
| `ui/` | interfejs – HTML/CSS/JS i `i18n/*.json` (wbudowane w exe) |
| `shellext/` | rozszerzenie menu Windows 11 (C++) i manifest pakietu |
| `winres/` | ikona i informacje o wersji |
| `tools/genicon` | generator ikony |
| `build.ps1` | budowanie, podpisywanie, pakowanie |

## Licencja

[MIT](LICENSE)
