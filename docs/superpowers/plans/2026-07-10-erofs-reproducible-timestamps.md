# EROFS Reproducible Timestamps Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make `github.com/Xe/erofs` produce byte-for-byte reproducible images when `WithEpoch` is set, so yeet's `sysext`/`confext`/`portable` builds stop differing between passes.

**Architecture:** The non-determinism lives entirely in the erofs library, in two places: (1) the superblock `BuildTime` field is stamped from `time.Now()`, and (2) every inode's `Mtime`/`MtimeNsec` is copied from the staged file's on-disk `ModTime()`. Per the chosen design, `WithEpoch` becomes "this is THE timestamp": when set, all inode mtimes and the build time collapse to the epoch (on-disk `Mtime`/`nsec` deltas of `0`). yeet already passes `WithEpoch(internal.SourceEpoch())`, so it needs only a dependency bump — no logic change. A yeet-side fix alone is impossible: `BuildTime` is unreachable from callers.

**Tech Stack:** Go, `github.com/Xe/erofs` (separate module at `/home/xe/Code/Xe/erofs`), yeet (`/home/xe/Code/TecharoHQ/yeet`), GitHub Actions + diffoscope for the CI reproducibility gate.

**Why the library, not yeet:** The changed 4 bytes at file offset `0x46c` in `var/output/*.txt` are the superblock `BuildTime` field (`builder.go:963`, `time.Now().Unix() - b.epoch`). No caller controls `now`, so no amount of yeet-side mtime normalization can fix it. The many `Mtime`/`MtimeNsec` changes at `0x4c0`, `0x540`, `0x660`, … are per-inode times sourced from `info.ModTime()` (`builder.go:771-772`, `builder_compress.go:265-266`, `builder_chunk.go:106`). The superblock CRC at `0x404` changes because both land in block 0, which the checksum covers.

**Behavior note (surfaced, not hidden):** The builder writes _extended_ inodes only, storing `Mtime` relative to the epoch (`mt.Unix() - b.epoch`), while the reader interprets extended `i_mtime` as absolute (`inode.go:112`: `time.Unix(ei.Mtime, ei.MtimeNsec)`). After this change, on-disk `Mtime`/`nsec` are `0`, so `FS.Stat(...).ModTime()` reads back as `1970-01-01T00:00:00Z`, not the epoch. This is a pre-existing reader/writer inconsistency independent of reproducibility. It does not affect the goal (identical bytes). If read-back should instead equal the epoch, that is a separate follow-up (reconcile extended-inode absolute-vs-relative handling across `builder.go`, `inode.go:112`, `validate.go:194`) — out of scope here.

---

## File Structure

**erofs library** (`/home/xe/Code/Xe/erofs`):

- Modify: `builder.go` — add `epochSet` field, set it in `WithEpoch`, add `diskMtime` helper, apply it at the extended-inode write site, fix superblock `BuildTime`.
- Modify: `builder_compress.go` — apply `diskMtime` at the compressed-inode write site.
- Modify: `builder_chunk.go` — apply `diskMtime` at the chunked-inode write site.
- Create: `reproducible_test.go` — regression tests (package `erofs`).

**yeet** (`/home/xe/Code/TecharoHQ/yeet`):

- Modify: `go.mod` / `go.sum` — bump `github.com/Xe/erofs` to the new tag.
- No `.go` changes: `internal/mkportable/mkportable.go:225` already passes `erofs.WithEpoch(internal.SourceEpoch())`.

---

## Part 1 — Fix the erofs library

All Part 1 work happens in `/home/xe/Code/Xe/erofs`. This repo uses Conventional Commits (commitlint) and table-driven Go tests.

### Task 1: Clamp per-inode mtimes to the epoch (Bug 2)

**Files:**

- Create: `/home/xe/Code/Xe/erofs/reproducible_test.go`
- Modify: `/home/xe/Code/Xe/erofs/builder.go` (struct field near `epoch int64`; `WithEpoch` at :115-120; helper before `writeInode` at :758; write site at :764-772)
- Modify: `/home/xe/Code/Xe/erofs/builder_compress.go:257-268`
- Modify: `/home/xe/Code/Xe/erofs/builder_chunk.go:99-110`

- [ ] **Step 1: Write the failing test**

Create `/home/xe/Code/Xe/erofs/reproducible_test.go`:

```go
package erofs

import (
	"bytes"
	"testing"
	"testing/fstest"
	"time"
)

// buildWithEpoch builds an image from fsys pinned to epoch and returns the bytes.
func buildWithEpoch(t *testing.T, fsys fstest.MapFS, epoch time.Time) []byte {
	t.Helper()
	buf := newWriterAtBuffer(64 * 1024)
	b := NewBuilder(buf, WithBlockSize(12), WithEpoch(epoch))
	if err := b.AddFromFS(fsys); err != nil {
		t.Fatalf("AddFromFS: %v", err)
	}
	if err := b.Build(); err != nil {
		t.Fatalf("Build: %v", err)
	}
	return buf.Bytes()
}

// TestReproducibleIgnoresFileMtime proves that with WithEpoch set, the staged
// files' own modification times do not leak into the image: two builds whose
// only difference is per-file mtime must be byte-identical.
func TestReproducibleIgnoresFileMtime(t *testing.T) {
	epoch := time.Unix(1_700_000_000, 0)

	mk := func(mt time.Time) fstest.MapFS {
		return fstest.MapFS{
			"usr/bin/hello": &fstest.MapFile{Data: []byte("hi"), Mode: 0o755, ModTime: mt},
			"README.md":     &fstest.MapFile{Data: []byte("# hello\n"), Mode: 0o644, ModTime: mt},
		}
	}

	a := buildWithEpoch(t, mk(time.Unix(1_800_000_000, 111_222_333)), epoch)
	b := buildWithEpoch(t, mk(time.Unix(1_900_000_555, 999_888_777)), epoch)

	if !bytes.Equal(a, b) {
		t.Error("image bytes depend on staged file mtime; build is not reproducible")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd /home/xe/Code/Xe/erofs && go test -run TestReproducibleIgnoresFileMtime -v ./...`
Expected: FAIL — the two images differ because inode `Mtime`/`MtimeNsec` carry the distinct file mtimes.

- [ ] **Step 3: Add the `epochSet` field**

In `/home/xe/Code/Xe/erofs/builder.go`, the `Builder` struct begins with `epoch int64`. Add a flag directly under it:

```go
	epoch            int64
	epochSet         bool
```

- [ ] **Step 4: Set the flag in `WithEpoch`**

Replace `builder.go:115-120`:

```go
// WithEpoch sets the filesystem epoch timestamp. When set, all inode
// modification times and the superblock build time are pinned to this
// timestamp, making the image byte-for-byte reproducible.
func WithEpoch(t time.Time) BuildOption {
	return func(b *Builder) {
		b.epoch = t.Unix()
		b.epochSet = true
	}
}
```

- [ ] **Step 5: Add the `diskMtime` helper**

In `/home/xe/Code/Xe/erofs/builder.go`, immediately before `func (b *Builder) writeInode` (:758), add:

```go
// diskMtime returns the on-disk (mtime, mtime_nsec) fields for an inode.
// When an epoch is configured the timestamp is pinned to the epoch (on-disk
// delta 0, nsec 0) so builds are reproducible; otherwise the file's own
// modification time is used, stored relative to the epoch.
func (b *Builder) diskMtime(mt time.Time) (sec int64, nsec uint32) {
	if b.epochSet {
		return 0, 0
	}
	return mt.Unix() - b.epoch, uint32(mt.Nanosecond())
}
```

- [ ] **Step 6: Apply the helper at the extended-inode write site**

In `builder.go` replace the `ei := ondisk.InodeExtended{...}` block at :764-773 so the mtime fields come from the helper:

```go
	// Build the extended inode.
	mtSec, mtNsec := b.diskMtime(ino.mtime)
	ei := ondisk.InodeExtended{
		Format:    uint16(ondisk.InodeLayoutExtended) | uint16(ino.dataLayout)<<ondisk.IDataLayoutBit,
		Mode:      erofsModeFromFS(ino.mode),
		Size:      uint64(ino.size),
		U:         uint32(ino.startBlk),
		UID:       ino.uid,
		GID:       ino.gid,
		Mtime:     mtSec,
		MtimeNsec: mtNsec,
	}
```

- [ ] **Step 7: Apply the helper at the compressed-inode write site**

In `builder_compress.go` replace the `ei := ondisk.InodeExtended{...}` block at :257-268:

```go
	mtSec, mtNsec := b.diskMtime(ino.mtime)
	ei := ondisk.InodeExtended{
		Format:    uint16(ondisk.InodeLayoutExtended) | uint16(ondisk.InodeCompressedFull)<<ondisk.IDataLayoutBit,
		Mode:      erofsModeFromFS(ino.mode),
		Size:      uint64(ino.size),
		U:         uint32(len(cdata.blocks)), // blocks_lo = total physical blocks
		UID:       ino.uid,
		GID:       ino.gid,
		Mtime:     mtSec,
		MtimeNsec: mtNsec,
		NLink:     1,
		NB:        0, // extended inode: offset-6 is startblk_hi/blocks_hi, not nlink
	}
```

- [ ] **Step 8: Apply the helper at the chunked-inode write site**

In `builder_chunk.go` replace the `ei := ondisk.InodeExtended{...}` block at :99-110 (compact/chunk path has no per-inode nsec field, so discard it):

```go
	mtSec, _ := b.diskMtime(ino.mtime)
	ei := ondisk.InodeExtended{
		Format: uint16(ondisk.InodeLayoutExtended) | uint16(ino.dataLayout)<<ondisk.IDataLayoutBit,
		Mode:   erofsModeFromFS(ino.mode),
		Size:   uint64(ino.size),
		U:      uint32(chunkFormat),
		UID:    ino.uid,
		GID:    ino.gid,
		Mtime:  mtSec,
		NLink:  1,
		NB:     0, // extended inode: offset-6 is startblk_hi/blocks_hi, not nlink
		Ino:    uint32(ino.nid),
	}
```

- [ ] **Step 9: Run the test to verify it passes**

Run: `cd /home/xe/Code/Xe/erofs && go test -run TestReproducibleIgnoresFileMtime -v ./...`
Expected: PASS.

- [ ] **Step 10: Commit**

```bash
cd /home/xe/Code/Xe/erofs
git add builder.go builder_compress.go builder_chunk.go reproducible_test.go
git commit -m "fix(builder): pin inode mtimes to epoch for reproducible builds

When WithEpoch is set, all inode modification times collapse to the epoch
(on-disk delta 0, nsec 0) so staged file mtimes no longer leak into the image."
```

### Task 2: Make the superblock `BuildTime` deterministic (Bug 1)

**Files:**

- Modify: `/home/xe/Code/Xe/erofs/reproducible_test.go` (add a test)
- Modify: `/home/xe/Code/Xe/erofs/builder.go:953-967` (superblock literal)

- [ ] **Step 1: Write the failing test**

Append to `/home/xe/Code/Xe/erofs/reproducible_test.go` (and extend the import block with `"encoding/binary"`, `"io"`, and `"github.com/Xe/erofs/internal/ondisk"`):

```go
// TestReproducibleBuildTime proves the superblock build time is pinned to the
// epoch (on-disk BuildTime == 0) rather than stamped from the wall clock.
func TestReproducibleBuildTime(t *testing.T) {
	epoch := time.Unix(1_700_000_000, 0)
	buf := newWriterAtBuffer(64 * 1024)
	b := NewBuilder(buf, WithBlockSize(12), WithEpoch(epoch))
	if err := b.AddFromFS(fstest.MapFS{
		"README.md": &fstest.MapFile{Data: []byte("# hello\n"), Mode: 0o644, ModTime: epoch},
	}); err != nil {
		t.Fatalf("AddFromFS: %v", err)
	}
	if err := b.Build(); err != nil {
		t.Fatalf("Build: %v", err)
	}

	var sb ondisk.SuperBlock
	sr := io.NewSectionReader(bytes.NewReader(buf.Bytes()), ondisk.SuperOffset, ondisk.SuperBlockSize)
	if err := binary.Read(sr, binary.LittleEndian, &sb); err != nil {
		t.Fatalf("decode superblock: %v", err)
	}

	if sb.BuildTime != 0 {
		t.Errorf("superblock BuildTime = %d, want 0 (pinned to epoch)", sb.BuildTime)
	}
	if sb.Epoch != epoch.Unix() {
		t.Errorf("superblock Epoch = %d, want %d", sb.Epoch, epoch.Unix())
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd /home/xe/Code/Xe/erofs && go test -run TestReproducibleBuildTime -v ./...`
Expected: FAIL — `BuildTime = <time.Now()-epoch>` (a large non-zero number), want `0`.

- [ ] **Step 3: Fix the superblock `BuildTime`**

