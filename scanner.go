package main

import (
	"container/heap"
	"context"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Node to jeden katalog w drzewie skanu. Pliki nie są trzymane jako węzły
// (oszczędność pamięci) – zliczamy je w katalogu, a listę plików danego
// katalogu czytamy na żądanie.
type Node struct {
	Name   string
	Parent *Node

	size    atomic.Int64 // suma rozmiarów (logiczny rozmiar plików)
	alloc   atomic.Int64 // suma rozmiarów na dysku
	files   atomic.Int64 // liczba plików w poddrzewie
	dirs    atomic.Int64 // liczba podkatalogów w poddrzewie
	mtime   atomic.Int64 // najnowsza modyfikacja w poddrzewie (unix s)
	ownSize atomic.Int64 // pliki bezpośrednio w tym katalogu
	ownAllc atomic.Int64
	ownCnt  atomic.Int64

	denied atomic.Bool // brak dostępu do katalogu
	done   atomic.Bool // katalog został odczytany

	mu       sync.RWMutex
	children []*Node
}

func (n *Node) Children() []*Node {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.children
}

func (n *Node) Path() string {
	if n.Parent == nil {
		return n.Name
	}
	parts := []string{}
	for p := n; p != nil; p = p.Parent {
		parts = append(parts, p.Name)
	}
	// odwrócenie
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return filepath.Join(parts...)
}

// addUp dodaje wartości do węzła i wszystkich przodków.
func (n *Node) addUp(size, alloc, files, dirs, mtime int64) {
	for p := n; p != nil; p = p.Parent {
		p.size.Add(size)
		p.alloc.Add(alloc)
		p.files.Add(files)
		p.dirs.Add(dirs)
		for {
			cur := p.mtime.Load()
			if mtime <= cur || p.mtime.CompareAndSwap(cur, mtime) {
				break
			}
		}
	}
}

// ---------------------------------------------------------------------------

type FileEntry struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Alloc int64  `json:"alloc"`
	MTime int64  `json:"mtime"`
}

type fileHeap []FileEntry

func (h fileHeap) Len() int           { return len(h) }
func (h fileHeap) Less(i, j int) bool { return h[i].Alloc < h[j].Alloc }
func (h fileHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *fileHeap) Push(x any)        { *h = append(*h, x.(FileEntry)) }
func (h *fileHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

type ExtStat struct {
	Ext   string `json:"ext"`
	Size  int64  `json:"size"`
	Alloc int64  `json:"alloc"`
	Count int64  `json:"count"`
}

const topFilesLimit = 2000

// Scan to jeden przebieg skanowania.
type Scan struct {
	Root    *Node
	Started time.Time

	ctx    context.Context
	cancel context.CancelFunc
	sem    chan struct{}
	wg     sync.WaitGroup

	scannedFiles atomic.Int64
	scannedDirs  atomic.Int64
	scannedBytes atomic.Int64
	errors       atomic.Int64
	finished     atomic.Bool
	finishedAt   atomic.Int64
	current      atomic.Value // string – ostatnio czytany katalog

	topMu     sync.Mutex
	topFiles  fileHeap
	topMinAll atomic.Int64

	extMu sync.Mutex
	exts  map[string]*ExtStat
}

func NewScan(root string) *Scan {
	root = filepath.Clean(root)
	ctx, cancel := context.WithCancel(context.Background())
	workers := runtime.NumCPU() * 2
	if workers < 8 {
		workers = 8
	}
	if workers > 48 {
		workers = 48
	}
	s := &Scan{
		Root:    &Node{Name: root},
		Started: time.Now(),
		ctx:     ctx,
		cancel:  cancel,
		sem:     make(chan struct{}, workers),
		exts:    map[string]*ExtStat{},
	}
	s.current.Store(root)
	return s
}

func (s *Scan) Start() {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.walk(s.Root, s.Root.Name)
	}()
	go func() {
		s.wg.Wait()
		s.finishedAt.Store(time.Now().UnixMilli())
		s.finished.Store(true)
	}()
}

func (s *Scan) Stop() { s.cancel() }

func (s *Scan) Cancelled() bool { return s.ctx.Err() != nil }

// Rescan ponownie skanuje poddrzewo węzła n (np. po usunięciu plików).
// Zwraca kanał zamykany po zakończeniu.
func (s *Scan) Rescan(n *Node) {
	// odejmij stare wartości od przodków
	if n.Parent != nil {
		n.Parent.addUp(-n.size.Load(), -n.alloc.Load(), -n.files.Load(), -n.dirs.Load(), 0)
	}
	fresh := &Node{Name: n.Name, Parent: nil}
	sub := &Scan{
		Root: fresh, Started: time.Now(), ctx: context.Background(), cancel: func() {},
		sem: s.sem, exts: map[string]*ExtStat{},
	}
	sub.current.Store(n.Path())
	sub.walk(fresh, n.Path())
	sub.wg.Wait()
	fresh.Parent = n.Parent
	// podmień węzeł w rodzicu
	if n.Parent != nil {
		p := n.Parent
		p.mu.Lock()
		for i, c := range p.children {
			if c == n {
				p.children[i] = fresh
			}
		}
		p.mu.Unlock()
		p.addUp(fresh.size.Load(), fresh.alloc.Load(), fresh.files.Load(), fresh.dirs.Load(), fresh.mtime.Load())
	} else {
		s.Root = fresh
	}
	// usuń z listy największych plików wpisy spod tego katalogu, które zniknęły
	s.pruneTopFiles(n.Path(), sub.topFiles)
}

