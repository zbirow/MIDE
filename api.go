package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"

	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ncruces/zenity"
)

type App struct {
	mu    sync.Mutex
	scan  *Scan
	token string
	hwnd  uintptr
	busy  sync.Mutex // operacje modyfikujące drzewo (kosz, ponowny skan)
	prefs *prefStore
}

func newApp() *App {
	b := make([]byte, 16)
	rand.Read(b)
	return &App{token: hex.EncodeToString(b), prefs: appPrefs()}
}

func (a *App) current() *Scan {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.scan
}

func (a *App) startScan(path string) error {
	path = normalizeDirArg(path)
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return errors.New(tr("err.cantOpen", "path", abs))
	}
	if !st.IsDir() {
		return errors.New(tr("err.notDir", "path", abs))
	}
	a.mu.Lock()
	if a.scan != nil {
		a.scan.Stop()
	}
	s := NewScan(abs)
	a.scan = s
	a.mu.Unlock()
	s.Start()
	return nil
}

// ---------------------------------------------------------------------------
// HTTP

func (a *App) listen() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr := ln.Addr().String()
	mux := http.NewServeMux()
	ui := uiRoot() // wbudowane albo z dysku (MIDE_UI_DIR – tryb deweloperski)
	files := http.FileServer(http.FS(ui))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr { // ochrona przed DNS rebinding
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/" {
			a.serveIndex(w, r, ui)
			return
		}
		files.ServeHTTP(w, r)
	})

	api := map[string]func(*http.Request) (any, error){
		"state":       a.apiState,
		"scan":        a.apiScan,
		"stop":        a.apiStop,
		"list":        a.apiList,
		"biggest":     a.apiBiggest,
		"hotpath":     a.apiHotPath,
		"topfiles":    a.apiTopFiles,
		"exts":        a.apiExts,
		"cleanup":     a.apiCleanup,
		"drives":      a.apiDrives,
		"pick":        a.apiPick,
		"reveal":      a.apiReveal,
		"open":        a.apiOpen,
		"trash":       a.apiTrash,
		"rescan":      a.apiRescan,
		"tree":        a.apiTree,
		"integration": a.apiIntegration,
		"integrate":   a.apiIntegrate,
		"prefs":       a.apiPrefs,
	}
	for name, fn := range api {
		fn := fn
		mux.HandleFunc("/api/"+name, func(w http.ResponseWriter, r *http.Request) {
			// ochrona: tylko nasz host i nasz token
			if r.Host != addr || r.Header.Get("X-Token") != a.token {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			res, err := fn(r)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			json.NewEncoder(w).Encode(res)
		})
	}
	go http.Serve(ln, mux)
	return addr, nil
}

func body[T any](r *http.Request) (T, error) {
	var v T
	err := json.NewDecoder(r.Body).Decode(&v)
	return v, err
}

// ---------------------------------------------------------------------------

type nodeJSON struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Alloc    int64  `json:"alloc"`
	Files    int64  `json:"files"`
	Dirs     int64  `json:"dirs"`
	MTime    int64  `json:"mtime"`
	Denied   bool   `json:"denied,omitempty"`
	Done     bool   `json:"done"`
	OwnSize  int64  `json:"ownSize"`
	OwnAlloc int64  `json:"ownAlloc"`
	OwnCount int64  `json:"ownCount"`
	Kind     string `json:"kind"`
	Depth    int    `json:"depth,omitempty"`
	Category string `json:"category,omitempty"`
	Share    float64 `json:"share,omitempty"`
}

func toJSON(n *Node, path string) nodeJSON {
	if path == "" {
		path = n.Path()
	}
	return nodeJSON{
		Name: n.Name, Path: path,
		Size: n.size.Load(), Alloc: n.alloc.Load(),
		Files: n.files.Load(), Dirs: n.dirs.Load(), MTime: n.mtime.Load(),
		Denied: n.denied.Load(), Done: n.done.Load(),
		OwnSize: n.ownSize.Load(), OwnAlloc: n.ownAllc.Load(), OwnCount: n.ownCnt.Load(),
		Kind: "dir",
	}
}

func metricVal(r *http.Request) func(*Node) int64 {
	if r.URL.Query().Get("metric") == "size" {
		return func(n *Node) int64 { return n.size.Load() }
	}
	return func(n *Node) int64 { return n.alloc.Load() }
}

