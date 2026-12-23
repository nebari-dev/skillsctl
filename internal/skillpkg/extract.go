package skillpkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Extract unpacks a gzip-compressed tar archive into destDir. It first
// validates the entire tarball, then writes files into a sibling temp
// directory and renames it into place. destDir must not already exist; use
// Replace to overwrite it.
func Extract(tarball []byte, destDir string, limits Limits) error {
	if _, err := os.Stat(destDir); err == nil {
		return fmt.Errorf("destination %s already exists", destDir)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat %s: %w", destDir, err)
	}

	tmp, err := extractTemp(tarball, destDir, limits)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, destDir); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("rename %s -> %s: %w", tmp, destDir, err)
	}
	return nil
}

// ErrLeftover is returned by Replace when the new contents are in place but the
// previous ones could not be fully deleted.
var ErrLeftover = errors.New("could not remove the previous contents")

// Replace is Extract for a destDir that may already exist. The existing
// directory and everything in it is removed, but only once the new contents
// have been validated and written, so a failed replace leaves it in place.
func Replace(tarball []byte, destDir string, limits Limits) error {
	tmp, err := extractTemp(tarball, destDir, limits)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }() // already gone on success

	aside, err := os.MkdirTemp(filepath.Dir(destDir), ".skillsctl-old-")
	if err != nil {
		return fmt.Errorf("mkdtemp: %w", err)
	}
	old := filepath.Join(aside, "old")
	if err := os.Rename(destDir, old); err != nil && !os.IsNotExist(err) {
		_ = os.RemoveAll(aside)
		return fmt.Errorf("move existing %s aside: %w", destDir, err)
	}
	if err := os.Rename(tmp, destDir); err != nil {
		if undoErr := os.Rename(old, destDir); undoErr != nil && !os.IsNotExist(undoErr) {
			return fmt.Errorf("rename %s -> %s: %w (previous contents are in %s)", tmp, destDir, err, old)
		}
		_ = os.RemoveAll(aside)
		return fmt.Errorf("rename %s -> %s: %w", tmp, destDir, err)
	}
	if err := os.RemoveAll(aside); err != nil {
		return fmt.Errorf("%w in %s: %w", ErrLeftover, aside, err)
	}
	return nil
}

// extractTemp validates the tarball and unpacks it into a new directory next
// to destDir, so the caller can rename it into place.
func extractTemp(tarball []byte, destDir string, limits Limits) (string, error) {
	if err := Validate(tarball, limits); err != nil {
		return "", err
	}
	parent := filepath.Dir(destDir)
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return "", fmt.Errorf("mkdir %s: %w", parent, err)
	}
	tmp, err := os.MkdirTemp(parent, ".skillsctl-tmp-")
	if err != nil {
		return "", fmt.Errorf("mkdtemp: %w", err)
	}
	if err := extractInto(tarball, tmp, limits); err != nil {
		_ = os.RemoveAll(tmp)
		return "", err
	}
	return tmp, nil
}

func extractInto(tarball []byte, destDir string, limits Limits) error {
	gr, err := gzip.NewReader(bytes.NewReader(tarball))
	if err != nil {
		return fmt.Errorf("gzip: %w", err)
	}
	defer func() { _ = gr.Close() }()
	tr := tar.NewReader(limitUnpacked(gr, limits))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("tar: %w", err)
		}
		if err := checkHeader(hdr); err != nil {
			return err
		}
		full := filepath.Join(destDir, filepath.FromSlash(hdr.Name))
		rel, err := filepath.Rel(destDir, full)
		if err != nil || rel == ".." || (len(rel) >= 3 && rel[:3] == ".."+string(filepath.Separator)) {
			return fmt.Errorf("entry %q escapes destination", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(full, 0o750); err != nil {
				return fmt.Errorf("mkdir %s: %w", full, err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
				return fmt.Errorf("mkdir %s: %w", filepath.Dir(full), err)
			}
			if limits.MaxFileBytes > 0 && hdr.Size > limits.MaxFileBytes {
				return fmt.Errorf("file %q exceeds per-file limit", hdr.Name)
			}
			mode := os.FileMode(0o600)
			if hdr.Mode&ownerExec != 0 {
				mode = 0o700
			}
			f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode) //nolint:gosec // path validated above via checkHeader and rel escape check
			if err != nil {
				return fmt.Errorf("create %s: %w", full, err)
			}
			lr := io.LimitReader(tr, hdr.Size+1)
			n, copyErr := io.Copy(f, lr)
			closeErr := f.Close()
			if copyErr != nil {
				return fmt.Errorf("write %s: %w", full, copyErr)
			}
			if closeErr != nil {
				return fmt.Errorf("close %s: %w", full, closeErr)
			}
			if n != hdr.Size {
				return fmt.Errorf("short write for %s", full)
			}
		}
	}
}