In `builder.go`, immediately before the `sb := ondisk.SuperBlock{...}` literal (:953), compute a deterministic build time, and reference it in the literal (replacing the `BuildTime: uint32(time.Now().Unix() - b.epoch),` line at :963):

```go
	buildTime := uint32(0)
	if !b.epochSet {
		buildTime = uint32(time.Now().Unix() - b.epoch)
	}

	sb := ondisk.SuperBlock{
		Magic:           ondisk.SuperMagic,
		FeatureCompat:   ondisk.FeatureCompatSBChksum | ondisk.FeatureCompatMtime,
		BlkSzBits:       b.blkSzBits,
		RootNID2B:       uint16(rootNID),
		Inos:            totalInodes,
		Epoch:           b.epoch,
		BlocksLo:        totalBlocks,
		MetaBlkAddr:     b.metaBlkAddr,
		FeatureIncompat: b.computeIncompatFeatures(),
		BuildTime:       buildTime,
		AvailComprAlgs:  b.computeComprAlgs(),
		ExtraDevices:    extraDevices,
		DevtSlotOff:     devtSlotOff,
	}
```

- [ ] **Step 4: Run the test to verify it passes**

Run: `cd /home/xe/Code/Xe/erofs && go test -run TestReproducibleBuildTime -v ./...`
Expected: PASS.

- [ ] **Step 5: Run the full erofs suite (no regressions)**

Run: `cd /home/xe/Code/Xe/erofs && go test ./...`
Expected: PASS. (Existing tests such as `TestBuilderRoundTrip` use `WithEpoch` with `staticFileInfo.mod == epoch`, so their mtimes were already the epoch; clamping to `0` keeps their assertions valid because they compare against epoch-derived values, not raw file mtimes. If any existing test asserts a non-epoch inode `ModTime`, update it to expect the pinned value and note it here.)

- [ ] **Step 6: Commit**

```bash
cd /home/xe/Code/Xe/erofs
git add builder.go reproducible_test.go
git commit -m "fix(builder): pin superblock build time to epoch

Stop stamping the superblock BuildTime from time.Now(); when WithEpoch is set
it is now 0 (built-at-epoch), which no caller could previously override."
```

### Task 3: Release the erofs library

**Files:** none (tagging only)

- [ ] **Step 1: Confirm a clean, green tree**

Run: `cd /home/xe/Code/Xe/erofs && go build ./... && go test ./... && git status`
Expected: build + tests PASS, working tree clean (all committed).

- [ ] **Step 2: Tag a new minor version**

The current release consumed by yeet is `v0.6.0`; this is a backward-compatible behavior fix, so cut `v0.7.0`:

```bash
cd /home/xe/Code/Xe/erofs
git tag v0.7.0
git push origin HEAD
git push origin v0.7.0
```

Expected: tag `v0.7.0` pushed. (If pushing to a proxy-backed module is not yet possible in this environment, skip the push and rely on the local `replace` directive in Task 4; record that the bump to `v0.7.0` is pending.)

---

## Part 2 — Bump yeet and verify reproducibility

All Part 2 work happens in `/home/xe/Code/TecharoHQ/yeet`.

### Task 4: Point yeet at the fixed erofs

**Files:**

- Modify: `/home/xe/Code/TecharoHQ/yeet/go.mod`, `/home/xe/Code/TecharoHQ/yeet/go.sum`

- [ ] **Step 1: Verify locally against the working tree first (replace directive)**

This proves the fix end-to-end without waiting on a published tag:

```bash
cd /home/xe/Code/TecharoHQ/yeet
go mod edit -replace github.com/Xe/erofs=/home/xe/Code/Xe/erofs
go mod tidy
go build ./...
```

Expected: builds cleanly. (`go mod tidy` also drops the stale `// indirect` marker on `github.com/Xe/erofs`, since `internal/mkportable/mkportable.go:16` imports it directly.)

- [ ] **Step 2: Run the reproducibility check locally**

Mirror `.github/workflows/reproducible-builds.yaml`: build twice and compare bytes. `cmp` is sufficient (diffoscope only formats the diff):

