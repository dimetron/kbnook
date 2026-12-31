package cli

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/dimetron/kbnook/internal/filelock"
	"github.com/dimetron/kbnook/internal/notebook"
)

// manifestName is the file in a report's directory that lists the pages the
// report wrote, so the next one knows which files it may replace or remove.
// No page can have this name: a note ID has no segment that starts with a dot.
const manifestName = ".kbnook-report.json"

// lockName is the file a report locks while it works on the directory. It is
// empty and stays there: removing it would let two reports lock two files.
const lockName = ".kbnook-report.lock"

// A page is written under a temporary name, with rand.Text between these two,
// and then renamed.
const (
	tmpPrefix = ".kbnook-report-"
	tmpSuffix = ".tmp"
)

// manifest is the content of the manifest file.
type manifest struct {
	Notebook string   `json:"notebook"`
	Pages    []string `json:"pages"`          // paths relative to the directory, slash-separated
	Dirs     []string `json:"dirs,omitempty"` // the directories a report made for them
	// Pending is what a report was about to write or remove, by path, as SHA-256
	// sums. It is there while the report runs and after one that did not finish:
	// a file with that content is a page of a report, and any other is not.
	Pending map[string]string `json:"pending,omitempty"`
	// Temporary is the name under which that report writes each page before
	// renaming it, so the next one can remove what it left there.
	Temporary string `json:"temporary,omitempty"`
}

// openReport opens the directory of a report, creating it if needed, and waits
// for its lock, so that two reports to one directory take turns. The function
// it returns releases both.
func openReport(ctx context.Context, dir string) (*os.Root, func(), error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, fmt.Errorf("creating the report directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("opening the report directory: %w", err)
	}
	unlock, err := lockReport(ctx, root)
	if err != nil {
		root.Close()
		return nil, nil, err
	}
	return root, func() { unlock(); root.Close() }, nil
}

// write puts the rendered files into root, whose lock the caller holds, and
// removes the pages an earlier report of the same notebook wrote that are not
// part of this one. A file no report wrote is never touched: when a page would
// replace one, write fails before it changes anything. It follows no symbolic
// link below root.
func (s *reportSite) write(ctx context.Context, root *os.Root) error {
	old, err := readManifest(root)
	if err != nil {
		return err
	}
	nb := string(s.Notebook.ID)
	if old.Notebook != "" && old.Notebook != nb {
		return fmt.Errorf("%s holds the report of notebook %q; write this one to another directory", root.Name(), old.Notebook)
	}
	isOld := setOf(old.Pages)
	for name, sum := range old.Pending {
		if isOld[name] {
			continue
		}
		if isFile, err := isRealFile(root, name); err != nil {
			return fmt.Errorf("checking a page of the report that did not finish: %w", err)
		} else if !isFile {
			continue
		}
		data, err := root.ReadFile(filepath.FromSlash(name))
		if err != nil {
			return fmt.Errorf("reading a page of the report that did not finish: %w", err)
		}
		if sumOf(data) == sum {
			old.Pages = append(old.Pages, name)
		}
	}
	pages := slices.Sorted(maps.Keys(s.Files))
	if err := checkPages(root, old, pages); err != nil {
		return err
	}

	// The last moment to stop with nothing changed.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := removeTemporary(root, old.Temporary); err != nil {
		return err
	}
	// Until the end the manifest lists the pages that stay and, as pending, those
	// that come and go, so a report that is interrupted can be written again.
	m := manifest{Notebook: nb, Dirs: old.Dirs, Pending: make(map[string]string, len(pages)), Temporary: newTemporary()}
	for _, name := range pages {
		m.Pending[name] = sumOf(s.Files[name])
	}
	var gone []string
	for _, name := range old.Pages {
		if _, stays := s.Files[name]; stays {
			m.Pages = append(m.Pages, name)
			continue
		}
		if isFile, err := isRealFile(root, name); err != nil {
			return fmt.Errorf("checking the page of a note that is gone: %w", err)
		} else if !isFile {
			continue // removed or replaced by hand
		}
		data, err := root.ReadFile(filepath.FromSlash(name))
		if err != nil {
			return fmt.Errorf("reading the page of a note that is gone: %w", err)
		}
		m.Pending[name] = sumOf(data)
		gone = append(gone, name)
	}
	if err := writeManifest(root, m); err != nil {
		return err
	}
	for _, name := range gone {
		if err := root.Remove(filepath.FromSlash(name)); err != nil && !missing(err) {
			return fmt.Errorf("removing the page of a note that is gone: %w", err)
		}
	}
	// The manifest names the directories that were made, also when one could not
	// be: a directory that no report made is someone else's, and stays when the
	// pages in it go.
	var dirsErr error
	m.Dirs, dirsErr = changeDirs(root, old.Dirs, pages)
	if err := errors.Join(dirsErr, writeManifest(root, m)); err != nil {
		return err
	}
	ours := setOf(old.Pages)
	for _, name := range pages {
		if err := ctx.Err(); err != nil {
			return err
		}
		put := createFile // another program may have made the file since the check
		if ours[name] {
			put = replaceFile
		}
		if err := put(root, m.Temporary, name, s.Files[name]); err != nil {
			return err
		}
	}
	return writeManifest(root, manifest{Notebook: nb, Pages: pages, Dirs: m.Dirs})
}

