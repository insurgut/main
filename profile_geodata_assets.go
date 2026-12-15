package main

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"sync"
)

type assetBucket struct {
	part         string
	offset, size int64
}
type packedGeography struct {
	fs    fs.FS
	index func() (map[string]assetBucket, error)
}

func newPackedGeography(files fs.FS) *packedGeography {
	g := &packedGeography{fs: files}
	g.index = sync.OnceValues(g.readIndex)
	return g
}
func (g *packedGeography) readIndex() (map[string]assetBucket, error) {
	f, err := g.fs.Open("index.tsv")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	idx := make(map[string]assetBucket, 1024)
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		row := strings.Split(scan.Text(), "\t")
		if len(row) != 4 || !fs.ValidPath(row[0]) || !fs.ValidPath(row[1]) ||
			strings.Contains(row[0], "/") || strings.Contains(row[1], "/") ||
			!strings.HasSuffix(row[0], ".gz") || !strings.HasSuffix(row[1], ".dat") {
			return nil, errors.New("invalid geography index")
		}
		off, e1 := strconv.ParseInt(row[2], 10, 64)
		size, e2 := strconv.ParseInt(row[3], 10, 64)
		if e1 != nil || e2 != nil || off < 0 || size <= 0 || size > 1<<20 || off > 3<<20 || off+size > 3<<20 {
			return nil, errors.New("invalid geography asset range")
		}
		idx[row[0]] = assetBucket{row[1], off, size}
	}
	if err := scan.Err(); err != nil {
		return nil, err
	}
	if len(idx) != 1024 {
		return nil, errors.New("incomplete geography asset index")
	}
	return idx, nil
}
func (g *packedGeography) read(name string) ([]byte, error) {
	file, hasPrefix := strings.CutPrefix(name, "geodata/")
	if !hasPrefix {
		return nil, fs.ErrNotExist
	}
	idx, err := g.index()
	if err != nil {
		return nil, err
	}
	q, ok := idx[file]
	if !ok {
		return nil, fs.ErrNotExist
	}
	f, err := g.fs.Open(q.part)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	seek, ok := f.(io.Seeker)
	if !ok {
		return nil, errors.New("geography asset is not seekable")
	}
	if _, err = seek.Seek(q.offset, io.SeekStart); err != nil {
		return nil, err
	}
	bytes := make([]byte, int(q.size))
	_, err = io.ReadFull(f, bytes)
	return bytes, err
}
func hasPackedGeography(files fs.FS) bool {
	_, err := fs.Stat(files, "index.tsv")
	return err == nil
}
