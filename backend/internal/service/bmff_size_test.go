package service

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func bmffTestBox(typ string, payload ...[]byte) []byte {
	body := bytes.Join(payload, nil)
	out := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(out[:4], uint32(8+len(body)))
	copy(out[4:8], typ)
	return append(out, body...)
}

func bmffTestIspe(w, h uint32) []byte {
	p := make([]byte, 12)
	binary.BigEndian.PutUint32(p[4:8], w)
	binary.BigEndian.PutUint32(p[8:12], h)
	return bmffTestBox("ispe", p)
}

// bmffTestAVIF builds a minimal AVIF-shaped file: ftyp + meta + mdat. Item 1 is
// the primary image (800x600); item 2 is a 64x64 tile listed first so a naive
// "first ispe" reader would get the wrong answer.
func bmffTestAVIF(rotate, withAssociations bool) []byte {
	ftyp := bmffTestBox("ftyp", []byte("avif"), []byte{0, 0, 0, 0}, []byte("avifmif1"))

	props := [][]byte{bmffTestIspe(64, 64), bmffTestIspe(800, 600)}
	primaryAssoc := []byte{2} // property index 2 = the 800x600 ispe
	if rotate {
		props = append(props, bmffTestBox("irot", []byte{1}))
		primaryAssoc = append(primaryAssoc, 0x80|3) // essential flag + index 3
	}
	iprpChildren := [][]byte{bmffTestBox("ipco", props...)}
	if withAssociations {
		ipma := []byte{0, 0, 0, 0, 0, 0, 0, 2} // version 0, flags 0, 2 entries
		ipma = append(ipma, 0, 2, 1, 1)        // item 2: 1 association -> property 1
		ipma = append(ipma, 0, 1, byte(len(primaryAssoc)))
		ipma = append(ipma, primaryAssoc...)
		iprpChildren = append(iprpChildren, bmffTestBox("ipma", ipma))
	}

	meta := bmffTestBox("meta",
		[]byte{0, 0, 0, 0},                             // FullBox header
		bmffTestBox("pitm", []byte{0, 0, 0, 0, 0, 1}), // primary item = 1
		bmffTestBox("iprp", iprpChildren...),
	)
	mdat := bmffTestBox("mdat", []byte{1, 2, 3, 4})
	return bytes.Join([][]byte{ftyp, meta, mdat}, nil)
}

func TestISOBMFFImageSize(t *testing.T) {
	cases := []struct {
		name             string
		rotate, assoc    bool
		wantW, wantH     int
	}{
		{"primary item", false, true, 800, 600},
		{"primary item rotated 90", true, true, 600, 800},
		{"no associations falls back to largest", false, false, 800, 600},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h, err := isoBMFFImageSize(bytes.NewReader(bmffTestAVIF(tc.rotate, tc.assoc)))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if w != tc.wantW || h != tc.wantH {
				t.Fatalf("size = %dx%d, want %dx%d", w, h, tc.wantW, tc.wantH)
			}
		})
	}
}

func TestISOBMFFImageSizeRejectsOtherData(t *testing.T) {
	inputs := map[string][]byte{
		"empty":     nil,
		"jpeg":      {0xff, 0xd8, 0xff, 0xe0, 0, 0x10, 'J', 'F', 'I', 'F', 0},
		"html":      []byte("<!DOCTYPE html><html><body>403</body></html>"),
		"ftyp only": bmffTestBox("ftyp", []byte("isom"), []byte{0, 0, 0, 0}),
		"truncated": bmffTestAVIF(false, true)[:60],
	}
	for name, data := range inputs {
		t.Run(name, func(t *testing.T) {
			if w, h, err := isoBMFFImageSize(bytes.NewReader(data)); err == nil {
				t.Fatalf("expected error, got %dx%d", w, h)
			}
		})
	}
}

// An AVIF saved under a .jpg name must still report its dimensions.
func TestImageSizeReadsAVIFNamedJPG(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "small.jpg"), bmffTestAVIF(false, true), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := NewResourceService(tmp)
	if w, h := svc.ImageSize("", "", "", "", "small.jpg"); w != 800 || h != 600 {
		t.Fatalf("size = %dx%d, want 800x600", w, h)
	}
}