// changeDirs removes those of the directories old reports made that are empty,
// and makes the ones the pages need. It returns the directories in root that
// were made by a report, also when it fails.
func changeDirs(root *os.Root, old, pages []string) ([]string, error) {
	made := make(map[string]bool)
	for _, dir := range slices.Backward(slices.Sorted(slices.Values(old))) { // the inner ones first
		ok, err := isRealDir(root, dir)
		if err == nil && !ok {
			continue // removed or replaced by hand
		}
		// One that holds something is not removed, and is still the report's.
		if err != nil || root.Remove(filepath.FromSlash(dir)) != nil {
			made[dir] = true
		}
	}
	var err error
	for _, name := range pages {
		for i, c := range name {
			if c != '/' || err != nil {
				continue
			}
			mkErr := root.Mkdir(filepath.FromSlash(name[:i]), 0o755)
			if mkErr == nil {
				made[name[:i]] = true
			} else if !errors.Is(mkErr, fs.ErrExist) {
				err = fmt.Errorf("making the directory of a page: %w", mkErr)
			}
		}
	}
	return slices.Sorted(maps.Keys(made)), err
}

// lockReport waits for the lock of the report in root, or for ctx, and returns
// the function that releases it.
func lockReport(ctx context.Context, root *os.Root) (func(), error) {
	if err := checkRegular(root, lockName); err != nil {
		return nil, err
	}
	f, err := root.OpenFile(lockName, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("opening the report's lock file: %w", err)
	}
	locked := make(chan error, 1)
	go func() { locked <- filelock.Lock(f) }()
	select {
	case err := <-locked:
		if err != nil {
			return nil, errors.Join(fmt.Errorf("locking the report directory: %w", err), f.Close())
		}
		return func() { f.Close() }, nil // closing releases the lock
	case <-ctx.Done():
		// The system call cannot be interrupted: it ends when the other report
		// does, or with this process.
		go func() {
			<-locked
			f.Close()
		}()
		return nil, ctx.Err()
	}
}

// checkRegular returns an error when name exists and is not a regular file: a
// symbolic link could lead to a file that is not the report's.
func checkRegular(root *os.Root, name string) error {
	info, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("checking %s: %w", filepath.Join(root.Name(), name), err)
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file; write the report to another directory", filepath.Join(root.Name(), name))
	}
	return nil
}

