package oci

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A build context is refused once its files add up to more than allowed,
// even when it arrives small and compressed.
func TestUnpackLimited(t *testing.T) {
	var raw bytes.Buffer
	gz := gzip.NewWriter(&raw)
	tw := tar.NewWriter(gz)
	big := strings.Repeat("0", 4<<20) // 4 MB of zeros compress to a few KB
	for _, n := range []string{"a", "b"} {
		if err := tw.WriteHeader(&tar.Header{Name: n, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(big))}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(big))
	}
	tw.Close()
	gz.Close()
	if raw.Len() > 1<<20 {
		t.Fatalf("the test archive is not small: %d", raw.Len())
	}
	if err := UnpackLimited(t.TempDir(), bytes.NewReader(raw.Bytes()), 6<<20); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("8 MB unpacked under a 6 MB limit: %v", err)
	}
	if err := UnpackLimited(t.TempDir(), bytes.NewReader(raw.Bytes()), 16<<20); err != nil {
		t.Fatalf("within the limit: %v", err)
	}
}

// An image archive (not compressed) cannot claim files larger than itself.
func TestExtractPlainRefusesMoreThanItsSize(t *testing.T) {
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	// A PAX (GNU 1.0) sparse file: 1 TB of holes and one byte, stored in
	// a single block of map and data.
	sparse := []byte("1\n0\n1\n")
	sparse = append(sparse, make([]byte, 512-len(sparse))...)
	sparse = append(sparse, 'x')
	hdr := &tar.Header{Name: "huge", Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(sparse)), Format: tar.FormatPAX,
		// archive/tar writes no GNU.sparse records: write other keys of the
		// same length and rename them in the bytes.
		PAXRecords: map[string]string{"GNU.sparsX.major": "1", "GNU.sparsX.minor": "0", "GNU.sparsX.name": "huge", "GNU.sparsX.realsize": "1099511627776"}}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(sparse); err != nil {
		t.Fatal(err)
	}
	tw.Close()
	p := filepath.Join(t.TempDir(), "img.tar")
	if err := os.WriteFile(p, bytes.ReplaceAll(raw.Bytes(), []byte("GNU.sparsX."), []byte("GNU.sparse.")), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if err := extractPlain(p, dst); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("a sparse 1 TB file in a %d-byte archive: %v", raw.Len(), err)
	}
}
