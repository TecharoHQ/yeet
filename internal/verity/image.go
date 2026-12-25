package verity

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/TecharoHQ/yeet/internal/artifact"
	"github.com/diskfs/go-diskfs/partition/gpt"
	"github.com/google/uuid"
)

// DPS root, root-verity and root-verity-signature type GUIDs, in that order.
var types = map[string][3]string{
	"amd64":    {"4f68bce3-e8cd-4db1-96e7-fbcaf984b709", "2c7357ed-ebd2-46d9-aec1-23d437ec2bf5", "41092b05-9fc8-4523-994f-2def0408b176"},
	"386":      {"44479540-f297-41b2-9af7-d131d5f0458a", "d13c5d3b-b5d1-422a-b29f-9454fdc89d76", "5996fc05-109c-48de-808b-23fa0830b676"},
	"arm":      {"69dad710-2ce4-4e3c-b16c-21a1d49abed3", "7386cdf2-203c-47a9-a498-f2ecce45a2d6", "42b0455f-eb11-491d-98d3-56145ba9d037"},
	"arm64":    {"b921b045-1df0-41c3-af44-4c6f280d3fae", "df3300ce-d69f-4c92-978c-9bfb0f38d820", "6db69de6-29f4-4758-a7a5-962190f00ce3"},
	"loong64":  {"77055800-792c-4f94-b39a-98c91b762bb6", "f3393b22-e9af-4613-a948-9d3bfbd0c535", "5afb67eb-ecc8-4f85-ae8e-ac1e7c50e7d0"},
	"mips64":   {"d113af76-80ef-41b4-bdb6-0cff4d3d4a25", "579536f8-6a33-4055-a95a-df2d5e2c42a8", "43ce94d4-0f3d-4999-8250-b9deafd98e6e"},
	"mips64le": {"700bda43-7a34-4507-b179-eeb93d7a7ca3", "16b417f8-3e06-4f57-8dd2-9b5232f41aa6", "904e58ef-5c65-4a31-9c57-6af5fc7c5de7"},
	"ppc64":    {"912ade1d-a839-4913-8964-a10eee08fbd2", "9225a9a3-3c19-4d89-b4f6-eeff88f17631", "f5e2c20c-45b2-4ffa-bce9-2a60737e1aaf"},
	"ppc64le":  {"c31c45e6-3f39-412e-80fb-4809c4980599", "906bd944-4589-4aae-a4e4-dd983917446a", "d4a236e7-e873-4c07-bf1d-bf6cf7f1c3c6"},
	"riscv64":  {"72ec70a6-cf74-40e6-bd49-4bda08e8f224", "b6ed5582-440b-4209-b8da-5ff7c419ea3d", "efe0f087-ea8d-4469-821a-4c2a96a8386a"},
	"s390x":    {"5eead9a9-fe09-4a1e-a1d7-520d00531306", "b325bfbe-c7be-4ab8-8357-139e652d2f6b", "c80187a5-73a3-491a-901a-017c3fa953e9"},
}

const Suffix = ".manifest.json"

type Metadata struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Goarch  string `json:"goarch"`
	Class   string `json:"class"`
}

type Options struct {
	Metadata
	Identity
	// Salt overrides deterministic v1 derivation for compatibility vectors.
	Salt *[32]byte
}

type Partition struct {
	Type   string `json:"type"`
	UUID   string `json:"uuid"`
	Offset int64  `json:"offset"`
	Size   int64  `json:"size"`
}

type Manifest struct {
	Metadata
	Schema         int          `json:"schema"`
	SHA256         string       `json:"sha256"`
	Size           int64        `json:"size"`
	Algorithm      string       `json:"algorithm"`
	Format         int          `json:"format"`
	BlockSize      int          `json:"dataBlockSize"`
	HashBlockSize  int          `json:"hashBlockSize"`
	SuperblockUUID string       `json:"superblockUUID"`
	DataBlocks     int64        `json:"dataBlocks"`
	HashBlocks     int64        `json:"hashBlocks"`
	SaltPolicy     string       `json:"saltPolicy"`
	Salt           string       `json:"salt"`
	RootHash       string       `json:"rootHash"`
	Fingerprint    string       `json:"certificateFingerprint"`
	DiskUUID       string       `json:"diskUUID"`
	Partitions     [3]Partition `json:"partitions"`
}

