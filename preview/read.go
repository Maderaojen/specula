package preview

import (
	"archive/zip"
	"context"
	"io"
	"os"
)

// source is an open file whose reads fail once ctx is cancelled, so
// decoding a large picture or walking a long archive stops with it.
type source struct {
	ctx context.Context
	fh  *os.File
}

func openSource(ctx context.Context, path string) (*source, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	return &source{ctx, fh}, nil
}

func (s *source) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.fh.Read(p)
}

func (s *source) ReadAt(p []byte, off int64) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.fh.ReadAt(p, off)
}

func (s *source) Seek(off int64, whence int) (int64, error) { return s.fh.Seek(off, whence) }
func (s *source) Close() error                              { return s.fh.Close() }

func (s *source) Size() (int64, error) {
	fi, err := s.fh.Stat()
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// openZip opens a zip archive; close the source when done with it.
func openZip(ctx context.Context, path string) (*zip.Reader, *source, error) {
	src, err := openSource(ctx, path)
	if err != nil {
		return nil, nil, err
	}
	size, err := src.Size()
	if err != nil {
		src.Close()
		return nil, nil, err
	}
	zr, err := zip.NewReader(src, size)
	if err != nil {
		src.Close()
		return nil, nil, err
	}
	return zr, src, nil
}

// readHead reads at most n bytes of a file and reports whether it stopped early.
func readHead(ctx context.Context, path string, n int64) ([]byte, bool, error) {
	src, err := openSource(ctx, path)
	if err != nil {
		return nil, false, err
	}
	defer src.Close()
	b, err := io.ReadAll(io.LimitReader(src, n+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(b)) > n {
		return b[:n], true, nil
	}
	return b, false, nil
}
