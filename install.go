package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

// appVersion nadpisuje build.ps1 (-ldflags "-X main.appVersion=...").
var appVersion = "1.0.0"

const (
	appName     = "MIDE"
	settingsKey = `Software\MIDE` // MenuTitle: tekst wpisu w menu (czyta go MIDEShell.dll)
	pkgName     = "MIDE.ContextMenu"
	verbKeyName = "MIDE"
)

// Pliki dla nowego menu Windows 11, przygotowane przez build.ps1 w shellext\out:
// MIDEShell.dll, AppxManifest.xml, Assets\*.png, a w wersji podpisanej także
// MIDE.msix (podpisany pakiet), MIDE.cer (certyfikat) i signing.json.
//
//go:embed shellext/out
var shellFS embed.FS

const shellRoot = "shellext/out"

// signInfo opisuje podpis wbudowanego pakietu (signing.json z build.ps1).
type signInfo struct {
	Publisher  string `json:"publisher"`
	Thumbprint string `json:"thumbprint"`
	SelfSigned bool   `json:"selfSigned"`
}

func embeddedSignInfo() *signInfo {
	data, err := shellFS.ReadFile(shellRoot + "/signing.json")
	if err != nil {
		return nil
	}
	var si signInfo
	if json.Unmarshal(data, &si) != nil || si.Publisher == "" {
		return nil
	}
	return &si
}

// Magazyny certyfikatów komputera, w których MSIX szuka zaufania dla
// certyfikatu samopodpisanego (czytelne bez uprawnień administratora).
func certInMachineStore(thumb, store string) bool {
	thumb = strings.ToUpper(strings.TrimSpace(thumb))
	if thumb == "" {
		return false
	}
	for _, base := range []string{`SOFTWARE\Microsoft\SystemCertificates\`, `SOFTWARE\Policies\Microsoft\SystemCertificates\`} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, base+store+`\Certificates\`+thumb, registry.QUERY_VALUE)
		if err == nil {
			k.Close()
			return true
		}
	}
	return false
}

func certTrusted(thumb string) bool {
	return certInMachineStore(thumb, "TrustedPeople") || certInMachineStore(thumb, "ROOT")
}

// psq zamienia tekst na literał PowerShell w apostrofach.
func psq(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// runElevated uruchamia program jako administrator (okno UAC) i czeka na koniec.
func runElevated(exe, args string) error {
	script := `$ErrorActionPreference='Stop'
try { $p = Start-Process -FilePath ` + psq(exe) + ` -ArgumentList ` + psq(args) + ` -Verb RunAs -WindowStyle Hidden -Wait -PassThru }
catch { 'CANCELLED: ' + $_.Exception.Message; exit 1223 }
exit $p.ExitCode`
	out, err := powershell(script)
	if err != nil {
		if strings.Contains(out, "CANCELLED") {
			return errors.New(tr("inst.uacDenied"))
		}
		return errors.New(tr("inst.cmdFailed", "cmd", filepath.Base(exe), "err", err.Error(), "out", out))
	}
	return nil
}

// addPackage usuwa poprzednią rejestrację pakietu i wykonuje podane polecenie Add-AppxPackage.
func addPackage(cmd string) (string, error) {
	out, err := powershell("$ErrorActionPreference='Stop'\nGet-AppxPackage -Name " + psq(pkgName) + " | Remove-AppxPackage\n" + cmd + "\n'OK'")
	if err != nil || !strings.HasSuffix(out, "OK") {
		if err == nil {
			err = errors.New(tr("inst.noConfirm"))
		}
		return out, err
	}
	return out, nil
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func installDir() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", appName)
}

func installedExe() string { return filepath.Join(installDir(), appName+".exe") }

// Klucze menu klasycznego (Windows 10 / "Pokaż więcej opcji" w Windows 11).
var classicKeys = []string{
	`Software\Classes\Directory\shell\` + verbKeyName,
	`Software\Classes\Directory\Background\shell\` + verbKeyName,
	`Software\Classes\Drive\shell\` + verbKeyName,
}

const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\` + appName

func startMenuLink() string {
	return filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`, appName+".lnk")
}

// writeMenuTitle zapisuje tekst wpisu w menu – MIDEShell.dll czyta go przy każdym
// otwarciu menu, więc zmiana języka działa od razu.
func writeMenuTitle() {
	if k, _, err := registry.CreateKey(registry.CURRENT_USER, settingsKey, registry.SET_VALUE); err == nil {
		k.SetStringValue("MenuTitle", menuTitle())
		k.Close()
	}
}

