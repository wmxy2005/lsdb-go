package service

import (
	"encoding/binary"
	"errors"
	"io"
)

// maxBMFFMetaSize bounds how much of a file's "meta" box is read into memory.
// Real AVIF/HEIC meta boxes are a few hundred bytes to a few KB.
const maxBMFFMetaSize = 1 << 20

// maxBMFFTopLevelBoxes bounds the walk over top-level boxes looking for "meta".
const maxBMFFTopLevelBoxes = 32

var errNotBMFFImage = errors.New("not an ISO BMFF image")

// isoBMFFImageSize reads the display dimensions of an AVIF/HEIC image (ISO BMFF
// container) without decoding pixel data. It exists because scraped files are
// sometimes AVIF saved under a .jpg name, which the standard decoders reject.
//
// The size comes from the "ispe" property associated with the primary item; a
// 90°/270° "irot" on that item swaps width and height, matching what browsers
// render. If the item associations can't be resolved, the largest "ispe" in the
// file is used (the primary image is at least as large as tiles/thumbnails).
func isoBMFFImageSize(r io.ReadSeeker) (int, int, error) {
	meta, err := readBMFFMeta(r)
	if err != nil {
		return 0, 0, err
	}
	// meta is a FullBox: skip version + flags.
	if len(meta) < 4 {
		return 0, 0, errNotBMFFImage
	}
	meta = meta[4:]

	iprp, ok := findBMFFBox(meta, "iprp")
	if !ok {
		return 0, 0, errNotBMFFImage
	}
	ipco, ok := findBMFFBox(iprp, "ipco")
	if !ok {
		return 0, 0, errNotBMFFImage
	}

	// Properties are referenced by their 1-based position inside ipco.
	var props []bmffBox
	for rest := ipco; ; {
		box, next, ok := nextBMFFBox(rest)
		if !ok {
			break
		}
		props = append(props, box)
		rest = next
	}

	if w, h, ok := bmffPrimaryItemSize(meta, iprp, props); ok {
		return w, h, nil
	}

	// Fallback: largest ispe by area.
	bestW, bestH := 0, 0
	for _, p := range props {
		if w, h, ok := parseBMFFIspe(p); ok && w*h > bestW*bestH {
			bestW, bestH = w, h
		}
	}
	if bestW == 0 || bestH == 0 {
		return 0, 0, errNotBMFFImage
	}
	return bestW, bestH, nil
}

// readBMFFMeta walks the top-level boxes and returns the body of "meta".
func readBMFFMeta(r io.ReadSeeker) ([]byte, error) {
	var hdr [16]byte
	for i := 0; i < maxBMFFTopLevelBoxes; i++ {
		if _, err := io.ReadFull(r, hdr[:8]); err != nil {
			return nil, errNotBMFFImage
		}
		size := uint64(binary.BigEndian.Uint32(hdr[:4]))
		typ := string(hdr[4:8])
		hdrLen := uint64(8)
		if size == 1 {
			if _, err := io.ReadFull(r, hdr[8:16]); err != nil {
				return nil, errNotBMFFImage
			}
			size = binary.BigEndian.Uint64(hdr[8:16])
			hdrLen = 16
		}
		if i == 0 && typ != "ftyp" {
			return nil, errNotBMFFImage
		}

		if typ == "meta" {
			if size == 0 { // box extends to end of file
				return io.ReadAll(io.LimitReader(r, maxBMFFMetaSize))
			}
			if size < hdrLen || size-hdrLen > maxBMFFMetaSize {
				return nil, errNotBMFFImage
			}
			body := make([]byte, size-hdrLen)
			if _, err := io.ReadFull(r, body); err != nil {
				return nil, errNotBMFFImage
			}
			return body, nil
		}

		// size 0 means "last box in file": nothing after it to find.
		if size < hdrLen || size-hdrLen > 1<<62 {
			return nil, errNotBMFFImage
		}
		if _, err := r.Seek(int64(size-hdrLen), io.SeekCurrent); err != nil {
			return nil, errNotBMFFImage
		}
	}
	return nil, errNotBMFFImage
}

type bmffBox struct {
	typ  string
	body []byte
}

