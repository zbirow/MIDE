// MIDEShell.dll – wpis "Otwórz w MIDE" w nowym menu kontekstowym Windows 11.
// Implementuje IExplorerCommand; rejestrowany przez pakiet "sparse" (AppxManifest.xml).
// Uruchamia MIDE.exe leżący obok tej biblioteki.

#include <windows.h>
#include <shobjidl_core.h>
#include <shlwapi.h>
#include <string>
#include <new>

#pragma comment(lib, "shlwapi.lib")
#pragma comment(lib, "ole32.lib")
#pragma comment(lib, "user32.lib")
#pragma comment(lib, "advapi32.lib")

// {D8EF4A24-3C02-410C-9F45-1410224710EE}
static const CLSID CLSID_MIDECommand =
    {0xd8ef4a24, 0x3c02, 0x410c, {0x9f, 0x45, 0x14, 0x10, 0x22, 0x47, 0x10, 0xee}};

static HMODULE g_module = nullptr;
static LONG g_objects = 0;
static LONG g_locks = 0;

static std::wstring ModuleDir() {
    wchar_t buf[MAX_PATH * 2] = {};
    DWORD n = GetModuleFileNameW(g_module, buf, ARRAYSIZE(buf));
    std::wstring p(buf, n);
    size_t slash = p.find_last_of(L'\\');
    return slash == std::wstring::npos ? p : p.substr(0, slash);
}

static std::wstring ExePath() { return ModuleDir() + L"\\MIDE.exe"; }

static HRESULT FirstPath(IShellItemArray* items, std::wstring& out) {
    if (!items) return E_INVALIDARG;
    DWORD count = 0;
    HRESULT hr = items->GetCount(&count);
    if (FAILED(hr) || count == 0) return E_FAIL;
    IShellItem* item = nullptr;
    hr = items->GetItemAt(0, &item);
    if (FAILED(hr)) return hr;
    PWSTR name = nullptr;
    hr = item->GetDisplayName(SIGDN_FILESYSPATH, &name);
    if (SUCCEEDED(hr)) {
        out = name;
        CoTaskMemFree(name);
    }
    item->Release();
    return hr;
}

class ExplorerCommand final : public IExplorerCommand {
    LONG m_ref = 1;

public:
    ExplorerCommand() { InterlockedIncrement(&g_objects); }
    ~ExplorerCommand() { InterlockedDecrement(&g_objects); }

    // IUnknown
    IFACEMETHODIMP QueryInterface(REFIID riid, void** ppv) override {
        if (!ppv) return E_POINTER;
        if (riid == IID_IUnknown || riid == __uuidof(IExplorerCommand)) {
            *ppv = static_cast<IExplorerCommand*>(this);
            AddRef();
            return S_OK;
        }
        *ppv = nullptr;
        return E_NOINTERFACE;
    }
    IFACEMETHODIMP_(ULONG) AddRef() override { return InterlockedIncrement(&m_ref); }
    IFACEMETHODIMP_(ULONG) Release() override {
        LONG r = InterlockedDecrement(&m_ref);
        if (r == 0) delete this;
        return r;
    }