// Remove usuwa węzeł z drzewa (po przeniesieniu katalogu do kosza).
func (s *Scan) Remove(n *Node) {
	p := n.Parent
	if p == nil {
		return
	}
	p.mu.Lock()
	kids := make([]*Node, 0, len(p.children))
	for _, c := range p.children {
		if c != n {
			kids = append(kids, c)
		}
	}
	p.children = kids
	p.mu.Unlock()
	p.addUp(-n.size.Load(), -n.alloc.Load(), -n.files.Load(), -n.dirs.Load()-1, 0)
	s.pruneTopFiles(n.Path(), nil)
}

// RemoveFile aktualizuje liczniki po usunięciu pojedynczego pliku.
func (s *Scan) RemoveFile(dir *Node, path string, size, alloc int64) {
	dir.ownSize.Add(-size)
	dir.ownAllc.Add(-alloc)
	dir.ownCnt.Add(-1)
	dir.addUp(-size, -alloc, -1, 0, 0)
	s.topMu.Lock()
	kept := s.topFiles[:0]
	for _, f := range s.topFiles {
		if !strings.EqualFold(f.Path, path) {
			kept = append(kept, f)
		}
	}
	s.topFiles = kept
	heap.Init(&s.topFiles)
	s.topMu.Unlock()
}