```bash
cd /home/xe/Code/TecharoHQ/yeet
rm -rf ./var/pass1 ./var/pass2 ./var/output
mkdir -p ./var/pass1 ./var/pass2 ./var/output
go run ./cmd/yeet --force-git-version 1.0.0 --package-dest-dir ./var/pass1
go run ./cmd/yeet --force-git-version 1.0.0 --package-dest-dir ./var/pass2
for f in ./var/pass1/*; do cmp "$f" "${f/pass1/pass2}" && echo "OK  $(basename "$f")"; done
```

Expected: every file prints `OK <name>` with no `cmp` "differ" output. Before the fix, the `sysext` `.raw` files differed; they must now be identical.

- [ ] **Step 3: Switch from the replace directive to the published tag**

Once `v0.7.0` is available (Task 3, Step 2):

```bash
cd /home/xe/Code/TecharoHQ/yeet
go mod edit -dropreplace github.com/Xe/erofs
go get github.com/Xe/erofs@v0.7.0
go mod tidy
go build ./...
```

Expected: `go.mod` shows `github.com/Xe/erofs v0.7.0` (no longer `// indirect`, no `replace`). If the tag is not yet published, leave the `replace` in place and mark this step blocked.

- [ ] **Step 4: Re-run the yeet test suite**

Run: `cd /home/xe/Code/TecharoHQ/yeet && npm test`
Expected: `generate` + `go test ./...` PASS, including `internal/mkportable` (`TestAllMethods`, `TestBuildError`).

- [ ] **Step 5: Commit**

```bash
cd /home/xe/Code/TecharoHQ/yeet
git add go.mod go.sum
git commit -m "fix(mkportable): bump Xe/erofs to v0.7.0 for reproducible sysext builds

erofs v0.7.0 pins inode mtimes and superblock build time to the epoch, so
two build passes now produce byte-identical images.

Assisted-by: Opus 4.8 via Claude Code"
```

### Task 5: Clean up stale reproducibility artifacts

**Files:**

- Delete: `/home/xe/Code/TecharoHQ/yeet/var/output/*.txt` (regenerated by CI; the working-tree copies capture the old, non-reproducible diff)

- [ ] **Step 1: Confirm `var/` is git-ignored**

Run: `cd /home/xe/Code/TecharoHQ/yeet && git check-ignore var/output/yeet_1.0.0_amd64_sysext.raw.txt && git status --porcelain var/`
Expected: the path prints (it is ignored per the `.gitignore` written at `mkportable.go:174`), and `git status` shows nothing tracked under `var/`. If ignored and untracked, deletion is local cleanup only — no commit needed.

- [ ] **Step 2: Remove the stale diff outputs**

Run: `cd /home/xe/Code/TecharoHQ/yeet && rm -rf ./var/pass1 ./var/pass2 ./var/output`
Expected: the old `*_sysext.raw.txt` diffs (which showed the timestamp deltas) are gone; CI regenerates empty diffs on the next run.

---

## Self-Review

**Spec coverage:**

- Bug 1 (superblock `BuildTime` from `time.Now()`) → Task 2. ✓
- Bug 2 (per-inode mtime from `info.ModTime()`, all three write sites) → Task 1, Steps 6–8. ✓
- Bug 3 (superblock CRC) → resolved transitively once Bugs 1 & 2 are fixed (both live in block 0); the reproducibility checks in Task 1 Step 1 and Task 4 Step 2 cover the whole image including the CRC. ✓
- yeet consumes the fix → Tasks 4–5. ✓
- "WithEpoch clamps all times" design decision → `diskMtime` returns `(0, 0)` when `epochSet`, and `BuildTime` is `0` when `epochSet`. ✓

**Placeholder scan:** No TBDs; every code step shows complete code; every command has an expected result. Two conditional blocked-states (tag not yet publishable) are called out explicitly with the fallback (`replace` directive), not left vague.

**Type consistency:** Helper is `diskMtime(mt time.Time) (sec int64, nsec uint32)`, called as `mtSec, mtNsec := b.diskMtime(ino.mtime)` (extended, compressed) and `mtSec, _ := b.diskMtime(ino.mtime)` (chunk). `ondisk.InodeExtended.Mtime` is `int64` and `.MtimeNsec` is `uint32` — matches the helper's return types. `epochSet bool` is set only in `WithEpoch` and read only in `diskMtime` and the `BuildTime` computation. Test helpers `newWriterAtBuffer`, `writerAtBuffer.Bytes()`, `Open`, `FS.Stat`, and constants `ondisk.SuperOffset` (1024) / `ondisk.SuperBlockSize` (144) all exist as referenced.