// applyMenuLanguage: po zmianie języka nowy tekst w nowym i klasycznym menu (jeśli zainstalowano).
func applyMenuLanguage() {
	if !keyExists(uninstallKey) && !keyExists(classicKeys[2]) {
		return
	}
	writeMenuTitle()
	for _, key := range classicKeys {
		if k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE); err == nil {
			k.SetStringValue("", menuTitle())
			k.Close()
		}
	}
}

// displayPath pokazuje ścieżkę w profilu jako %LOCALAPPDATA%\… (bez nazwy użytkownika).
func displayPath(p string) string {
	if la := os.Getenv("LOCALAPPDATA"); la != "" && strings.HasPrefix(strings.ToLower(p), strings.ToLower(la)) {
		return "%LOCALAPPDATA%" + p[len(la):]
	}
	return p
}

// ---------------------------------------------------------------------------

type IntegrationStatus struct {
	InstallDir   string `json:"installDir"`
	Installed    bool   `json:"installed"`
	RunningFrom  string `json:"runningFrom"`
	IsInstalled  bool   `json:"isInstalledCopy"`
	Classic      bool   `json:"classic"`
	ClassicDrive bool   `json:"classicDrive"`
	Modern       bool   `json:"modern"`
	DevMode      bool   `json:"devMode"`
	StartMenu    bool   `json:"startMenu"`
	Signed       bool   `json:"signed"`
	SelfSigned   bool   `json:"selfSigned"`
	CertTrusted  bool   `json:"certTrusted"`
	NeedsTrust   bool   `json:"needsTrust"`
	Publisher    string `json:"publisher,omitempty"`
	Version      string `json:"version"`
}

func sameFile(a, b string) bool {
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}

