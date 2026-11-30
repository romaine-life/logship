package logship

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Watcher keeps one watch per folder the sources name and tells changes, which holds at
// most one wake, when a file a source covers changes. Windows reports a write when the
// writer closes or flushes, so an app that holds its log open must flush each line.
type Watcher struct {
	changes chan<- struct{}
	mu      sync.Mutex
	folders map[string]*folder // by the folder's path, lower-case
}

// folder is one watched folder and the file names or patterns it wakes for.
type folder struct {
	mu    sync.Mutex
	names []string
}

func NewWatcher(changes chan<- struct{}) *Watcher {
	return &Watcher{changes: changes, folders: map[string]*folder{}}
}

// Add watches the sources beside those already watched: a folder already watched wakes
// for the names it gains from then on. A folder that doesn't exist yet is tried again
// at the next Add, or the next start.
func (w *Watcher) Add(sources []Source) {
	byDir := map[string][]string{}
	var dirs []string
	for _, src := range sources {
		dir, name := filepath.Split(src.Path)
		dir = filepath.Clean(dir)
		if _, ok := byDir[dir]; !ok {
			dirs = append(dirs, dir)
		}
		byDir[dir] = append(byDir[dir], name)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, dir := range dirs {
		if f := w.folders[strings.ToLower(dir)]; f != nil {
			f.add(byDir[dir])
			continue
		}
		h, err := openFolder(dir)
		if err != nil {
			continue
		}
		f := &folder{}
		f.add(byDir[dir])
		w.folders[strings.ToLower(dir)] = f
		go follow(h, f, w.changes)
	}
}

func (f *folder) add(names []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, n := range names {
		if !slices.Contains(f.names, n) {
			f.names = append(f.names, n)
		}
	}
}

func (f *folder) current() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.names)
}

// Watch starts one watch per folder the sources name (a Watcher's first Add).
func Watch(sources []Source, changes chan<- struct{}) error {
	NewWatcher(changes).Add(sources)
	return nil
}

func openFolder(dir string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(p, windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
}

func follow(h windows.Handle, f *folder, changes chan<- struct{}) {
	const mask = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE
	buf := make([]byte, 64*1024)
	for {
		var n uint32
		if err := windows.ReadDirectoryChanges(h, &buf[0], uint32(len(buf)), false, mask, &n, nil, 0); err != nil {
			return
		}
		// No bytes means the buffer overflowed, so something changed and its name is lost.
		if n == 0 || touches(buf, f.current()) {
			select {
			case changes <- struct{}{}:
			default:
			}
		}
	}
}

func touches(buf []byte, names []string) bool {
	for offset := uint32(0); ; {
		e := (*windows.FileNotifyInformation)(unsafe.Pointer(&buf[offset]))
		name := windows.UTF16ToString(unsafe.Slice(&e.FileName, e.FileNameLength/2))
		for _, pattern := range names {
			if ok, err := filepath.Match(pattern, name); err == nil && ok {
				return true
			}
		}
		if e.NextEntryOffset == 0 {
			return false
		}
		offset += e.NextEntryOffset
	}
}
