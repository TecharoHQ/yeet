package verity

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/TecharoHQ/yeet/internal/verity/veritytest"
	"github.com/diskfs/go-diskfs/partition/gpt"
)

func options(t *testing.T) Options {
	t.Helper()
	veritytest.Identity(t)
	id, err := LoadIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return Options{Metadata: Metadata{"demo", "1.0.0", "amd64", "sysext"}, Identity: id}
}

func disk(t *testing.T) *os.File {
	f, err := os.CreateTemp(t.TempDir(), "disk*.raw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestImage(t *testing.T) {
	o := options(t)
	f := disk(t)
	src := bytes.Repeat([]byte("hello"), 1250)
	m, err := Build(f, bytes.NewReader(src), o)
	if err != nil {
		t.Fatal(err)
	}
	table, err := gpt.Read(f, 512, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if err := table.Verify(f, uint64(m.Size)); err != nil {
		t.Fatal(err)
	}
	if len(table.Partitions) != 3 {
		t.Fatal(table.Partitions)
	}
	for i, p := range table.Partitions {
		if !strings.EqualFold(p.GUID, m.Partitions[i].UUID) || p.Start*512 != uint64(m.Partitions[i].Offset) {
			t.Fatal(p)
		}
	}
	again, err := Build(disk(t), bytes.NewReader(src), o)
	if err != nil || again != m {
		t.Fatalf("non-reproducible: %v", err)
	}
	other := options(t)
	if err := m.Verify(f, other.Certificate); err == nil {
		t.Fatal("accepted untrusted signer")
	}
	for _, off := range []int64{512, margin, m.Partitions[1].Offset, m.Partitions[1].Offset + block, m.Partitions[2].Offset + 8, m.Size - 512} {
		var b [1]byte
		if _, err := f.ReadAt(b[:], off); err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteAt([]byte{b[0] ^ 1}, off); err != nil {
			t.Fatal(err)
		}
		bad := m
		h, err := checksum(f, 0, m.Size)
		if err != nil {
			t.Fatal(err)
		}
		bad.SHA256 = fmt.Sprintf("%x", h)
		if err := bad.Verify(f, o.Certificate); err == nil {
			t.Errorf("accepted corruption at %d", off)
		}
		if _, err := f.WriteAt(b[:], off); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Build(f, bytes.NewReader(nil), o); err == nil {
		t.Fatal("accepted empty input")
	}
	o.Goarch = "bad"
	if _, err := Build(f, bytes.NewReader(src), o); err == nil {
		t.Fatal("accepted unknown architecture")
	}
}

func TestVeritysetup(t *testing.T) {
	tool, err := exec.LookPath("veritysetup")
	if err != nil {
		if os.Getenv("YEET_REQUIRE_VERITYSETUP") != "" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	o := options(t)
	salt := sha256.Sum256([]byte("fixture"))
	o.Salt = &salt
	for _, size := range []int{53, block, block * 128, block * 129, block * 16385} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			dir := t.TempDir()
			data, hash := filepath.Join(dir, "data"), filepath.Join(dir, "hash")
			src := make([]byte, padded(int64(size)))
			for i := 0; i < size; i++ {
				src[i] = byte(i*37 + i/4096)
			}
			if err := os.WriteFile(data, src, 0600); err != nil {
				t.Fatal(err)
			}
			f := disk(t)
			m, err := Build(f, bytes.NewReader(src[:size]), o)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(tool, "format", "--format=1", "--hash=sha256", "--data-block-size=4096", "--hash-block-size=4096", "--salt="+m.Salt, "--uuid="+m.SuperblockUUID, fmt.Sprintf("--data-blocks=%d", m.DataBlocks), data, hash)
			out, err := cmd.CombinedOutput()
			if err != nil || !bytes.Contains(out, []byte(m.RootHash)) {
				t.Fatalf("%v: %s expected %s", err, out, m.RootHash)
			}
			expected, err := os.ReadFile(hash)
			if err != nil {
				t.Fatal(err)
			}
			p := m.Partitions[1]
			got, err := io.ReadAll(io.NewSectionReader(f, p.Offset, p.Size))
			if err != nil || !bytes.Equal(expected, got) {
				t.Fatalf("different superblock or tree (%d vs %d): %v", len(expected), len(got), err)
			}
			if err := os.WriteFile(hash, got, 0600); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(tool, "verify", data, hash, m.RootHash).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		})
	}
}

func TestSigningFailures(t *testing.T) {
	o := options(t)
	key := os.Getenv("YEET_VERITY_KEY")
	other := options(t)
	t.Setenv("YEET_VERITY_KEY", key)
	if _, err := LoadIdentity(); err == nil {
		t.Fatal("accepted a different private key")
	}
	o.Signer = other.Signer
	if _, err := o.sign("test"); err == nil {
		t.Fatal("accepted mismatched signer")
	}
	cert := *o.Certificate
	cert.NotAfter = cert.NotBefore
	if err := validateCert(&cert); err == nil {
		t.Fatal("accepted expired certificate")
	}
	if _, err := Build(disk(t), io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF)), o); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("input error: %v", err)
	}
}

func TestUnsignedReproducibility(t *testing.T) {
	src := bytes.Repeat([]byte("fixture"), 80000)
	var prior []byte
	for range 2 {
		f := disk(t)
		m, err := Build(f, bytes.NewReader(src), options(t))
		if err != nil {
			t.Fatal(err)
		}
		unsigned, err := io.ReadAll(io.NewSectionReader(f, 0, m.Partitions[2].Offset))
		if err != nil {
			t.Fatal(err)
		}
		if prior != nil && !bytes.Equal(unsigned, prior) {
			t.Fatal("signing identity changed unsigned bytes")
		}
		prior = unsigned
	}
}
