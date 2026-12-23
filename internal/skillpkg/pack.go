package skillpkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Package is a packed skill directory.
type Package struct {
	Content []byte // gzip-compressed tar archive
	// Files and Skipped are slash-separated paths relative to the directory.
	// Directories have a trailing slash. Files lists only the packed directories
	// that hold nothing else, and Skipped lists a skipped directory once.
	Files, Skipped []string
}

// Pack packs dir without its hidden files. See PackDir.
func Pack(dir string) ([]byte, error) {
	pkg, err := PackDir(dir, false)
	if err != nil {
		return nil, err
	}
	return pkg.Content, nil
}

// PackDir walks dir and produces a deterministic gzip-compressed tar archive.
// Output is byte-identical for the same contents and executable bits. Windows
// reports no executable bits, so scripts packed there give a different archive:
// entries are sorted by tar name, mtime is zeroed, uid/gid are zeroed,
// uname/gname are empty, and modes are normalized (dirs 0755, files 0755 if
// their owner can execute them and 0644 otherwise).
//
// Files and directories whose name starts with a dot are left out unless
// includeHidden is set, because they often hold secrets (.env) or a whole
// repository (.git), and a published version cannot be changed.
//
// PackDir rejects symlinks and any entry whose relative path escapes dir.
// SKILL.md must exist at the root.
func PackDir(dir string, includeHidden bool) (*Package, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("abs: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", abs, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", abs)
	}

	type entry struct {
		rel  string
		path string
		info fs.FileInfo
	}
	var entries []entry
	pkg := &Package{}
	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == abs {
			return nil
		}
		rel, err := filepath.Rel(abs, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "../") || rel == ".." {
			return fmt.Errorf("path %q escapes source dir", rel)
		}
		if !includeHidden && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				pkg.Skipped = append(pkg.Skipped, rel+"/")
				return filepath.SkipDir
			}
			pkg.Skipped = append(pkg.Skipped, rel)
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink %q not allowed", rel)
		}
		if !fi.Mode().IsRegular() && !fi.IsDir() {
			return fmt.Errorf("unsupported file type for %q", rel)
		}
		entries = append(entries, entry{rel: rel, path: p, info: fi})
		return nil
	})
	if err != nil {
		return nil, err
	}

	hasSkillMd := false
	for _, e := range entries {
		if e.rel == "SKILL.md" && e.info.Mode().IsRegular() {
			hasSkillMd = true
			break
		}
	}
	if !hasSkillMd {
		return nil, errors.New("SKILL.md missing at root of source directory")
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })

	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, fmt.Errorf("gzip writer: %w", err)
	}
	gw.ModTime = epochUTC
	gw.Name = ""
	tw := tar.NewWriter(gw)

	holdsOthers := map[string]bool{}
	for _, e := range entries {
		holdsOthers[path.Dir(e.rel)] = true
	}

	for _, e := range entries {
		hdr := &tar.Header{
			Name:    e.rel,
			ModTime: epochUTC,
			Uid:     0,
			Gid:     0,
			Uname:   "",
			Gname:   "",
			Format:  tar.FormatPAX,
		}
		if e.info.IsDir() {
			hdr.Typeflag = tar.TypeDir
			hdr.Name = e.rel + "/"
			hdr.Mode = 0o755
			if !holdsOthers[e.rel] {
				pkg.Files = append(pkg.Files, hdr.Name)
			}
		} else {
			hdr.Typeflag = tar.TypeReg
			hdr.Mode = 0o644
			if e.info.Mode()&ownerExec != 0 {
				hdr.Mode = 0o755
			}
			hdr.Size = e.info.Size()
		}
		hdr.PAXRecords = nil
		hdr.AccessTime = epochUTC
		hdr.ChangeTime = epochUTC
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, fmt.Errorf("write header %q: %w", e.rel, err)
		}
		if hdr.Typeflag == tar.TypeReg {
			f, err := os.Open(e.path) //nolint:gosec // path comes from WalkDir under user-supplied dir
			if err != nil {
				return nil, fmt.Errorf("open %q: %w", e.rel, err)
			}
			if _, err := io.Copy(tw, f); err != nil {
				_ = f.Close()
				return nil, fmt.Errorf("copy %q: %w", e.rel, err)
			}
			_ = f.Close()
			pkg.Files = append(pkg.Files, e.rel)
		}
	}
	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("tar close: %w", err)
	}
	if err := gw.Close(); err != nil {
		return nil, fmt.Errorf("gzip close: %w", err)
	}
	pkg.Content = buf.Bytes()
	return pkg, nil
}

// ownerExec is the only permission bit a package carries, as in git.
const ownerExec = 0o100

var epochUTC = time.Unix(0, 0).UTC()
