package software

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// headerSize is how much of an ELF header checkProgram reads.
const headerSize = 20

// elfHeader is the start of a 64-bit ELF program for the given machine.
func elfHeader(machine uint16) []byte {
	h := make([]byte, headerSize)
	copy(h, "\x7fELF")
	h[4] = 2 // 64-bit
	binary.LittleEndian.PutUint16(h[18:], machine)
	return h
}

// pageWith is a page with one file.
func pageWith(t *testing.T, name, content string) []byte {
	t.Helper()
	return tarGz(t, &tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(content))}, content)
}

// tarGz packs headers, each followed by its content when it is a file.
func tarGz(t *testing.T, entries ...any) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		var err error
		switch e := e.(type) {
		case *tar.Header:
			err = tw.WriteHeader(e)
		case string:
			_, err = tw.Write([]byte(e))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Anything but a 64-bit program for this CPU would leave the boot loop nothing it can start.
func TestOnlyAProgramForThisCPUGetsIn(t *testing.T) {
	if cpuELF == 0 {
		t.Skip("this CPU has no ELF machine number here")
	}
	bits32 := elfHeader(cpuELF)
	bits32[4] = 1
	for name, c := range map[string]struct {
		bin  []byte
		fine bool
	}{
		"this CPU":     {elfHeader(cpuELF), true},
		"empty":        {nil, false},
		"one byte":     {[]byte("x"), false},
		"script":       {[]byte("#!/bin/sh\necho hi\n"), false},
		"short header": {[]byte("\x7fELF\x02"), false},
		"32-bit":       {bits32, false},
		"other CPU":    {elfHeader(cpuELF + 1000), false},
	} {
		if err := checkProgram(c.bin); (err == nil) != c.fine {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheChecksumMustBeListedAndMatch(t *testing.T) {
	const sum = "239f59ed55e737c77147cf55ad0c1b030b6d7ee748a7426952f9b852d5a935e5" // sha256 of "payload"
	for want, fine := range map[string]bool{
		sum:                     true,
		strings.ToUpper(sum):    true,
		"":                      false,
		strings.Repeat("0", 64): false,
	} {
		if err := checkSum([]byte("payload"), want); (err == nil) != fine {
			t.Errorf("checksum %q: %v", want, err)
		}
	}
}

func TestSumsReadAsSha256sumWritesThem(t *testing.T) {
	got := readSums("aa  text.tar.gz\nbb *binary-mode\r\n\nnot a line\ncc  dd  ee\n")
	want := map[string]string{"text.tar.gz": "aa", "binary-mode": "bb"}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Names that climb out or start at the root land inside the page folder; links are not unpacked.
func TestThePageStaysInsideItsFolder(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "a", "web")
	page := tarGz(t,
		&tar.Header{Name: "../../out.txt", Typeflag: tar.TypeReg, Mode: 0o644, Size: 3}, "out",
		&tar.Header{Name: "/etc/abs.txt", Typeflag: tar.TypeReg, Mode: 0o644, Size: 3}, "abs",
		&tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
	)
	if err := unpackPage(page, dst); err != nil {
		t.Fatal(err)
	}
	for _, inside := range []string{"out.txt", "etc/abs.txt"} {
		if !exists(filepath.Join(dst, inside)) {
			t.Errorf("%s is not inside the page folder", inside)
		}
	}
	if exists(filepath.Join(filepath.Dir(filepath.Dir(dst)), "out.txt")) {
		t.Error("a file got out of the page folder")
	}
	if _, err := os.Lstat(filepath.Join(dst, "link")); err == nil {
		t.Error("a link was unpacked")
	}
}

func TestNewerReadsVersionNumbers(t *testing.T) {
	for _, c := range []struct {
		a, b  string
		newer bool
	}{
		{"v1.10.0", "1.9.2", true}, // numbers, not text
		{"1.2.1", "1.2", true},
		{"v2.0.0-rc1", "1.9.0", true},
		{"1.2.0", "v1.2.0", false},
		{"1.2", "1.2.0", false},
		{"0.9.9", "1.0.0", false},
		{"latest", "1.0.0", false},
		{"", "1.0.0", false},
	} {
		if got := Newer(c.a, c.b); got != c.newer {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