// readManifest returns the manifest of the report in root, or an empty one
// when there is none.
func readManifest(root *os.Root) (manifest, error) {
	if err := checkRegular(root, manifestName); err != nil {
		return manifest{}, err
	}
	data, err := root.ReadFile(manifestName)
	if errors.Is(err, fs.ErrNotExist) {
		return manifest{}, nil
	}
	if err != nil {
		return manifest{}, fmt.Errorf("reading the list of pages: %w", err)
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil || m.Notebook == "" {
		return manifest{}, fmt.Errorf("%s is not a list of pages a report wrote; write the report to another directory", filepath.Join(root.Name(), manifestName))
	}
	for _, name := range slices.AppendSeq(slices.Clone(m.Pages), maps.Keys(m.Pending)) {
		if !isPagePath(name) {
			return manifest{}, fmt.Errorf("%s lists %q, which no report writes; write the report to another directory", filepath.Join(root.Name(), manifestName), name)
		}
	}
	if m.Temporary != "" && !isTemporary(m.Temporary) {
		return manifest{}, fmt.Errorf("%s lists the temporary file %q, which no report writes; write the report to another directory", filepath.Join(root.Name(), manifestName), m.Temporary)
	}
	for _, dir := range m.Dirs {
		if !isPagePath(dir + "/a.html") {
			return manifest{}, fmt.Errorf("%s lists the directory %q, which no report makes; write the report to another directory", filepath.Join(root.Name(), manifestName), dir)
		}
	}
	return m, nil
}

// isPagePath reports whether a report can have a page at name: the index, or
// the page of a note.
func isPagePath(name string) bool {
	id, err := notebook.ParseNoteID(strings.TrimSuffix(name, ".html"))
	return name == href(indexPage) || err == nil && !id.Reserved() && href(id) == name
}

func sumOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeManifest(root *os.Root, m manifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("listing the pages: %w", err)
	}
	return replaceFile(root, newTemporary(), manifestName, append(data, '\n'))
}

// checkPages reports why the pages cannot be written, or those of the old
// report not removed, without touching a file that no report wrote.
func checkPages(root *os.Root, old manifest, pages []string) error {
	show := func(name string) string { return filepath.Join(root.Name(), filepath.FromSlash(name)) }
	isOld, isOldDir, isPage := setOf(old.Pages), setOf(old.Dirs), setOf(pages)
	for _, name := range pages {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if isPage[dir] {
				return fmt.Errorf("%s cannot be written: %s is a page too; rename one of the two notes", show(name), show(dir))
			}
		}
	}
	for _, name := range slices.Concat(old.Pages, pages) {
		wanted := isPage[name]
		// Every directory on the way, from the top, must be a real one. A link
		// may lead to a directory where a file of the same name is not a page.
		for i, c := range name {
			if c != '/' {
				continue
			}
			dir := name[:i]
			info, err := root.Lstat(filepath.FromSlash(dir))
			if errors.Is(err, fs.ErrNotExist) {
				break // it and what is below it will be made
			}
			if err != nil {
				return fmt.Errorf("checking %s: %w", show(dir), err)
			}
			if info.IsDir() {
				continue
			}
			if isOld[dir] && !isPage[dir] && info.Mode().IsRegular() {
				break // an old page, removed before anything is made
			}
			if wanted || info.Mode()&fs.ModeSymlink != 0 {
				return fmt.Errorf("%s is not a directory, and the report needs it to be one; move it away or write the report to another directory", show(dir))
			}
			break // an old page below it is gone already
		}
	}
	for _, name := range pages {
		info, err := root.Lstat(filepath.FromSlash(name))
		switch {
		case missing(err):
		case err != nil:
			return fmt.Errorf("checking %s: %w", show(name), err)
		case info.IsDir() && onlyOldPages(root, name, isOld, isOldDir):
		case info.IsDir() || !isOld[name]:
			return fmt.Errorf("%s exists and no report wrote it; move it away or write the report to another directory", show(name))
		}
	}
	return nil
}

// isRealFile reports whether name is a regular file reached through real
// directories, with no symbolic link on the way. An error means that it cannot
// be told.
func isRealFile(root *os.Root, name string) (bool, error) {
	if dir := path.Dir(name); dir != "." {
		if ok, err := isRealDir(root, dir); !ok {
			return false, err
		}
	}
	info, err := root.Lstat(filepath.FromSlash(name))
	if missing(err) {
		return false, nil
	}
	return err == nil && info.Mode().IsRegular(), err
}

