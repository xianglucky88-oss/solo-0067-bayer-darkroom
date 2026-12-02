package workbench

import (
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"io"
)

// streamPNG writes a PNG image scanline by scanline. It never holds the full
// image: callers feed one raw scanline at a time and the compressed stream is
// framed into IDAT chunks straight to the destination.
type streamPNG struct {
	dst    io.Writer
	chunk  *idatChunker
	zw     *zlib.Writer
	width  int
	height int
	bpp    int // bytes per pixel for filter predictors
	stride int // raw bytes per scanline
	prev   []byte
	cur    []byte
	closed bool
}

type idatChunker struct {
	dst  io.Writer
	buf  []byte
	size int
}

func newIDATChunker(dst io.Writer, size int) *idatChunker {
	if size <= 0 {
		size = 1 << 20
	}
	return &idatChunker{dst: dst, size: size}
}

func (c *idatChunker) Write(p []byte) (int, error) {
	c.buf = append(c.buf, p...)
	for len(c.buf) >= c.size {
		if err := writePNGChunk(c.dst, "IDAT", c.buf[:c.size]); err != nil {
			return 0, err
		}
		c.buf = append([]byte(nil), c.buf[c.size:]...)
	}
	return len(p), nil
}

func (c *idatChunker) flush() error {
	if len(c.buf) > 0 {
		return writePNGChunk(c.dst, "IDAT", c.buf)
	}
	return nil
}

func writePNGChunk(w io.Writer, typ string, data []byte) error {
	var head [8]byte
	binary.BigEndian.PutUint32(head[:4], uint32(len(data)))
	copy(head[4:], typ)
	if _, err := w.Write(head[:]); err != nil {
		return err
	}
	if len(data) > 0 {
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	crc := crc32.NewIEEE()
	crc.Write([]byte(typ))
	crc.Write(data)
	var tail [4]byte
	binary.BigEndian.PutUint32(tail[:], crc.Sum32())
	_, err := w.Write(tail[:])
	return err
}

// newStreamPNG starts a PNG. bitDepth is 8 or 16; colorType is 0 (gray) or
// 6 (RGBA).
func newStreamPNG(dst io.Writer, width, height, bitDepth, colorType int) (*streamPNG, error) {
	if _, err := dst.Write([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}); err != nil {
		return nil, err
	}
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:4], uint32(width))
	binary.BigEndian.PutUint32(ihdr[4:8], uint32(height))
	ihdr[8] = byte(bitDepth)
	ihdr[9] = byte(colorType)
	ihdr[10] = 0 // compression
	ihdr[11] = 0 // filter
	ihdr[12] = 0 // interlace
	if err := writePNGChunk(dst, "IHDR", ihdr[:]); err != nil {
		return nil, err
	}
	channels := 1
	bytesPerSample := 1
	if colorType == 6 {
		channels = 4
	}
	if bitDepth == 16 {
		bytesPerSample = 2
	}
	bpp := channels * bytesPerSample
	stride := width * bpp
	chunker := newIDATChunker(dst, 1<<20)
	zw, err := zlib.NewWriterLevel(chunker, zlib.BestSpeed)
	if err != nil {
		return nil, err
	}
	return &streamPNG{
		dst: dst, chunk: chunker, zw: zw,
		width: width, height: height, bpp: bpp, stride: stride,
		prev: make([]byte, stride),
		cur:  make([]byte, stride+1),
	}, nil
}

// WriteRow encodes one raw scanline (length must equal stride).
func (p *streamPNG) WriteRow(raw []byte) error {
	if len(raw) != p.stride {
		return io.ErrShortWrite
	}
	ft, filtered := chooseFilter(raw, p.prev, p.bpp)
	p.cur[0] = byte(ft)
	copy(p.cur[1:], filtered)
	if _, err := p.zw.Write(p.cur); err != nil {
		return err
	}
	copy(p.prev, raw)
	return nil
}

func (p *streamPNG) Close() error {
	if p.closed {
		return nil
	}
	p.closed = true
	if err := p.zw.Close(); err != nil {
		return err
	}
	if err := p.chunk.flush(); err != nil {
		return err
	}
	return writePNGChunk(p.dst, "IEND", nil)
}

// chooseFilter picks the PNG filter whose filtered bytes have the smallest
// signed-absolute sum (a standard cheap adaptive heuristic).
func chooseFilter(raw, prev []byte, bpp int) (int, []byte) {
	n := len(raw)
	bestFT := 0
	bestOut := raw
	bestCost := filterCostNone(raw)
	// Sub
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		a := byte(0)
		if i >= bpp {
			a = raw[i-bpp]
		}
		out[i] = raw[i] - a
	}
	if c := signedAbsSum(out); c < bestCost {
		bestCost, bestFT, bestOut = c, 1, out
	}
	// Up
	outUp := make([]byte, n)
	for i := 0; i < n; i++ {
		outUp[i] = raw[i] - prev[i]
	}
	if c := signedAbsSum(outUp); c < bestCost {
		bestCost, bestFT, bestOut = c, 2, outUp
	}
	// Average
	outAvg := make([]byte, n)
	for i := 0; i < n; i++ {
		a := byte(0)
		if i >= bpp {
			a = raw[i-bpp]
		}
		outAvg[i] = raw[i] - byte((int(a)+int(prev[i]))/2)
	}
	if c := signedAbsSum(outAvg); c < bestCost {
		bestCost, bestFT, bestOut = c, 3, outAvg
	}
	// Paeth
	outPa := make([]byte, n)
	for i := 0; i < n; i++ {
		var a, c byte
		if i >= bpp {
			a = raw[i-bpp]
			c = prev[i-bpp]
		}
		b := prev[i]
		pr := paethPred(int(a), int(b), int(c))
		outPa[i] = raw[i] - byte(pr)
	}
	if c := signedAbsSum(outPa); c < bestCost {
		bestFT, bestOut = 4, outPa
	}
	return bestFT, bestOut
}

func filterCostNone(raw []byte) int { return signedAbsSum(raw) }

func signedAbsSum(b []byte) int {
	s := 0
	for _, v := range b {
		if v < 128 {
			s += int(v)
		} else {
			s += 256 - int(v)
		}
	}
	return s
}

func paethPred(a, b, c int) int {
	p := a + b - c
	pa, pb, pc := absInt(p-a), absInt(p-b), absInt(p-c)
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