    // IExplorerCommand
    IFACEMETHODIMP GetTitle(IShellItemArray*, LPWSTR* name) override {
        // Tekst w języku wybranym w MIDE – zapisuje go instalator i okno ustawień.
        wchar_t buf[128];
        DWORD cb = sizeof(buf);
        if (RegGetValueW(HKEY_CURRENT_USER, L"Software\\MIDE", L"MenuTitle", RRF_RT_REG_SZ, nullptr, buf, &cb) == ERROR_SUCCESS && buf[0]) {
            return SHStrDupW(buf, name);
        }
        return SHStrDupW(L"Open in MIDE", name);
    }
    IFACEMETHODIMP GetIcon(IShellItemArray*, LPWSTR* icon) override {
        std::wstring s = ExePath() + L",0";
        return SHStrDupW(s.c_str(), icon);
    }
    IFACEMETHODIMP GetToolTip(IShellItemArray*, LPWSTR* tip) override {
        *tip = nullptr;
        return E_NOTIMPL;
    }
    IFACEMETHODIMP GetCanonicalName(GUID* guid) override {
        *guid = CLSID_MIDECommand;
        return S_OK;
    }
    IFACEMETHODIMP GetState(IShellItemArray* items, BOOL /*okToBeSlow*/, EXPCMDSTATE* state) override {
        *state = ECS_ENABLED;
        if (!items) return S_OK;
        // pokazuj tylko dla katalogów z systemu plików (nie np. "Ten komputer")
        DWORD count = 0;
        if (FAILED(items->GetCount(&count)) || count != 1) {
            *state = ECS_HIDDEN;
            return S_OK;
        }
        IShellItem* item = nullptr;
        if (SUCCEEDED(items->GetItemAt(0, &item))) {
            SFGAOF attrs = 0;
            if (FAILED(item->GetAttributes(SFGAO_FILESYSTEM | SFGAO_FOLDER, &attrs)) ||
                (attrs & (SFGAO_FILESYSTEM | SFGAO_FOLDER)) != (SFGAO_FILESYSTEM | SFGAO_FOLDER)) {
                *state = ECS_HIDDEN;
            }
            item->Release();
        }
        return S_OK;
    }
    IFACEMETHODIMP Invoke(IShellItemArray* items, IBindCtx*) override {
        std::wstring path;
        HRESULT hr = FirstPath(items, path);
        if (FAILED(hr)) return hr;
        // "C:\" + cudzysłów zamykający -> "C:\"" byłoby źle sparsowane, więc ucinamy końcowy '\'
        while (path.size() > 3 && path.back() == L'\\') path.pop_back();
        if (path.size() == 3 && path[2] == L'\\') path.pop_back();  // "C:\" -> "C:"
        std::wstring exe = ExePath();
        std::wstring cmd = L"\"" + exe + L"\" \"" + path + L"\"";
        STARTUPINFOW si = {sizeof(si)};
        PROCESS_INFORMATION pi = {};
        if (!CreateProcessW(exe.c_str(), cmd.data(), nullptr, nullptr, FALSE, 0, nullptr, nullptr, &si, &pi)) {
            return HRESULT_FROM_WIN32(GetLastError());
        }
        AllowSetForegroundWindow(pi.dwProcessId);
        CloseHandle(pi.hThread);
        CloseHandle(pi.hProcess);
        return S_OK;
    }
    IFACEMETHODIMP GetFlags(EXPCMDFLAGS* flags) override {
        *flags = ECF_DEFAULT;
        return S_OK;
    }
    IFACEMETHODIMP EnumSubCommands(IEnumExplorerCommand** e) override {
        *e = nullptr;
        return E_NOTIMPL;
    }
};

class ClassFactory final : public IClassFactory {
    LONG m_ref = 1;

public:
    IFACEMETHODIMP QueryInterface(REFIID riid, void** ppv) override {
        if (!ppv) return E_POINTER;
        if (riid == IID_IUnknown || riid == IID_IClassFactory) {
            *ppv = static_cast<IClassFactory*>(this);
            AddRef();
            return S_OK;
        }
        *ppv = nullptr;
        return E_NOINTERFACE;
    }
    IFACEMETHODIMP_(ULONG) AddRef() override { return InterlockedIncrement(&m_ref); }
    IFACEMETHODIMP_(ULONG) Release() override {
        LONG r = InterlockedDecrement(&m_ref);
        if (r == 0) delete this;
        return r;
    }
    IFACEMETHODIMP CreateInstance(IUnknown* outer, REFIID riid, void** ppv) override {
        if (outer) return CLASS_E_NOAGGREGATION;
        auto* cmd = new (std::nothrow) ExplorerCommand();
        if (!cmd) return E_OUTOFMEMORY;
        HRESULT hr = cmd->QueryInterface(riid, ppv);
        cmd->Release();
        return hr;
    }
    IFACEMETHODIMP LockServer(BOOL lock) override {
        if (lock) InterlockedIncrement(&g_locks);
        else InterlockedDecrement(&g_locks);
        return S_OK;
    }
};

extern "C" BOOL WINAPI DllMain(HINSTANCE inst, DWORD reason, LPVOID) {
    if (reason == DLL_PROCESS_ATTACH) {
        g_module = inst;
        DisableThreadLibraryCalls(inst);
    }
    return TRUE;
}

STDAPI DllGetClassObject(REFCLSID clsid, REFIID riid, void** ppv) {
    if (!ppv) return E_POINTER;
    *ppv = nullptr;
    if (clsid != CLSID_MIDECommand) return CLASS_E_CLASSNOTAVAILABLE;
    auto* f = new (std::nothrow) ClassFactory();
    if (!f) return E_OUTOFMEMORY;
    HRESULT hr = f->QueryInterface(riid, ppv);
    f->Release();
    return hr;
}

STDAPI DllCanUnloadNow() {
    return (g_objects == 0 && g_locks == 0) ? S_OK : S_FALSE;
}
