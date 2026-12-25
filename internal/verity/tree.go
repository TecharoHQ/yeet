// Package verity builds signed, discoverable GPT images without device access.
package verity

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/google/uuid"
)

const (
	block  = 4096
	fanout = block / sha256.Size
	margin = 5 * block // GPT header and 128 entries, rounded up on both ends
)

type digest = [sha256.Size]byte

func derive(domain string, input digest) digest {
	return sha256.Sum256(append([]byte("yeet-dm-verity-"+domain+"-v1\x00"), input[:]...))
}

func identifier(domain string, input digest) uuid.UUID {
	h := derive(domain, input)
	u := uuid.UUID(h[:16])
	u[6] = u[6]&15 | 0x80
	u[8] = u[8]&63 | 0x80
	return u
}

func header(n int64, salt digest, id uuid.UUID) []byte {
	b := make([]byte, block)
	copy(b, "verity\x00\x00")
	le := binary.LittleEndian
	le.PutUint32(b[8:], 1)
	le.PutUint32(b[12:], 1)
	copy(b[16:], id[:])
	copy(b[32:], "sha256")
	le.PutUint32(b[64:], block)
	le.PutUint32(b[68:], block)
	le.PutUint64(b[72:], uint64(n))
	le.PutUint16(b[80:], sha256.Size)
	copy(b[88:], salt[:])
	return b
}

// tree writes bottom-up into precomputed root-first offsets. Each level
// becomes the input for the next, so memory use is independent of image size.
func tree(src io.ReaderAt, dst io.WriterAt, n int64, salt digest) (digest, int64, error) {
	if n <= 0 {
		return digest{}, 0, fmt.Errorf("empty verity input")
	}
	var levels []int64
	total := int64(1) // superblock
	for count := n; count > 1; {
		count = (count + fanout - 1) / fanout
		levels = append(levels, count)
		total += count
	}
	start := margin + n*block
	end := start + total*block
	if _, err := dst.WriteAt(header(n, salt, identifier("superblock", salt)), start); err != nil {
		return digest{}, 0, err
	}
	var input [block + sha256.Size]byte
	copy(input[:], salt[:])
	read := func(offset int64) (digest, error) {
		if _, err := src.ReadAt(input[sha256.Size:], offset); err != nil {
			return digest{}, err
		}
		return sha256.Sum256(input[:]), nil
	}
	offset := int64(margin)
	next := end
	for _, count := range levels {
		next -= count * block
		for i := int64(0); i < count; i++ {
			var buf [block]byte
			for j := 0; j < fanout && n > 0; j++ {
				h, err := read(offset)
				if err != nil {
					return digest{}, 0, err
				}
				copy(buf[j*sha256.Size:], h[:])
				offset += block
				n--
			}
			if _, err := dst.WriteAt(buf[:], next+i*block); err != nil {
				return digest{}, 0, err
			}
		}
		offset, n = next, count
	}
	root, err := read(offset)
	return root, end, err
}

// compareAt replays serialization against the finished image without trusting
// any offsets or allocation sizes supplied by its GPT headers.
type compareAt struct{ io.ReaderAt }

func (c compareAt) WriteAt(p []byte, off int64) (int, error) {
	b := make([]byte, len(p))
	if _, err := c.ReadAt(b, off); err != nil {
		return 0, err
	}
	if !bytes.Equal(b, p) {
		return 0, fmt.Errorf("image mismatch at offset %d", off)
	}
	return len(p), nil
}