// isRealDir is isRealFile for a directory.
func isRealDir(root *os.Root, name string) (bool, error) {
	for dir := name; dir != "."; dir = path.Dir(dir) {
		info, err := root.Lstat(filepath.FromSlash(dir))
		if missing(err) {
			return false, nil
		}
		if err != nil || !info.IsDir() {
			return false, err
		}
	}
	return true, nil
}

// onlyOldPages reports whether dir holds nothing but pages of the old report
// and the directories made for them, so that a page can take its place: the
// directory a.html of note a.html/b gives way to the page of note a.
func onlyOldPages(root *os.Root, dir string, isOld, isOldDir map[string]bool) bool {
	err := fs.WalkDir(root.FS(), dir, func(name string, d fs.DirEntry, err error) error {
		if err == nil && !(d.IsDir() && isOldDir[name]) && !(d.Type().IsRegular() && isOld[name]) {
			err = fs.ErrExist
		}
		return err
	})
	return err == nil
}

func setOf(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
}

// missing reports whether err says that a file is not there, also because
// what should be its directory is a file.
func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// removeTemporary removes the temporary file of a report that was killed before
// it renamed it, by the name the report had listed: it holds the text of a note,
// perhaps of one deleted since.
func removeTemporary(root *os.Root, name string) error {
	if name == "" {
		return nil
	}
	if isFile, err := isRealFile(root, name); err != nil {
		return fmt.Errorf("checking a page of the report that did not finish: %w", err)
	} else if !isFile {
		return nil
	}
	if err := root.Remove(name); err != nil && !missing(err) {
		return fmt.Errorf("removing a page of the report that did not finish: %w", err)
	}
	return nil
}

func newTemporary() string { return tmpPrefix + rand.Text() + tmpSuffix }

// isTemporary reports whether newTemporary can return name.
func isTemporary(name string) bool {
	random, hasPrefix := strings.CutPrefix(name, tmpPrefix)
	random, hasSuffix := strings.CutSuffix(random, tmpSuffix)
	return hasPrefix && hasSuffix && len(random) == len(rand.Text()) &&
		strings.Trim(random, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

// replaceFile writes data to a new file tmp and renames it to name, so a reader
// never sees half a page, and a symbolic link at name is replaced instead of
// followed. The directory of name must be there.
func replaceFile(root *os.Root, tmp, name string, data []byte) error {
	return putFile(root, tmp, name, data, root.Rename)
}

// createFile is replaceFile for a file that must not be there yet: it fails
// rather than replace one.
func createFile(root *os.Root, tmp, name string, data []byte) error {
	return putFile(root, tmp, name, data, func(tmp, name string) error {
		err := root.Link(tmp, name) // unlike a rename, never replaces a file
		if err == nil {
			return root.Remove(tmp)
		}
		// A file system without hard links says so, or on Linux that they are not
		// permitted: look, then rename.
		if errors.Is(err, errors.ErrUnsupported) || errors.Is(err, syscall.EPERM) {
			_, statErr := root.Lstat(name)
			if errors.Is(statErr, fs.ErrNotExist) {
				return root.Rename(tmp, name)
			}
			err = cmp.Or(statErr, fs.ErrExist)
		}
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
		return fmt.Errorf("it exists and no report wrote it; move it away or write the report to another directory: %w", err)
	})
}

// putFile writes data to a new file tmp and has publish give it its name.
func putFile(root *os.Root, tmp, name string, data []byte, publish func(tmp, name string) error) (err error) {
	name = filepath.FromSlash(name)
	defer func() {
		if err != nil {
			err = fmt.Errorf("writing %s: %w", filepath.Join(root.Name(), name), err)
		}
	}()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err == nil {
		err = publish(tmp, name)
	}
	if err != nil {
		return errors.Join(err, root.Remove(tmp))
	}
	return nil
}