func (a *App) needScan() (*Scan, error) {
	s := a.current()
	if s == nil {
		return nil, errors.New(tr("err.noScan"))
	}
	return s, nil
}

func (a *App) nodeFor(r *http.Request) (*Scan, *Node, error) {
	s, err := a.needScan()
	if err != nil {
		return nil, nil, err
	}
	p := r.URL.Query().Get("path")
	if p == "" {
		return s, s.Root, nil
	}
	n := s.Find(p)
	if n == nil {
		return nil, nil, errors.New(tr("err.notInScan", "path", p))
	}
	return s, n, nil
}

func (a *App) apiState(r *http.Request) (any, error) {
	s := a.current()
	if s == nil {
		return map[string]any{"hasScan": false}, nil
	}
	elapsed := time.Since(s.Started).Milliseconds()
	if s.finished.Load() {
		elapsed = s.finishedAt.Load() - s.Started.UnixMilli()
	}
	vol := filepath.VolumeName(s.Root.Name) + `\`
	total, free := diskSpace(vol)
	cur, _ := s.current.Load().(string)
	return map[string]any{
		"hasScan":   true,
		"root":      s.Root.Name,
		"finished":  s.finished.Load(),
		"cancelled": s.Cancelled(),
		"files":     s.scannedFiles.Load(),
		"dirs":      s.scannedDirs.Load(),
		"bytes":     s.Root.size.Load(),
		"alloc":     s.Root.alloc.Load(),
		"errors":    s.errors.Load(),
		"elapsedMs": elapsed,
		"currentDir": cur,
		"volume":    vol,
		"volTotal":  total,
		"volFree":   free,
	}, nil
}

func (a *App) apiScan(r *http.Request) (any, error) {
	b, err := body[struct{ Path string }](r)
	if err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, a.startScan(b.Path)
}

func (a *App) apiStop(r *http.Request) (any, error) {
	if s := a.current(); s != nil {
		s.Stop()
	}
	return map[string]bool{"ok": true}, nil
}

type fileJSON struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Alloc int64  `json:"alloc"`
	MTime int64  `json:"mtime"`
	Kind  string `json:"kind"`
}

func (a *App) apiList(r *http.Request) (any, error) {
	_, n, err := a.nodeFor(r)
	if err != nil {
		return nil, err
	}
	path := n.Path()
	kids := n.Children()
	children := make([]nodeJSON, 0, len(kids))
	for _, c := range kids {
		children = append(children, toJSON(c, filepath.Join(path, c.Name)))
	}
	sort.Slice(children, func(i, j int) bool { return children[i].Alloc > children[j].Alloc })

	// pliki bezpośrednio w katalogu – czytane na żywo
	var files []fileJSON
	var restCount, restSize, restAlloc int64
	if r.URL.Query().Get("files") != "0" {
		readDir(path, func(e dirEntry) {
			if e.isDir {
				return
			}
			files = append(files, fileJSON{Name: e.name, Path: filepath.Join(path, e.name), Size: e.size, Alloc: e.alloc, MTime: e.mtime, Kind: "file"})
		})
		sort.Slice(files, func(i, j int) bool { return files[i].Alloc > files[j].Alloc })
		const maxFiles = 400
		if len(files) > maxFiles {
			for _, f := range files[maxFiles:] {
				restCount++
				restSize += f.Size
				restAlloc += f.Alloc
			}
			files = files[:maxFiles]
		}
	}
	var parent string
	if n.Parent != nil {
		parent = n.Parent.Path()
	}
	return map[string]any{
		"node":      toJSON(n, path),
		"parent":    parent,
		"children":  children,
		"files":     files,
		"restCount": restCount,
		"restSize":  restSize,
		"restAlloc": restAlloc,
	}, nil
}

// Drzewo do mapy (treemap): 2 poziomy, z ograniczoną liczbą dzieci.
type treeJSON struct {
	Name      string     `json:"name"`
	Path      string     `json:"path"`
	Size      int64      `json:"size"`
	Alloc     int64      `json:"alloc"`
	OwnSize   int64      `json:"ownSize"`
	OwnAlloc  int64      `json:"ownAlloc"`
	OwnCount  int64      `json:"ownCount"`
	RestSize  int64      `json:"restSize,omitempty"`
	RestAlloc int64      `json:"restAlloc,omitempty"`
	RestCount int        `json:"restCount,omitempty"`
	Children  []treeJSON `json:"children,omitempty"`
}

func buildTree(n *Node, path string, depth int, metricAlloc bool) treeJSON {
	t := treeJSON{
		Name: n.Name, Path: path,
		Size: n.size.Load(), Alloc: n.alloc.Load(),
		OwnSize: n.ownSize.Load(), OwnAlloc: n.ownAllc.Load(), OwnCount: n.ownCnt.Load(),
	}
	if depth <= 0 {
		return t
	}
	kids := append([]*Node(nil), n.Children()...)
	val := func(x *Node) int64 {
		if metricAlloc {
			return x.alloc.Load()
		}
		return x.size.Load()
	}
	sort.Slice(kids, func(i, j int) bool { return val(kids[i]) > val(kids[j]) })
	limit := 120
	if depth == 1 {
		limit = 40
	}
	for i, c := range kids {
		if i >= limit {
			t.RestSize += c.size.Load()
			t.RestAlloc += c.alloc.Load()
			t.RestCount++
			continue
		}
		if val(c) == 0 {
			continue
		}
		t.Children = append(t.Children, buildTree(c, filepath.Join(path, c.Name), depth-1, metricAlloc))
	}
	return t
}

func (a *App) apiTree(r *http.Request) (any, error) {
	_, n, err := a.nodeFor(r)
	if err != nil {
		return nil, err
	}
	return buildTree(n, n.Path(), 2, r.URL.Query().Get("metric") != "size"), nil
}

// Największe foldery w poddrzewie – pomijamy "przelotowe" foldery, w których
// jeden podfolder zawiera >= 75% zawartości (wtedy lepiej pokazać ten podfolder).
func (a *App) apiBiggest(r *http.Request) (any, error) {
	_, base, err := a.nodeFor(r)
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	olderDays, _ := strconv.Atoi(q.Get("older"))
	maxDepth, _ := strconv.Atoi(q.Get("depth"))
	cutoff := int64(0)
	if olderDays > 0 {
		cutoff = time.Now().Add(-time.Duration(olderDays) * 24 * time.Hour).Unix()
	}
	basePath := base.Path()
	val := metricVal(r)
	total := val(base)

	type cand struct {
		n     *Node
		alloc int64
		depth int
	}
	var cands []cand
	eachNode(base, true, func(n *Node, depth int) bool {
		if maxDepth > 0 && depth > maxDepth {
			return false
		}
		al := val(n)
		if al == 0 {
			return false
		}
		if cutoff > 0 && n.mtime.Load() > cutoff {
			// coś w środku jest świeże – ale może jakiś podfolder jest stary
			return true
		}
		var maxChild int64
		for _, c := range n.Children() {
			if v := val(c); v > maxChild {
				maxChild = v
			}
		}
		if float64(maxChild) < 0.75*float64(al) {
			cands = append(cands, cand{n, al, depth})
		}
		return true
	})
	sort.Slice(cands, func(i, j int) bool { return cands[i].alloc > cands[j].alloc })
	if len(cands) > limit {
		cands = cands[:limit]
	}
	out := make([]nodeJSON, 0, len(cands))
	for _, c := range cands {
		j := toJSON(c.n, "")
		j.Depth = c.depth
		if total > 0 {
			j.Share = float64(c.alloc) / float64(total)
		}
		out = append(out, j)
	}
	return map[string]any{"base": basePath, "items": out, "totalSize": base.size.Load(), "totalAlloc": base.alloc.Load()}, nil
}

// Ścieżka "winowajcy": idziemy w największy podfolder, dopóki ma >= 50% rodzica.
func (a *App) apiHotPath(r *http.Request) (any, error) {
	_, n, err := a.nodeFor(r)
	if err != nil {
		return nil, err
	}
	val := metricVal(r)
	chain := []nodeJSON{toJSON(n, "")}
	cur := n
	for i := 0; i < 64; i++ {
		var best *Node
		var bestV int64
		for _, c := range cur.Children() {
			if v := val(c); v > bestV {
				best, bestV = c, v
			}
		}
		if best == nil || float64(bestV) < 0.5*float64(val(cur)) {
			break
		}
		j := toJSON(best, "")
		if val(cur) > 0 {
			j.Share = float64(bestV) / float64(val(cur))
		}
		chain = append(chain, j)
		cur = best
	}
	return map[string]any{"chain": chain}, nil
}

func (a *App) apiTopFiles(r *http.Request) (any, error) {
	s, n, err := a.nodeFor(r)
	if err != nil {
		return nil, err
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > topFilesLimit {
		limit = 200
	}
	return map[string]any{"items": s.TopFilesUnder(n.Path(), limit), "totalSize": n.size.Load(), "totalAlloc": n.alloc.Load()}, nil
}

func (a *App) apiExts(r *http.Request) (any, error) {
	s, err := a.needScan()
	if err != nil {
		return nil, err
	}
	items := s.Exts()
	sort.Slice(items, func(i, j int) bool { return items[i].Alloc > items[j].Alloc })
	if len(items) > 300 {
		items = items[:300]
	}
	return map[string]any{"root": s.Root.Name, "items": items}, nil
}

// Kandydaci do sprzątania – znane foldery z cache / plikami tymczasowymi.
var cleanupRules = []struct {
	match    func(name, lowerPath string) bool
	category string
}{
	{func(n, _ string) bool { return n == "node_modules" }, "cat.nodeModules"},
	{func(n, _ string) bool { return n == "__pycache__" || n == ".pytest_cache" || n == ".mypy_cache" || n == ".ruff_cache" }, "cat.pyCache"},
	{func(n, p string) bool { return n == "temp" || n == "tmp" }, "cat.temp"},
	{func(n, _ string) bool { return n == "$recycle.bin" }, "cat.recycle"},
	{func(n, p string) bool { return n == "go-build" }, "cat.goBuild"},
	{func(n, p string) bool { return n == "mod" && strings.HasSuffix(p, `\go\pkg\mod`) }, "cat.goMod"},
	{func(n, p string) bool { return n == "npm-cache" || (n == "cache" && strings.HasSuffix(p, `\yarn\cache`)) || n == ".pnpm-store" }, "cat.npm"},
	{func(n, p string) bool { return n == "packages" && strings.HasSuffix(p, `\.nuget\packages`) }, "cat.nuget"},
	{func(n, p string) bool { return n == "caches" && strings.HasSuffix(p, `\.gradle\caches`) }, "cat.gradle"},
	{func(n, p string) bool { return n == "repository" && strings.HasSuffix(p, `\.m2\repository`) }, "cat.maven"},
	{func(n, p string) bool { return n == "cache" && strings.HasSuffix(p, `\pip\cache`) }, "cat.pip"},
	{func(n, _ string) bool { return n == "crashdumps" || n == "crashpad" || n == "minidump" }, "cat.dumps"},
	{func(n, _ string) bool { return n == "cache" || n == "code cache" || n == "gpucache" || n == "cachestorage" || n == "shadercache" || n == "dxcache" || n == "inetcache" }, "cat.appCache"},
	{func(n, p string) bool { return n == "download" && strings.HasSuffix(p, `\softwaredistribution\download`) }, "cat.winUpdate"},
	{func(n, p string) bool { return n == "downloads" && strings.Count(p, `\`) == 3 && strings.Contains(p, `\users\`) }, "cat.downloads"},
	{func(n, _ string) bool { return n == ".venv" || n == "venv" }, "cat.venv"},
	{func(n, _ string) bool { return n == ".next" || n == ".nuxt" || n == ".turbo" || n == ".parcel-cache" }, "cat.jsBuild"},
}

func (a *App) apiCleanup(r *http.Request) (any, error) {
	_, base, err := a.nodeFor(r)
	if err != nil {
		return nil, err
	}
	var out []nodeJSON
	var rec func(n *Node, path string)
	rec = func(n *Node, path string) {
		for _, c := range n.Children() {
			cp := filepath.Join(path, c.Name)
			name := strings.ToLower(c.Name)
			lp := strings.ToLower(cp)
			matched := ""
			for _, rule := range cleanupRules {
				if rule.match(name, lp) {
					matched = tr(rule.category)
					break
				}
			}
			if matched != "" {
				if c.alloc.Load() > 0 || c.size.Load() > 0 {
					j := toJSON(c, cp)
					j.Category = matched
					out = append(out, j)
				}
				continue // nie schodzimy głębiej
			}
			rec(c, cp)
		}
	}
	rec(base, base.Path())
	sort.Slice(out, func(i, j int) bool { return out[i].Alloc > out[j].Alloc })
	cats := map[string]int64{}
	for _, o := range out {
		cats[o.Category] += o.Alloc
	}
	if len(out) > 300 {
		out = out[:300]
	}
	return map[string]any{"items": out, "categories": cats}, nil
}

func (a *App) apiDrives(r *http.Request) (any, error) {
	return map[string]any{"drives": listDrives()}, nil
}

func (a *App) apiPick(r *http.Request) (any, error) {
	opts := []zenity.Option{zenity.Directory(), zenity.Title(tr("pick.title"))}
	if a.hwnd != 0 {
		opts = append(opts, zenity.Attach(a.hwnd))
	}
	if s := a.current(); s != nil {
		opts = append(opts, zenity.Filename(s.Root.Name))
	}
	p, err := zenity.SelectFile(opts...)
	if err == zenity.ErrCanceled {
		return map[string]string{"path": ""}, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]string{"path": p}, nil
}

func (a *App) apiReveal(r *http.Request) (any, error) {
	b, err := body[struct {
		Path   string
		Select bool
	}](r)
	if err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, showInExplorer(b.Path, b.Select)
}

func (a *App) apiOpen(r *http.Request) (any, error) {
	b, err := body[struct{ Path string }](r)
	if err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, openWithShell(b.Path)
}

func (a *App) apiTrash(r *http.Request) (any, error) {
	b, err := body[struct {
		Path  string
		IsDir bool
	}](r)
	if err != nil {
		return nil, err
	}
	s, err := a.needScan()
	if err != nil {
		return nil, err
	}
	if !s.finished.Load() {
		return nil, errors.New(tr("err.waitScan"))
	}
	a.busy.Lock()
	defer a.busy.Unlock()

	path := filepath.Clean(b.Path)
	if strings.EqualFold(path, s.Root.Name) {
		return nil, errors.New(tr("err.rootDelete"))
	}
	var dirNode, fileParent *Node
	var fSize, fAlloc int64
	if b.IsDir {
		dirNode = s.Find(path)
		if dirNode == nil {
			return nil, errors.New(tr("err.notFound"))
		}
	} else {
		fileParent = s.Find(filepath.Dir(path))
		if fileParent == nil {
			return nil, errors.New(tr("err.parentNotFound"))
		}
		readDir(filepath.Dir(path), func(e dirEntry) {
			if !e.isDir && strings.EqualFold(e.name, filepath.Base(path)) {
				fSize, fAlloc = e.size, e.alloc
			}
		})
	}
	if err := moveToRecycleBin(a.hwnd, path); err != nil {
		return nil, err
	}
	// sprawdź czy faktycznie zniknęło
	if _, err := os.Lstat(path); err == nil {
		// np. użytkownik anulował albo część plików była zablokowana
		if dirNode != nil {
			s.Rescan(dirNode)
		}
		return nil, errors.New(tr("err.stillExists"))
	}
	if dirNode != nil {
		s.Remove(dirNode)
	} else {
		s.RemoveFile(fileParent, path, fSize, fAlloc)
	}
	return map[string]bool{"ok": true}, nil
}

func (a *App) apiRescan(r *http.Request) (any, error) {
	b, err := body[struct{ Path string }](r)
	if err != nil {
		return nil, err
	}
	s, err := a.needScan()
	if err != nil {
		return nil, err
	}
	if !s.finished.Load() {
		return nil, errors.New(tr("err.waitScan"))
	}
	n := s.Find(b.Path)
	if n == nil {
		return nil, errors.New(tr("err.notFound"))
	}
	if n == s.Root {
		return map[string]bool{"ok": true}, a.startScan(s.Root.Name)
	}
	a.busy.Lock()
	defer a.busy.Unlock()
	s.Rescan(n)
	return map[string]bool{"ok": true}, nil
}
