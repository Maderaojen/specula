package preview

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"slices"
)

// The decoder makes room for every part of a Photoshop file before it reads
// it, however large the file says it is. mergedPSD gives it only what the
// merged picture needs, with every size checked. The layers, most of the file
// and of its sizes, are left out.
func mergedPSD(r io.ReaderAt, size int64, mostBytes int64) (io.Reader, error) {
	p := &psdParser{r: r, end: size, at: 4}
	p.wide = p.num(2) == 2
	p.skip(6)
	channels, h, w, depth := p.num(2), p.num(4), p.num(4), p.num(2)
	p.skip(2)
	p.skip(p.num(4)) // colour table
	start := p.at
	for n := p.num(4); p.err == nil && p.at < start+n; { // resources
		p.skip(6)
		p.skip(p.num(1) | 1) // name
		n := p.num(4)
		p.skip(n + n&1)
	}
	before := p.at
	p.skip(p.num(p.long()))
	merged := p.at
	packing := p.num(2)
	if p.err != nil {
		return nil, p.err
	}

	data := (w*depth + 7) / 8 * h * channels
	left := size - p.at
	if data > mostBytes || packing == 0 && data > left {
		return nil, errPSD
	}
	if packing == 1 {
		// A table of the length of each packed line comes first.
		table := h * channels * int64(p.long()/2)
		if table > left {
			return nil, errPSD
		}
		b := make([]byte, p.long()/2)
		for in := bufio.NewReader(io.NewSectionReader(r, p.at, table)); table > 0; table -= int64(len(b)) {
			if _, err := io.ReadFull(in, b); err != nil {
				return nil, err
			}
			if left -= int64(len(b)) + bigEndian(b); left < 0 {
				return nil, errPSD
			}
		}
	}
	return io.MultiReader(
		io.NewSectionReader(r, 0, before),
		bytes.NewReader(make([]byte, p.long())), // no layers
		io.NewSectionReader(r, merged, size-merged)), nil
}

// psdLayers counts the layers of a Photoshop file; a group counts as one.
func psdLayers(r io.ReaderAt, size int64) (int, error) {
	p := &psdParser{r: r, end: size, at: 4}
	p.wide = p.num(2) == 2
	p.skip(20)
	p.skip(p.num(4)) // colour table
	p.skip(p.num(4)) // resources
	n := p.num(p.long())
	end := p.at + n
	if n == 0 || p.err != nil {
		return 0, p.err
	}
	layers := p.layers()
	if layers == 0 && end-p.at >= 12 {
		// With 16 or 32 bits a channel they are further on.
		p.skip(p.num(4))
		if p.find(end, "Layr", "Lr16", "Lr32") {
			layers = p.layers()
		}
	}
	return layers, p.err
}

var errPSD = errors.New("psd: a size in the file is wrong or too large")

// psdParser steps through a Photoshop file. After an error it stays where it
// is.
type psdParser struct {
	r       io.ReaderAt
	at, end int64
	wide    bool // the large format (.psb): some lengths have 8 bytes
	err     error
}

func (p *psdParser) long() int {
	if p.wide {
		return 8
	}
	return 4
}

func (p *psdParser) skip(n int64) {
	if p.err == nil && (n < 0 || n > p.end-p.at) {
		p.err = errPSD
	}
	if p.err == nil {
		p.at += n
	}
}

func (p *psdParser) read(n int) []byte {
	b := make([]byte, n)
	at := p.at
	p.skip(int64(n))
	if p.err == nil {
		_, p.err = p.r.ReadAt(b, at)
	}
	if p.err != nil {
		return make([]byte, n)
	}
	return b
}

func (p *psdParser) num(n int) int64 { return bigEndian(p.read(n)) }

func bigEndian(b []byte) int64 {
	var all [8]byte
	copy(all[8-len(b):], b)
	return int64(binary.BigEndian.Uint64(all[:]))
}

// layers counts the layers of one list, which is stored from the bottom up:
// a group is its end, its layers, and the group itself.
func (p *psdParser) layers() int {
	n := p.num(p.long())
	end := p.at + n
	if n == 0 {
		return 0
	}
	count, depth := int(int16(p.num(2))), 0
	top := 0
	for range max(count, -count) {
		p.skip(16)
		p.skip(p.num(2) * int64(2+p.long())) // channels
		p.skip(12)
		extra := p.num(4)
		next := p.at + extra
		kind := int64(0)
		if extra > 0 {
			p.skip(p.num(4)) // mask
			p.skip(p.num(4)) // blending ranges
			p.skip((p.num(1)+4)&^3 - 1)
			if p.find(next, "lsct", "lsdk") {
				p.skip(4)
				kind = p.num(4)
			}
		}
		if p.err != nil {
			return 0
		}
		p.at = next
		switch kind {
		case 3:
			depth++
			continue
		case 1, 2:
			depth--
		}
		if depth == 0 {
			top++
		}
	}
	p.at = end
	return top
}

// longKeys are the blocks whose length has 8 bytes in the large format.
var longKeys = []string{"LMsk", "Lr16", "Lr32", "Layr", "Mt16", "Mt32", "Mtrn", "Alph", "FMsk", "lnk2", "FEid", "FXid", "PxSD"}

// find goes to the first block with one of keys before end, at its length.
func (p *psdParser) find(end int64, keys ...string) bool {
	for p.err == nil && p.at < end {
		if p.num(1) != '8' {
			continue // padding
		}
		p.skip(3)
		key := string(p.read(4))
		if slices.Contains(keys, key) {
			return p.err == nil
		}
		if slices.Contains(longKeys, key) {
			p.skip(p.num(p.long()))
		} else {
			p.skip(p.num(4))
		}
	}
	return false
}