// nextBMFFBox splits the first box off b.
func nextBMFFBox(b []byte) (box bmffBox, rest []byte, ok bool) {
	if len(b) < 8 {
		return bmffBox{}, nil, false
	}
	size := uint64(binary.BigEndian.Uint32(b[:4]))
	hdrLen := uint64(8)
	switch size {
	case 1:
		if len(b) < 16 {
			return bmffBox{}, nil, false
		}
		size = binary.BigEndian.Uint64(b[8:16])
		hdrLen = 16
	case 0:
		size = uint64(len(b))
	}
	if size < hdrLen || size > uint64(len(b)) {
		return bmffBox{}, nil, false
	}
	return bmffBox{typ: string(b[4:8]), body: b[hdrLen:size]}, b[size:], true
}

func findBMFFBox(b []byte, typ string) ([]byte, bool) {
	for {
		box, rest, ok := nextBMFFBox(b)
		if !ok {
			return nil, false
		}
		if box.typ == typ {
			return box.body, true
		}
		b = rest
	}
}

func parseBMFFIspe(p bmffBox) (int, int, bool) {
	// FullBox header (4) + width (4) + height (4).
	if p.typ != "ispe" || len(p.body) < 12 {
		return 0, 0, false
	}
	w := binary.BigEndian.Uint32(p.body[4:8])
	h := binary.BigEndian.Uint32(p.body[8:12])
	if w == 0 || h == 0 || w > 1<<30 || h > 1<<30 {
		return 0, 0, false
	}
	return int(w), int(h), true
}

// bmffPrimaryItemSize resolves the primary item (pitm) to its ispe/irot
// properties through the ipma association table.
func bmffPrimaryItemSize(meta, iprp []byte, props []bmffBox) (int, int, bool) {
	pitm, ok := findBMFFBox(meta, "pitm")
	if !ok || len(pitm) < 6 {
		return 0, 0, false
	}
	var primary uint32
	if pitm[0] == 0 {
		primary = uint32(binary.BigEndian.Uint16(pitm[4:6]))
	} else {
		if len(pitm) < 8 {
			return 0, 0, false
		}
		primary = binary.BigEndian.Uint32(pitm[4:8])
	}

	ipma, ok := findBMFFBox(iprp, "ipma")
	if !ok || len(ipma) < 8 {
		return 0, 0, false
	}
	version := ipma[0]
	wideIndex := ipma[3]&1 == 1
	entries := binary.BigEndian.Uint32(ipma[4:8])
	b := ipma[8:]

	for e := uint32(0); e < entries; e++ {
		var itemID uint32
		if version < 1 {
			if len(b) < 2 {
				return 0, 0, false
			}
			itemID = uint32(binary.BigEndian.Uint16(b[:2]))
			b = b[2:]
		} else {
			if len(b) < 4 {
				return 0, 0, false
			}
			itemID = binary.BigEndian.Uint32(b[:4])
			b = b[4:]
		}
		if len(b) < 1 {
			return 0, 0, false
		}
		count := int(b[0])
		b = b[1:]

		width, height, found, rotated := 0, 0, false, false
		for a := 0; a < count; a++ {
			var idx int
			if wideIndex {
				if len(b) < 2 {
					return 0, 0, false
				}
				idx = int(binary.BigEndian.Uint16(b[:2]) & 0x7fff)
				b = b[2:]
			} else {
				if len(b) < 1 {
					return 0, 0, false
				}
				idx = int(b[0] & 0x7f)
				b = b[1:]
			}
			if itemID != primary || idx < 1 || idx > len(props) {
				continue
			}
			p := props[idx-1]
			switch p.typ {
			case "ispe":
				if w, h, ok := parseBMFFIspe(p); ok {
					width, height, found = w, h, true
				}
			case "irot":
				// angle is in units of 90°; odd values swap the axes.
				if len(p.body) >= 1 && p.body[0]&1 == 1 {
					rotated = true
				}
			}
		}
		if itemID == primary {
			if !found {
				return 0, 0, false
			}
			if rotated {
				width, height = height, width
			}
			return width, height, true
		}
	}
	return 0, 0, false
}
