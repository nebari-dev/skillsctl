package skillpkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strings"
)

// IsTarball reports whether b begins with the gzip magic bytes. We use this to
// distinguish multi-file skill tarballs from legacy raw SKILL.md content.
func IsTarball(b []byte) bool {
	return len(b) >= 2 && b[0] == 0x1f && b[1] == 0x8b
}

// Validate inspects a gzip-compressed tar archive and enforces structural and
// size rules. It does not write any data; callers can use it as a pre-flight
// check before storing or extracting.
func Validate(tarball []byte, limits Limits) error {
	if limits.MaxPackedBytes > 0 && int64(len(tarball)) > limits.MaxPackedBytes {
		return fmt.Errorf("tarball packed size %d exceeds limit %d", len(tarball), limits.MaxPackedBytes)
	}
	gr, err := gzip.NewReader(bytes.NewReader(tarball))
	if err != nil {
		return fmt.Errorf("gzip: %w", err)
	}
	defer func() { _ = gr.Close() }()

	tr := tar.NewReader(limitUnpacked(gr, limits))
	var (
		fileCount  int
		totalBytes int64
		hasSkillMd bool
		dirEntries int
		dirs       = map[string]bool{}
	)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("tar: %w", err)
		}
		if err := checkHeader(hdr); err != nil {
			return err
		}
		if limits.MaxFiles > 0 {
			dir := path.Clean(hdr.Name)
			if hdr.Typeflag == tar.TypeReg {
				dir = path.Dir(dir)
			} else if dirEntries++; dirEntries > limits.MaxFiles { // repeats included
				return fmt.Errorf("too many directories (limit %d)", limits.MaxFiles)
			}
			// Extracting also creates the parents that have no entry of their own.
			for ; dir != "." && !dirs[dir]; dir = path.Dir(dir) {
				if len(dirs) == limits.MaxFiles {
					return fmt.Errorf("too many directories (limit %d)", limits.MaxFiles)
				}
				dirs[dir] = true
			}
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		fileCount++
		if limits.MaxFiles > 0 && fileCount > limits.MaxFiles {
			return fmt.Errorf("too many files (limit %d)", limits.MaxFiles)
		}
		if limits.MaxFileBytes > 0 && hdr.Size > limits.MaxFileBytes {
			return fmt.Errorf("file %q exceeds per-file limit of %d bytes", hdr.Name, limits.MaxFileBytes)
		}
		totalBytes += hdr.Size
		if limits.MaxTotalBytes > 0 && totalBytes > limits.MaxTotalBytes {
			return fmt.Errorf("total uncompressed size exceeds limit %d", limits.MaxTotalBytes)
		}
		// Drain the entry so tr.Next advances. archive/tar already caps reads at
		// hdr.Size; LimitReader is belt-and-suspenders against a broken reader.
		if _, err := io.Copy(io.Discard, io.LimitReader(tr, hdr.Size+1)); err != nil {
			return fmt.Errorf("read %q: %w", hdr.Name, err)
		}
		if hdr.Name == "SKILL.md" {
			hasSkillMd = true
		}
	}
	if !hasSkillMd {
		return errors.New("SKILL.md missing at tarball root")
	}
	return nil
}

// limitUnpacked limits how much of the archive is decompressed. Extended headers
// can hold a megabyte each, and archive/tar reads any number of them without
// returning an entry.
func limitUnpacked(r io.Reader, limits Limits) io.Reader {
	if limits.MaxTotalBytes <= 0 || limits.MaxFiles <= 0 {
		return r
	}
	const (
		perEntry = 4 << 10 // headers, a long name, and padding
		extra    = 1 << 20
	)
	if limits.MaxTotalBytes > math.MaxInt64/4 || int64(limits.MaxFiles) > math.MaxInt64/(8*perEntry) {
		return r // no limit in practice, and the sum below could overflow
	}
	entries := 2 * int64(limits.MaxFiles) // files and directories
	return &unpackedReader{r: r, left: limits.MaxTotalBytes + entries*perEntry + extra}
}

type unpackedReader struct {
	r    io.Reader
	left int64
}

func (u *unpackedReader) Read(p []byte) (int, error) {
	if u.left <= 0 {
		return 0, errors.New("archive is too large when unpacked")
	}
	if int64(len(p)) > u.left {
		p = p[:u.left]
	}
	n, err := u.r.Read(p)
	u.left -= int64(n)
	return n, err
}

func checkHeader(hdr *tar.Header) error {
	switch hdr.Typeflag {
	case tar.TypeSymlink:
		return fmt.Errorf("symlink %q not allowed", hdr.Name)
	case tar.TypeLink:
		return fmt.Errorf("hardlink %q not allowed", hdr.Name)
	case tar.TypeReg, tar.TypeDir:
	default:
		return fmt.Errorf("unsupported tar entry type %c for %q", hdr.Typeflag, hdr.Name)
	}
	name := hdr.Name
	if strings.HasPrefix(name, "/") {
		return fmt.Errorf("absolute path %q not allowed", name)
	}
	if strings.Contains(name, `\`) { // a path separator on Windows
		return fmt.Errorf("backslash in path %q not allowed", name)
	}
	clean := path.Clean(name)
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains("/"+clean+"/", "/../") {
		return fmt.Errorf("path %q contains parent traversal", name)
	}
	return nil
}
