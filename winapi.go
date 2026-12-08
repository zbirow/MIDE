package main

import (
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procSHFileOperationW      = shell32.NewProc("SHFileOperationW")
	procSHChangeNotify        = shell32.NewProc("SHChangeNotify")
	procGetDpiForSystem       = user32.NewProc("GetDpiForSystem")
	procSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	procGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
	procSetWindowPos          = user32.NewProc("SetWindowPos")
	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
	procGetDiskFreeSpaceExW   = kernel32.NewProc("GetDiskFreeSpaceExW")
	procGetVolumeInformationW = kernel32.NewProc("GetVolumeInformationW")
)

// shfileopstruct – SHFILEOPSTRUCTW (x64, naturalne wyrównanie)
type shfileopstruct struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

const (
	foDelete           = 3
	fofSilent          = 0x0004
	fofNoConfirmation  = 0x0010
	fofAllowUndo       = 0x0040
	fofNoErrorUI       = 0x0400
	fofWantNukeWarning = 0x4000
)

// moveToRecycleBin przenosi plik/katalog do Kosza.
func moveToRecycleBin(hwnd uintptr, path string) error {
	u := utf16From(path)
	u = append(u, 0) // podwójne zero na końcu listy
	op := shfileopstruct{
		hwnd:   hwnd,
		wFunc:  foDelete,
		pFrom:  &u[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofWantNukeWarning,
	}
	r, _, _ := procSHFileOperationW.Call(uintptr(unsafe.Pointer(&op)))
	if r != 0 {
		return errors.New(tr("err.trashCode", "code", itoa(int64(r))))
	}
	if op.fAnyOperationsAborted != 0 {
		return errors.New(tr("err.aborted"))
	}
	return nil
}

func utf16From(s string) []uint16 {
	u, _ := windows.UTF16FromString(s) // zakończone zerem
	return u
}

func itoa(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	var b [24]byte
	i := len(b)
	for {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
		if v == 0 {
			break
		}
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func showInExplorer(path string, selectItem bool) error {
	var cmd *exec.Cmd
	if selectItem {
		cmd = exec.Command("explorer.exe")
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	} else {
		cmd = exec.Command("explorer.exe")
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe "` + path + `"`}
	}
	return cmd.Start() // explorer zwraca kod != 0 nawet przy sukcesie
}

func openWithShell(path string) error {
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", path)
	return cmd.Start()
}

type DriveInfo struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	FS    string `json:"fs"`
	Total int64  `json:"total"`
	Free  int64  `json:"free"`
	Type  string `json:"type"`
}

func diskSpace(path string) (total, free int64) {
	p, _ := windows.UTF16PtrFromString(path)
	var freeAvail, tot, totFree uint64
	r, _, _ := procGetDiskFreeSpaceExW.Call(uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&freeAvail)), uintptr(unsafe.Pointer(&tot)), uintptr(unsafe.Pointer(&totFree)))
	if r == 0 {
		return 0, 0
	}
	return int64(tot), int64(totFree)
}

func listDrives() []DriveInfo {
	mask, _ := windows.GetLogicalDrives()
	var out []DriveInfo
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		rp, _ := windows.UTF16PtrFromString(root)
		t := windows.GetDriveType(rp)
		typ := "fixed"
		switch t {
		case windows.DRIVE_REMOVABLE:
			typ = "removable"
		case windows.DRIVE_REMOTE:
			typ = "network"
		case windows.DRIVE_CDROM:
			typ = "cd"
		case windows.DRIVE_RAMDISK:
			typ = "ramdisk"
		case windows.DRIVE_NO_ROOT_DIR, windows.DRIVE_UNKNOWN:
			continue
		}
		label := make([]uint16, 261)
		fs := make([]uint16, 261)
		procGetVolumeInformationW.Call(uintptr(unsafe.Pointer(rp)), uintptr(unsafe.Pointer(&label[0])), 261,
			0, 0, 0, uintptr(unsafe.Pointer(&fs[0])), 261)
		total, free := diskSpace(root)
		if total == 0 && t == windows.DRIVE_CDROM {
			continue
		}
		out = append(out, DriveInfo{Path: root, Label: windows.UTF16ToString(label), FS: windows.UTF16ToString(fs),
			Total: total, Free: free, Type: typ})
	}
	return out
}

// systemUsesDarkTheme czyta ustawienie motywu aplikacji z rejestru.
func systemUsesDarkTheme() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return false
	}
	return v == 0
}

func setDarkTitleBar(hwnd uintptr, dark bool) {
	if procDwmSetWindowAttribute.Find() != nil {
		return
	}
	var v int32
	if dark {
		v = 1
	}
	// DWMWA_USE_IMMERSIVE_DARK_MODE = 20
	procDwmSetWindowAttribute.Call(hwnd, 20, uintptr(unsafe.Pointer(&v)), 4)
	// Odśwież ramkę
	const swpFlags = 0x0001 | 0x0002 | 0x0004 | 0x0020 // NOSIZE|NOMOVE|NOZORDER|FRAMECHANGED
	procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpFlags)
}

func systemDPI() int {
	if procGetDpiForSystem.Find() != nil {
		return 96
	}
	r, _, _ := procGetDpiForSystem.Call()
	if r == 0 {
		return 96
	}
	return int(r)
}

func screenSize() (int, int) {
	w, _, _ := procGetSystemMetrics.Call(0) // SM_CXSCREEN
	h, _, _ := procGetSystemMetrics.Call(1)
	return int(w), int(h)
}

func shellNotifyAssocChanged() {
	// SHCNE_ASSOCCHANGED = 0x08000000, SHCNF_IDLIST = 0
	procSHChangeNotify.Call(0x08000000, 0, 0, 0)
}

func normalizeDirArg(p string) string {
	p = strings.Trim(strings.TrimSpace(p), `"`)
	if len(p) == 2 && p[1] == ':' {
		p += `\`
	}
	return p
}