func keyExists(path string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

func devModeEnabled() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\AppModelUnlock`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AllowDevelopmentWithoutDevLicense")
	return err == nil && v == 1
}

func powershell(script string) (string, error) {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func modernRegistered() bool {
	out, err := powershell(`(Get-AppxPackage -Name '` + pkgName + `' | Measure-Object).Count`)
	return err == nil && strings.TrimSpace(out) != "0" && out != ""
}

func integrationStatus() IntegrationStatus {
	self, _ := os.Executable()
	st := IntegrationStatus{
		InstallDir:  displayPath(installDir()),
		RunningFrom: self,
		DevMode:     devModeEnabled(),
	}
	_, err := os.Stat(installedExe())
	st.Installed = err == nil
	st.IsInstalled = sameFile(self, installedExe())
	st.Classic = keyExists(classicKeys[0] + `\command`)
	st.ClassicDrive = keyExists(classicKeys[2] + `\command`)
	st.Modern = modernRegistered()
	_, err = os.Stat(startMenuLink())
	st.StartMenu = err == nil
	st.Version = appVersion
	if si := embeddedSignInfo(); si != nil {
		st.Signed = true
		st.SelfSigned = si.SelfSigned
		st.Publisher = si.Publisher
		st.CertTrusted = !si.SelfSigned || certTrusted(si.Thumbprint)
		st.NeedsTrust = !st.CertTrusted
	}
	return st
}

// ---------------------------------------------------------------------------

// replaceFile zapisuje plik; jeśli docelowy jest zablokowany (np. DLL załadowana
// przez Eksplorator albo uruchomione exe), najpierw zmienia jego nazwę.
func replaceFile(dst string, write func(io.Writer) error) error {
	tmp := dst + ".new"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := write(f); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	f.Close()
	if err := os.Rename(tmp, dst); err == nil {
		return nil
	}
	old := fmt.Sprintf("%s.old-%d", dst, time.Now().UnixNano())
	if err := os.Rename(dst, old); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("%s: %w", tr("inst.locked", "name", filepath.Base(dst)), err)
	}
	return os.Rename(tmp, dst)
}

func cleanupOldFiles(dir string) {
	matches, _ := filepath.Glob(filepath.Join(dir, "*.old-*"))
	for _, m := range matches {
		os.Remove(m) // zablokowane zostaną usunięte przy następnej instalacji
	}
}

func writeClassicVerb(key, exe, arg string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	k.SetStringValue("", menuTitle())
	k.SetStringValue("Icon", `"`+exe+`",0`)
	k.Close()
	c, _, err := registry.CreateKey(registry.CURRENT_USER, key+`\command`, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.SetStringValue("", `"`+exe+`" "`+arg+`"`)
}

func deleteKeyTree(path string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
	if err == nil {
		subs, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, s := range subs {
			deleteKeyTree(path + `\` + s)
		}
	}
	registry.DeleteKey(registry.CURRENT_USER, path)
}

type InstallResult struct {
	Steps   []string `json:"steps"`
	Warning string   `json:"warning,omitempty"`
}

// install instaluje MIDE dla bieżącego użytkownika. trust pozwala dodać
// samopodpisany certyfikat pakietu do zaufanych (jedno okno UAC).
func install(trust bool) (InstallResult, error) {
	var res InstallResult
	dir := installDir()
	if err := os.MkdirAll(filepath.Join(dir, "Assets"), 0o755); err != nil {
		return res, err
	}
	cleanupOldFiles(dir)

	// 1. kopia programu
	self, err := os.Executable()
	if err != nil {
		return res, err
	}
	exe := installedExe()
	if !sameFile(self, exe) {
		src, err := os.Open(self)
		if err != nil {
			return res, err
		}
		err = replaceFile(exe, func(w io.Writer) error { _, err := io.Copy(w, src); return err })
		src.Close()
		if err != nil {
			return res, err
		}
		res.Steps = append(res.Steps, tr("inst.copied", "dir", dir))
	}

	// 2. pliki pakietu (DLL, manifest, logo, ewentualnie podpisany .msix i certyfikat)
	err = fs.WalkDir(shellFS, shellRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, shellRoot+"/")
		if rel == "signing.json" {
			return nil
		}
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(dst), 0o755)
		data, _ := shellFS.ReadFile(p)
		return replaceFile(dst, func(w io.Writer) error { _, err := w.Write(data); return err })
	})
	if err != nil {
		return res, err
	}

	// 3. nowe menu Windows 11
	//    a) podpisany pakiet .msix – działa bez trybu dewelopera, jeśli Windows ufa certyfikatowi
	//    b) tryb dewelopera – rejestracja niepodpisanego manifestu
	//    c) inaczej zostaje menu klasyczne ("Pokaż więcej opcji")
	modernOK := false
	why := ""
	si := embeddedSignInfo()
	msix := filepath.Join(dir, appName+".msix")
	if si != nil && fileExists(msix) {
		if si.SelfSigned && !certTrusted(si.Thumbprint) {
			if trust {
				cer := filepath.Join(dir, appName+".cer")
				if err := runElevated("certutil.exe", `-addstore TrustedPeople "`+cer+`"`); err != nil {
					why = tr("inst.trustFail", "err", err.Error())
				} else {
					res.Steps = append(res.Steps, tr("inst.trusted", "pub", si.Publisher))
				}
			} else {
				why = tr("inst.untrusted")
			}
		}
		if why == "" {
			if out, err := addPackage("Add-AppxPackage -Path " + psq(msix) + " -ExternalLocation " + psq(dir)); err == nil {
				modernOK = true
				res.Steps = append(res.Steps, tr("inst.addedSigned", "menu", menuTitle()))
			} else {
				why = out
			}
		}
	}
	if !modernOK && devModeEnabled() {
		manifest := filepath.Join(dir, "AppxManifest.xml")
		if out, err := addPackage("Add-AppxPackage -Register " + psq(manifest) + " -ExternalLocation " + psq(dir)); err == nil {
			modernOK = true
			res.Steps = append(res.Steps, tr("inst.addedDev", "menu", menuTitle()))
		} else if why == "" {
			why = out
		}
	}
	if !modernOK {
		if why == "" {
			why = tr("inst.unsignedNoDev")
		}
		res.Warning = tr("inst.notModern", "why", why)
	}

	// 4. menu klasyczne – gdy nowe działa, Windows pokazuje wpis z pakietu także w
	//    "Pokaż więcej opcji", więc dla folderów klasyczny wpis jest tylko zapasem.
	//    Dyski (C:\ itd.) nie są obsługiwane przez pakiet, więc dla nich zawsze klasyczny.
	if modernOK {
		deleteKeyTree(classicKeys[0])
		deleteKeyTree(classicKeys[1])
	} else {
		writeClassicVerb(classicKeys[0], exe, "%V")
		writeClassicVerb(classicKeys[1], exe, "%V")
		res.Steps = append(res.Steps, tr("inst.classicDirs"))
	}
	writeMenuTitle()
	writeClassicVerb(classicKeys[2], exe, "%V")
	res.Steps = append(res.Steps, tr("inst.classicDrives"))

	// 5. skrót w menu Start + wpis w "Zainstalowane aplikacje"
	lnk := startMenuLink()
	ps := fmt.Sprintf(`$s=(New-Object -ComObject WScript.Shell).CreateShortcut('%s'); $s.TargetPath='%s'; $s.WorkingDirectory='%s'; $s.Description=%s; $s.Save()`,
		lnk, exe, dir, psq(tr("inst.shortcutDesc")))
	if _, err := powershell(ps); err == nil {
		res.Steps = append(res.Steps, tr("inst.shortcut"))
	}
	if k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallKey, registry.ALL_ACCESS); err == nil {
		k.SetStringValue("DisplayName", appName)
		k.SetStringValue("DisplayVersion", appVersion)
		k.SetStringValue("Publisher", appName)
		k.SetStringValue("DisplayIcon", `"`+exe+`",0`)
		k.SetStringValue("InstallLocation", dir)
		k.SetStringValue("UninstallString", `"`+exe+`" --uninstall`)
		k.SetDWordValue("NoModify", 1)
		k.SetDWordValue("NoRepair", 1)
		if st, err := os.Stat(exe); err == nil {
			k.SetDWordValue("EstimatedSize", uint32(st.Size()/1024))
		}
		k.Close()
	}
	shellNotifyAssocChanged()
	return res, nil
}

// uninstall usuwa MIDE. untrust pozwala też usunąć certyfikat MIDE z zaufanych (okno UAC).
func uninstall(untrust bool) (InstallResult, error) {
	var res InstallResult
	if out, err := powershell(`Get-AppxPackage -Name '` + pkgName + `' | Remove-AppxPackage`); err != nil {
		res.Warning = tr("uninst.pkgFail", "out", out)
	} else {
		res.Steps = append(res.Steps, tr("uninst.pkg"))
	}
	if si := embeddedSignInfo(); si != nil && si.SelfSigned && certInMachineStore(si.Thumbprint, "TrustedPeople") {
		if !untrust {
			res.Steps = append(res.Steps, tr("uninst.certKept"))
		} else if err := runElevated("certutil.exe", "-delstore TrustedPeople "+si.Thumbprint); err != nil {
			res.Warning = strings.TrimSpace(res.Warning + " " + tr("uninst.certKeptErr", "err", err.Error(), "thumb", si.Thumbprint))
		} else {
			res.Steps = append(res.Steps, tr("uninst.certRemoved"))
		}
	}
	for _, k := range classicKeys {
		deleteKeyTree(k)
	}
	deleteKeyTree(settingsKey)
	res.Steps = append(res.Steps, tr("uninst.classic"))
	os.Remove(startMenuLink())
	deleteKeyTree(uninstallKey)
	shellNotifyAssocChanged()

	// dane WebView2 (pamięć podręczna okna) i ustawienia; folder nadrzędny tylko jeśli pusty
	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), appName)
	os.RemoveAll(filepath.Join(dataDir, "WebView2"))
	os.Remove(prefsPath())
	os.Remove(dataDir)

	// usunięcie plików – z opóźnieniem, bo możemy właśnie działać z tego folderu
	dir := installDir()
	self, _ := os.Executable()
	if strings.HasPrefix(strings.ToLower(self), strings.ToLower(dir)) {
		cmd := exec.Command("cmd.exe")
		cmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow:    true,
			CreationFlags: 0x08000000,
			CmdLine:       `cmd.exe /c ping 127.0.0.1 -n 3 >nul & rmdir /s /q "` + dir + `"`,
		}
		cmd.Start()
	} else {
		os.RemoveAll(dir) // DLL może być zablokowana przez Eksplorator – wtedy zostanie
	}
	res.Steps = append(res.Steps, tr("uninst.files"))
	return res, nil
}

// ---------------------------------------------------------------------------
// API

func (a *App) apiIntegration(r *http.Request) (any, error) {
	return integrationStatus(), nil
}

func (a *App) apiIntegrate(r *http.Request) (any, error) {
	b, err := body[struct {
		Action string
		Trust  bool
	}](r)
	if err != nil {
		return nil, err
	}
	switch b.Action {
	case "install":
		return install(b.Trust)
	case "uninstall":
		return uninstall(true)
	}
	return nil, errors.New(tr("err.unknownAction"))
}