func (m Metadata) Validate() error {
	if _, ok := types[m.Goarch]; !ok {
		return fmt.Errorf("unsupported GPT architecture %q", m.Goarch)
	}
	if m.Name == "" || m.Version == "" || (m.Class != "sysext" && m.Class != "confext" && m.Class != "portable") {
		return fmt.Errorf("invalid verity image metadata: %+v", m)
	}
	return nil
}

func padded(n int64) int64 { return (n + block - 1) / block * block }

func checksum(f *os.File, start, size int64) (digest, error) {
	h := sha256.New()
	if _, err := io.CopyN(h, io.NewSectionReader(f, start, size), size); err != nil {
		return digest{}, err
	}
	return digest(h.Sum(nil)), nil
}

// Build consumes a finalized filesystem and writes a complete disk to a
// caller-owned scratch file. Only expose the file after Build succeeds.
func Build(f *os.File, src io.Reader, o Options) (Manifest, error) {
	if err := o.Metadata.Validate(); err != nil {
		return Manifest{}, err
	}
	if err := f.Truncate(0); err != nil {
		return Manifest{}, err
	}
	if _, err := f.Seek(margin, 0); err != nil {
		return Manifest{}, err
	}
	h := sha256.New()
	out := io.MultiWriter(f, h)
	size, err := io.Copy(out, src)
	if err != nil {
		return Manifest{}, err
	}
	if size == 0 {
		return Manifest{}, fmt.Errorf("empty filesystem")
	}
	if pad := padded(size) - size; pad > 0 {
		if _, err = out.Write(make([]byte, pad)); err != nil {
			return Manifest{}, err
		}
		size += pad
	}
	salt, policy := derive("salt", digest(h.Sum(nil))), "v1"
	if o.Salt != nil {
		salt, policy = *o.Salt, "explicit"
	}
	root, end, err := tree(f, f, size/block, salt)
	if err != nil {
		return Manifest{}, err
	}
	rootHex := hex.EncodeToString(root[:])
	der, err := o.sign(rootHex)
	if err != nil {
		return Manifest{}, err
	}
	sig := signature{rootHex, der, fingerprint(o.Certificate)}
	b, err := json.Marshal(sig)
	if err != nil {
		return Manifest{}, err
	}
	if _, err = f.WriteAt(b, end); err != nil {
		return Manifest{}, err
	}
	m := layout(o.Metadata, size, end, padded(int64(len(b))), policy, salt, root, sig)
	if err = f.Truncate(m.Size); err != nil {
		return Manifest{}, err
	}
	if err = m.table().Write(f, m.Size); err != nil {
		return Manifest{}, err
	}
	sum, err := checksum(f, 0, m.Size)
	if err != nil {
		return Manifest{}, err
	}
	m.SHA256 = hex.EncodeToString(sum[:])
	return m, m.Verify(f, o.Certificate)
}

func layout(meta Metadata, size, end, sigSize int64, policy string, salt, root digest, sig signature) Manifest {
	t := types[meta.Goarch]
	return Manifest{
		Metadata: meta, Schema: 1, Size: end + sigSize + margin,
		Algorithm: "sha256", Format: 1, BlockSize: block, HashBlockSize: block,
		DataBlocks: size / block, HashBlocks: (end-margin-size)/block - 1, SuperblockUUID: identifier("superblock", salt).String(),
		SaltPolicy: policy, Salt: hex.EncodeToString(salt[:]), RootHash: hex.EncodeToString(root[:]), Fingerprint: sig.Fingerprint,
		DiskUUID: identifier("disk", root).String(),
		Partitions: [3]Partition{
			{t[0], uuid.UUID(root[:16]).String(), margin, size},
			{t[1], uuid.UUID(root[16:]).String(), margin + size, end - margin - size},
			{t[2], identifier("signature", root).String(), end, sigSize},
		}}
}

