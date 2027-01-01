package software

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// checkSum compares data with the sum SHA256SUMS lists for it (listed; "" = not listed).
func checkSum(data []byte, listed string) error {
	if listed == "" {
		return errors.New("SHA256SUMS lists no sum for it")
	}
	digest := sha256.Sum256(data)
	if actual := hex.EncodeToString(digest[:]); !strings.EqualFold(actual, listed) {
		return fmt.Errorf("its sum is %s, SHA256SUMS says %s", actual, listed)
	}
	return nil
}

// readSums reads sha256sum's output ("<sum>  <name>", or "<sum> *<name>" in binary mode) into name -> sum.
func readSums(s string) map[string]string {
	sums := map[string]string{}
	for line := range strings.SplitSeq(s, "\n") {
		if f := strings.Fields(line); len(f) == 2 {
			sums[strings.TrimPrefix(f[1], "*")] = f[0]
		}
	}
	return sums
}

// unpackPage unpacks the page's tar.gz into dir. Each name is cleaned as if it started at the root, so "../x" stays
// inside dir; links and other special entries are skipped.
func unpackPage(archive []byte, dir string) error {
	unzipped, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	defer unzipped.Close()
	entries := tar.NewReader(unzipped)
	for {
		entry, err := entries.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		inside := filepath.Join(dir, filepath.Clean("/"+entry.Name))
		if entry.Typeflag == tar.TypeDir {
			err = os.MkdirAll(inside, 0o755)
		} else if entry.Typeflag == tar.TypeReg {
			err = writeFrom(entries, inside)
		}
		if err != nil {
			return err
		}
	}
}

// writeFrom writes what r holds to the file at path, making its folder first.
func writeFrom(r io.Reader, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	return errors.Join(err, out.Close())
}

// copyTree copies the regular files and folders under src into dst.
func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case info.IsDir():
			return os.MkdirAll(target, 0o755)
		case !info.Mode().IsRegular():
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// syncTree puts every file and folder under dir on disk.
func syncTree(dir string) error {
	return filepath.Walk(dir, func(p string, _ os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		return f.Sync()
	})
}

// exists says whether anything is at path (a link counts by what it points to).
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
