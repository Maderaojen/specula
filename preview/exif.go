package preview

import (
	"encoding/binary"
	"errors"
	"io"
)

var errExif = errors.New("no usable EXIF data")

// exifPart finds the EXIF data, a TIFF structure, in a TIFF or JPEG file.
func exifPart(r io.ReaderAt, size int64) (*io.SectionReader, error) {
	var b [10]byte
	if _, err := r.ReadAt(b[:4], 0); err != nil {
		return nil, err
	}
	if b[0] != 0xFF {
		return io.NewSectionReader(r, 0, size), nil
	}
	for at := int64(2); ; {
		if _, err := r.ReadAt(b[:], at); err != nil {
			return nil, err
		}
		if b[0] != 0xFF || b[1] == 0xDA { // the picture itself
			return nil, errExif
		}
		if b[1] == 0xFF { // padding
			at++
			continue
		}
		n := int64(binary.BigEndian.Uint16(b[2:]))
		if b[1] == 0xE1 && string(b[4:]) == "Exif\x00\x00" && n > 8 {
			return io.NewSectionReader(r, at+10, n-8), nil
		}
		at += 2 + n
	}
}

// checkExif walks the directories the decoder will read. It has to come first:
// the decoder follows directories that go round in a circle for ever, and
// makes room for as many values as a tag says it has.
func checkExif(r *io.SectionReader) error {
	var b [8]byte
	if _, err := r.ReadAt(b[:], 0); err != nil {
		return err
	}
	var order binary.ByteOrder = binary.LittleEndian
	if b[0] == 'M' {
		order = binary.BigEndian
	}
	seen := map[int64]bool{}
	var subs []int64
	var total int64
	dir := func(at int64) (next int64, err error) {
		seen[at] = true
		if _, err := r.ReadAt(b[:2], at); err != nil {
			return 0, err
		}
		n := max(0, int(int16(order.Uint16(b[:]))))
		tags := make([]byte, 12*n+4)
		if _, err := r.ReadAt(tags, at+2); err != nil {
			return 0, err
		}
		for ; len(tags) > 4; tags = tags[12:] {
			kind, count := order.Uint16(tags[2:]), order.Uint32(tags[4:])
			sizes := [...]int64{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8}
			if int(kind) >= len(sizes) {
				return 0, errExif
			}
			// Parts that do not share bytes cannot add up to more than the
			// whole; twice that is lenient.
			if total += 12 + int64(count)*sizes[kind]; total > 2*r.Size() {
				return 0, errExif
			}
			switch order.Uint16(tags) {
			case 0x8769, 0x8825, 0xA005: // EXIF, GPS, interoperability
				if kind != 4 || count != 1 {
					return 0, errExif
				}
				subs = append(subs, int64(order.Uint32(tags[8:])))
			}
		}
		return int64(order.Uint32(tags)), nil
	}
	for at := int64(order.Uint32(b[4:])); at != 0; {
		if seen[at] {
			return errExif
		}
		var err error
		if at, err = dir(at); err != nil {
			return err
		}
	}
	for i := 0; i < len(subs); i++ {
		if seen[subs[i]] {
			continue
		}
		if _, err := dir(subs[i]); err != nil {
			return err
		}
	}
	return nil
}