func (m Manifest) table() *gpt.Table {
	t := &gpt.Table{LogicalSectorSize: 512, PhysicalSectorSize: block, ProtectiveMBR: true, GUID: m.DiskUUID}
	for i, p := range m.Partitions {
		t.Partitions = append(t.Partitions, &gpt.Partition{
			Index: i + 1, Start: uint64(p.Offset / 512), End: uint64((p.Offset+p.Size)/512 - 1),
			Size: uint64(p.Size), GUID: p.UUID, Type: gpt.Type(p.Type),
			Name: []string{"root", "root-verity", "root-verity-sig"}[i],
		})
	}
	return t
}

type checkDisk struct{ *os.File }

func (d checkDisk) WriteAt(p []byte, off int64) (int, error) {
	return compareAt{d.File}.WriteAt(p, off)
}

// Verify checks the whole disk against the expected signer and manifest.
func (m Manifest) Verify(f *os.File, cert *x509.Certificate) error {
	if err := m.Metadata.Validate(); err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Size() != m.Size || m.DataBlocks < 1 || m.DataBlocks > m.Size/block {
		return fmt.Errorf("invalid image size")
	}
	size := m.DataBlocks * block
	data, err := checksum(f, margin, size)
	if err != nil {
		return err
	}
	salt := derive("salt", data)
	if m.SaltPolicy == "explicit" {
		b, err := hex.DecodeString(m.Salt)
		if err != nil || len(b) != len(salt) {
			return fmt.Errorf("invalid salt")
		}
		salt = digest(b)
	} else if m.SaltPolicy != "v1" {
		return fmt.Errorf("unknown salt policy")
	}
	root, end, err := tree(f, compareAt{f}, m.DataBlocks, salt)
	if err != nil {
		return err
	}
	n := m.Size - end - margin
	if n < block || n > 4<<20 || n%block != 0 {
		return fmt.Errorf("invalid signature partition size")
	}
	b := make([]byte, n)
	if _, err = f.ReadAt(b, end); err != nil {
		return err
	}
	var sig signature
	if err = json.Unmarshal(bytes.TrimRight(b, "\x00"), &sig); err != nil {
		return err
	}
	if sig.RootHash != hex.EncodeToString(root[:]) {
		return fmt.Errorf("wrong signed root hash")
	}
	if err = sig.verify(cert); err != nil {
		return err
	}
	expected := layout(m.Metadata, size, end, n, m.SaltPolicy, salt, root, sig)
	sum, err := checksum(f, 0, m.Size)
	if err != nil {
		return err
	}
	expected.SHA256 = hex.EncodeToString(sum[:])
	if expected != m {
		return fmt.Errorf("verity manifest mismatch")
	}
	return expected.table().Write(checkDisk{f}, m.Size)
}

// VerifyFile checks the adjacent manifest and disk with a pinned certificate.
func VerifyFile(path string, cert *x509.Certificate) (Manifest, error) {
	var m Manifest
	b, err := os.ReadFile(path + Suffix)
	if err != nil {
		return m, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&m); err != nil {
		return m, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return m, fmt.Errorf("trailing manifest data")
	}
	f, err := os.Open(path)
	if err != nil {
		return m, err
	}
	defer f.Close()
	return m, m.Verify(f, cert)
}

// BuildFile installs a verified disk and its manifest together.
func BuildFile(stage, dst string, src io.Reader, opts Options) error {
	path := filepath.Join(stage, "disk.raw")
	disk, err := os.Create(path)
	if err != nil {
		return err
	}
	m, err := Build(disk, src, opts)
	closeErr := disk.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(path+Suffix, append(data, '\n'), 0644); err != nil {
		return err
	}
	return artifact.Install(stage, []artifact.File{
		{Source: path + Suffix, Destination: dst + Suffix},
		{Source: path, Destination: dst},
	})
}