func (s *Scan) pruneTopFiles(prefix string, replacement fileHeap) {
	pre := strings.ToLower(strings.TrimRight(prefix, `\`) + `\`)
	s.topMu.Lock()
	kept := s.topFiles[:0]
	for _, f := range s.topFiles {
		if !strings.HasPrefix(strings.ToLower(f.Path), pre) {
			kept = append(kept, f)
		}
	}
	s.topFiles = kept
	for _, f := range replacement {
		s.topFiles = append(s.topFiles, f)
	}
	heap.Init(&s.topFiles)
	for len(s.topFiles) > topFilesLimit {
		heap.Pop(&s.topFiles)
	}
	s.topMu.Unlock()
}

// ---------------------------------------------------------------------------
// Właściwe skanowanie

type dirEntry struct {
	name  string
	isDir bool
	size  int64
	alloc int64
	mtime int64
	attrs uint32
}

func (s *Scan) walk(n *Node, path string) {
	if s.ctx.Err() != nil {
		return
	}
	s.current.Store(path)

	var subdirs []*Node
	var ownSize, ownAlloc, ownCnt, maxM int64
	localExt := map[string]*ExtStat{}
	var bigFiles []FileEntry
	threshold := s.topMinAll.Load()

	err := readDir(path, func(e dirEntry) {
		if e.mtime > maxM {
			maxM = e.mtime
		}
		if e.isDir {
			// nie wchodzimy w dowiązania / junction (unikamy pętli i podwójnego liczenia)
			if e.attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				return
			}
			subdirs = append(subdirs, &Node{Name: e.name, Parent: n})
			return
		}
		ownSize += e.size
		ownAlloc += e.alloc
		ownCnt++
		ext := strings.ToLower(filepath.Ext(e.name))
		if ext == "" || len(ext) > 12 {
			ext = "(brak)"
		}
		st := localExt[ext]
		if st == nil {
			st = &ExtStat{Ext: ext}
			localExt[ext] = st
		}
		st.Size += e.size
		st.Alloc += e.alloc
		st.Count++
		if e.alloc >= threshold && e.alloc > 0 || e.size >= threshold && e.size > 0 {
			bigFiles = append(bigFiles, FileEntry{Path: filepath.Join(path, e.name), Size: e.size, Alloc: e.alloc, MTime: e.mtime})
		}
	})
	if err != nil {
		n.denied.Store(true)
		s.errors.Add(1)
	}

	n.ownSize.Store(ownSize)
	n.ownAllc.Store(ownAlloc)
	n.ownCnt.Store(ownCnt)
	n.mu.Lock()
	n.children = subdirs
	n.mu.Unlock()
	n.addUp(ownSize, ownAlloc, ownCnt, int64(len(subdirs)), maxM)
	n.done.Store(true)

	s.scannedFiles.Add(ownCnt)
	s.scannedDirs.Add(1)
	s.scannedBytes.Add(ownSize)

	if len(localExt) > 0 {
		s.extMu.Lock()
		for k, v := range localExt {
			g := s.exts[k]
			if g == nil {
				g = &ExtStat{Ext: k}
				s.exts[k] = g
			}
			g.Size += v.Size
			g.Alloc += v.Alloc
			g.Count += v.Count
		}
		s.extMu.Unlock()
	}
	if len(bigFiles) > 0 {
		s.topMu.Lock()
		for _, f := range bigFiles {
			if len(s.topFiles) < topFilesLimit {
				heap.Push(&s.topFiles, f)
			} else if f.Alloc > s.topFiles[0].Alloc {
				s.topFiles[0] = f
				heap.Fix(&s.topFiles, 0)
			}
		}
		if len(s.topFiles) >= topFilesLimit {
			s.topMinAll.Store(s.topFiles[0].Alloc)
		}
		s.topMu.Unlock()
	}

	for _, c := range subdirs {
		if s.ctx.Err() != nil {
			return
		}
		childPath := filepath.Join(path, c.Name)
		select {
		case s.sem <- struct{}{}:
			s.wg.Add(1)
			go func(c *Node, p string) {
				defer func() { <-s.sem; s.wg.Done() }()
				s.walk(c, p)
			}(c, childPath)
		default:
			s.walk(c, childPath)
		}
	}
}

// ---------------------------------------------------------------------------
// Szybkie czytanie katalogu: GetFileInformationByHandleEx(FileFullDirectoryInfo)
// zwraca w jednym wywołaniu nazwy, rozmiary, rozmiar na dysku i daty.

const fileFullDirectoryInfo = 14 // FILE_INFO_BY_HANDLE_CLASS::FileFullDirectoryInfo

var bufPool = sync.Pool{New: func() any { b := make([]byte, 64*1024); return &b }}

func longPath(p string) string {
	if strings.HasPrefix(p, `\\?\`) {
		return p
	}
	if strings.HasPrefix(p, `\\`) {
		return `\\?\UNC\` + p[2:]
	}
	return `\\?\` + p
}

func filetimeToUnix(ft int64) int64 {
	if ft <= 0 {
		return 0
	}
	return (ft - 116444736000000000) / 10000000
}

func readDir(path string, fn func(dirEntry)) error {
	p, err := windows.UTF16PtrFromString(longPath(path))
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)

	bp := bufPool.Get().(*[]byte)
	defer bufPool.Put(bp)
	buf := *bp

	for {
		err := windows.GetFileInformationByHandleEx(h, fileFullDirectoryInfo, &buf[0], uint32(len(buf)))
		if err != nil {
			if err == windows.ERROR_NO_MORE_FILES {
				return nil
			}
			return err
		}
		off := 0
		for {
			// FILE_FULL_DIR_INFO
			base := unsafe.Pointer(&buf[off])
			next := *(*uint32)(base)
			mtime := *(*int64)(unsafe.Add(base, 24))
			eof := *(*int64)(unsafe.Add(base, 40))
			alloc := *(*int64)(unsafe.Add(base, 48))
			attrs := *(*uint32)(unsafe.Add(base, 56))
			nameLen := *(*uint32)(unsafe.Add(base, 60))
			nameU16 := unsafe.Slice((*uint16)(unsafe.Add(base, 68)), nameLen/2)
			name := string(utf16.Decode(nameU16))
			if name != "." && name != ".." {
				fn(dirEntry{
					name:  name,
					isDir: attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0,
					size:  eof,
					alloc: alloc,
					mtime: filetimeToUnix(mtime),
					attrs: attrs,
				})
			}
			if next == 0 {
				break
			}
			off += int(next)
		}
	}
}

// ---------------------------------------------------------------------------
// Pomocnicze zapytania do drzewa

func (s *Scan) Find(path string) *Node {
	path = filepath.Clean(path)
	rootPath := s.Root.Name
	if strings.EqualFold(path, rootPath) {
		return s.Root
	}
	pre := strings.TrimRight(rootPath, `\`) + `\`
	if !strings.HasPrefix(strings.ToLower(path), strings.ToLower(pre)) {
		return nil
	}
	rest := path[len(pre):]
	n := s.Root
	for _, part := range strings.Split(rest, `\`) {
		if part == "" {
			continue
		}
		var next *Node
		for _, c := range n.Children() {
			if strings.EqualFold(c.Name, part) {
				next = c
				break
			}
		}
		if next == nil {
			return nil
		}
		n = next
	}
	return n
}

// eachNode odwiedza poddrzewo (bez korzenia, jeśli skipRoot).
func eachNode(n *Node, skipRoot bool, fn func(*Node, int) bool) {
	var rec func(*Node, int)
	rec = func(x *Node, depth int) {
		if !(skipRoot && x == n) {
			if !fn(x, depth) {
				return
			}
		}
		for _, c := range x.Children() {
			rec(c, depth+1)
		}
	}
	rec(n, 0)
}

func (s *Scan) TopFilesUnder(prefix string, limit int) []FileEntry {
	pre := strings.ToLower(strings.TrimRight(prefix, `\`) + `\`)
	s.topMu.Lock()
	out := make([]FileEntry, 0, len(s.topFiles))
	for _, f := range s.topFiles {
		if strings.HasPrefix(strings.ToLower(f.Path), pre) {
			out = append(out, f)
		}
	}
	s.topMu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Alloc > out[j].Alloc })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *Scan) Exts() []ExtStat {
	s.extMu.Lock()
	out := make([]ExtStat, 0, len(s.exts))
	for _, v := range s.exts {
		out = append(out, *v)
	}
	s.extMu.Unlock()
	return out
}
