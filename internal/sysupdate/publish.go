package sysupdate

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const metadataCache = "no-cache, max-age=0, must-revalidate"
const immutableCache = "public, max-age=31536000, immutable"
const metadataLimit = 8 << 20

type PublishOptions struct {
	Release
	Destination        string `json:"destination"`
	SigningFingerprint string `json:"signingFingerprint"`
}
type Published struct {
	ChannelURL   string `json:"channelURL"`
	BootstrapURL string `json:"bootstrapURL"`
}

type publication struct {
	Token         string
	Destination   string
	Release       Release
	Fingerprint   string
	Prepared      bool
	ManifestHash  string
	SignatureHash string
	ConfextHash   string
	Images        map[string]string
	ApprovalHash  string
}

type publicCheck func(context.Context, string, []byte) error

// Publish merges the trusted remote channel and publishes a recoverable signed update.
func Publish(ctx context.Context, o PublishOptions) (Published, error) {
	bucket, _, err := parseDestination(o.Destination)
	if err != nil {
		return Published{}, err
	}
	store, err := newS3Store(ctx, bucket)
	if err != nil {
		return Published{}, err
	}
	return publish(ctx, o, store, checkPublic)
}

func publish(ctx context.Context, o PublishOptions, store objectStore, check publicCheck) (result Published, err error) {
	if err = validateChannel(o.Component, o.Goarch, o.BaseURL); err != nil {
		return result, err
	}
	_, prefix, e := parseDestination(o.Destination)
	if e != nil {
		return result, e
	}
	fingerprint, e := normalizeFingerprint(o.SigningFingerprint)
	if e != nil {
		return result, e
	}
	if o.ChannelDir == "" || o.ConfextPath == "" {
		return result, fmt.Errorf("channelDir and confextPath are required")
	}
	channelDir, e := filepath.Abs(o.ChannelDir)
	if e != nil {
		return result, e
	}
	o.ChannelDir = channelDir
	o.ConfextPath, e = filepath.Abs(o.ConfextPath)
	if e != nil {
		return result, e
	}
	localLock := filepath.Join(channelDir, ".sysupdate.lock")
	lock, e := os.OpenFile(localLock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return result, fmt.Errorf("channel is locked locally (%s): %w", localLock, e)
	}
	lock.Close()
	defer os.Remove(localLock)
	id := sha256.Sum256([]byte(o.Destination))
	txnDir := filepath.Join(channelDir, fmt.Sprintf(".publish-%x", id[:8]))
	if err = os.MkdirAll(txnDir, 0700); err != nil {
		return result, err
	}
	statePath := filepath.Join(txnDir, "transaction.json")
	var tx publication
	data, e := os.ReadFile(statePath)
	if errors.Is(e, os.ErrNotExist) {
		tx = publication{Token: rand.Text(), Destination: o.Destination, Release: o.Release, Fingerprint: fingerprint}
		if err = saveState(statePath, tx); err != nil {
			return result, err
		}
	} else if e != nil {
		return result, e
	} else if err = json.Unmarshal(data, &tx); err != nil {
		return result, fmt.Errorf("invalid recovery state: %w", err)
	}
	if tx.Destination != o.Destination || tx.Release != o.Release || tx.Fingerprint != fingerprint || tx.Token == "" {
		return result, fmt.Errorf("pending publication has different options; resume its original options first: %s", txnDir)
	}
	if err = syncDirectory(channelDir); err != nil {
		return result, err
	}
	if o.VerityImage != "" {
		prefix = path.Join(prefix, "verity")
	}
	channelKey := path.Join(prefix, o.Component, o.Goarch)
	lockKey := path.Join(channelKey, ".sysupdate.lock")
	acquired, e := store.lock(ctx, lockKey, tx.Token)
	if e != nil {
		return result, fmt.Errorf("channel is locked or lock acquisition failed at %s: %w", lockKey, e)
	}
	// Once prepared, preserve both the lock and transaction on any failure.
	defer func() {
		if err != nil && !tx.Prepared {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if releaseErr := store.unlock(cleanupCtx, lockKey, tx.Token); releaseErr == nil {
				_ = os.RemoveAll(txnDir)
			} else {
				err = errors.Join(err, fmt.Errorf("release channel lock: %w", releaseErr))
			}
		}
	}()
	manifestPath := filepath.Join(txnDir, "SHA256SUMS")
	signaturePath := manifestPath + ".gpg"
	bootstrapPath := filepath.Join(txnDir, "bootstrap.raw")
	if !tx.Prepared {
		if err = preparePublication(ctx, o, store, channelKey, txnDir, &tx); err != nil {
			return result, err
		}
		if err = saveState(statePath, tx); err != nil {
			return result, err
		}
	} else if acquired {
		// The previous publish may have completed just before a crash. Never replay an older transaction over a later release.
		for name, wantHash := range map[string]string{"SHA256SUMS": tx.ManifestHash, "SHA256SUMS.gpg": tx.SignatureHash} {
			b, readErr := getSmall(ctx, store, path.Join(channelKey, name))
			if readErr != nil || digest(b) != wantHash {
				_ = store.unlock(ctx, lockKey, tx.Token)
				return result, fmt.Errorf("publication lost its remote lock and remote metadata differs; inspect recovery state at %s", txnDir)
			}
		}
	}
	currentImages, e := o.selected()
	if e != nil {
		return result, e
	}
	if !maps.Equal(currentImages, tx.Images) {
		return result, fmt.Errorf("local images changed during a pending publication; restore the original channel before retrying: %s", txnDir)
	}
	currentBootstrap, e := hashFile(o.ConfextPath)
	if e != nil || currentBootstrap != tx.ConfextHash {
		return result, fmt.Errorf("local bootstrap changed during a pending publication; restore it before retrying: %s", txnDir)
	}
	manifest, e := os.ReadFile(manifestPath)
	if e != nil {
		return result, e
	}
	signature, e := os.ReadFile(signaturePath)
	if e != nil {
		return result, e
	}
	if digest(manifest) != tx.ManifestHash || digest(signature) != tx.SignatureHash {
		return result, fmt.Errorf("saved publication metadata changed: %s", txnDir)
	}
	entries, e := readManifest(manifest, o.Component, o.Goarch)
	if e != nil {
		return result, e
	}
	names := make([]string, 0, len(tx.Images))
	for name := range tx.Images {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if entries[name] != tx.Images[name] {
			return result, fmt.Errorf("saved image is absent from signed manifest: %s", name)
		}
		if err = uploadImage(ctx, store, path.Join(channelKey, name), filepath.Join(txnDir, name), tx.Images[name]); err != nil {
			return result, err
		}
	}
	if sum, e := hashFile(bootstrapPath); e != nil || sum != tx.ConfextHash {
		return result, fmt.Errorf("saved bootstrap changed: %s: %v", bootstrapPath, e)
	}
	bootstrapKey := path.Join(prefix, "bootstrap", o.Component, o.Goarch, o.Component+"-updates.raw")
	if o.VerityImage != "" {
		name := o.VerityImage + releaseSuffix + ".gpg"
		file := filepath.Join(txnDir, name)
		if sum, e := hashFile(file); e != nil || sum != tx.ApprovalHash {
			return result, fmt.Errorf("saved release signature changed")
		}
		if err = putFile(ctx, store, path.Join(channelKey, name), file, metadataCache, false); err != nil {
			return result, err
		}
	}
	if err = putFile(ctx, store, bootstrapKey, bootstrapPath, metadataCache, false); err != nil {
		return result, err
	}
	// The two metadata objects are not atomic. Readers fail closed during this interval.
	for _, item := range []struct {
		name string
		data []byte
	}{{"SHA256SUMS.gpg", signature}, {"SHA256SUMS", manifest}} {
		if err = store.put(ctx, path.Join(channelKey, item.name), bytes.NewReader(item.data), int64(len(item.data)), metadataCache, false); err != nil {
			return result, fmt.Errorf("publish %s (retry with the same options): %w", item.name, err)
		}
	}
	result = Published{ChannelURL: strings.TrimRight(o.BaseURL, "/") + "/" + o.Component + "/" + o.Goarch, BootstrapURL: strings.TrimRight(o.BaseURL, "/") + "/bootstrap/" + o.Component + "/" + o.Goarch + "/" + o.Component + "-updates.raw"}
	for _, item := range []struct {
		name string
		data []byte
	}{{"SHA256SUMS", manifest}, {"SHA256SUMS.gpg", signature}} {
		if err = check(ctx, result.ChannelURL+"/"+item.name, item.data); err != nil {
			return result, fmt.Errorf("public verification failed (retry with the same options): %w", err)
		}
	}
	if err = store.unlock(ctx, lockKey, tx.Token); err != nil {
		return result, fmt.Errorf("release remote lock: %w", err)
	}
	if err = os.RemoveAll(txnDir); err != nil {
		return result, fmt.Errorf("remove completed transaction: %w", err)
	}
	return result, nil
}

func preparePublication(ctx context.Context, o PublishOptions, s objectStore, channelKey, dir string, tx *publication) error {
	remote, err := getSmall(ctx, s, path.Join(channelKey, "SHA256SUMS"))
	sig, sigErr := getSmall(ctx, s, path.Join(channelKey, "SHA256SUMS.gpg"))
	entries := map[string]string{}
	switch {
	case errors.Is(err, errObjectMissing) && errors.Is(sigErr, errObjectMissing):
	case err != nil || sigErr != nil:
		return fmt.Errorf("read remote manifest pair: %w", errors.Join(err, sigErr))
	default:
		mp, sp := filepath.Join(dir, "remote.SHA256SUMS"), filepath.Join(dir, "remote.SHA256SUMS.gpg")
		if err = os.WriteFile(mp, remote, 0600); err != nil {
			return err
		}
		if err = os.WriteFile(sp, sig, 0600); err != nil {
			return err
		}
		if err = verify(ctx, tx.Fingerprint, mp, sp); err != nil {
			return fmt.Errorf("verify remote manifest: %w", err)
		}
		entries, err = readManifest(remote, o.Component, o.Goarch)
		if err != nil {
			return err
		}
	}
	local, err := o.selected()
	if err != nil {
		return err
	}
	if len(local) == 0 {
		return fmt.Errorf("channel contains no images")
	}
	approved, err := signedEntries(ctx, o.Release, tx.Fingerprint, dir)
	if err != nil {
		return err
	}
	for name, sum := range local {
		if approved[name] != sum {
			return fmt.Errorf("unsigned local artifact: %s", name)
		}
		if prior, ok := entries[name]; ok && prior != sum {
			return fmt.Errorf("immutable image conflict: %s", name)
		}
		if err = copySnapshot(filepath.Join(o.ChannelDir, name), filepath.Join(dir, name)); err != nil {
			return err
		}
		actual, e := hashFile(filepath.Join(dir, name))
		if e != nil {
			return e
		}
		if actual != sum {
			return fmt.Errorf("image changed while preparing publication: %s", name)
		}
		entries[name] = sum
	}
	if err = copySnapshot(o.ConfextPath, filepath.Join(dir, "bootstrap.raw")); err != nil {
		return err
	}
	tx.ConfextHash, err = hashFile(filepath.Join(dir, "bootstrap.raw"))
	if err != nil {
		return err
	}
	tx.Images = local
	if err = prepareGate(ctx, o, dir, tx); err != nil {
		return err
	}
	manifest := renderManifest(entries)
	mp, sp := filepath.Join(dir, "SHA256SUMS"), filepath.Join(dir, "SHA256SUMS.gpg")
	if err = os.WriteFile(mp, manifest, 0600); err != nil {
		return err
	}
	// An interrupted preparation may leave a signature; GPG must not prompt to overwrite it.
	if err = os.Remove(sp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err = sign(ctx, tx.Fingerprint, mp, sp); err != nil {
		return err
	}
	if err = verify(ctx, tx.Fingerprint, mp, sp); err != nil {
		return err
	}
	sig, err = os.ReadFile(sp)
	if err != nil {
		return err
	}
	if len(sig) == 0 {
		return fmt.Errorf("empty detached signature")
	}
	for _, filename := range []string{mp, sp} {
		f, err := os.OpenFile(filename, os.O_RDWR, 0)
		if err != nil {
			return err
		}
		err = errors.Join(f.Sync(), f.Close())
		if err != nil {
			return err
		}
	}
	if err := syncDirectory(dir); err != nil {
		return err
	}
	tx.ManifestHash = digest(manifest)
	tx.SignatureHash = digest(sig)
	tx.Prepared = true
	return nil
}

func digest(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }
func getSmall(ctx context.Context, s objectStore, key string) ([]byte, error) {
	r, err := s.get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, metadataLimit+1))
	if err != nil {
		return nil, err
	}
	if len(b) > metadataLimit {
		return nil, fmt.Errorf("metadata too large: %s", key)
	}
	return b, nil
}
func saveState(name string, tx publication) error {
	b, err := json.MarshalIndent(tx, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".state-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, name); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(name))
}
func syncDirectory(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	// Windows rejects FlushFileBuffers on this directory handle. Keep file
	// contents synced, but treat directory-entry durability as best effort.
	if runtime.GOOS == "windows" {
		return f.Close()
	}
	return errors.Join(f.Sync(), f.Close())
}
func copySnapshot(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("not a regular file: %s", src)
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	return errors.Join(err, out.Close())
}
func putFile(ctx context.Context, s objectStore, key, file, cache string, exclusive bool) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	return s.put(ctx, key, f, st.Size(), cache, exclusive)
}
func uploadImage(ctx context.Context, s objectStore, key, file, want string) error {
	actual, err := hashFile(file)
	if err != nil {
		return err
	}
	if actual != want {
		return fmt.Errorf("local image changed: %s", file)
	}
	err = putFile(ctx, s, key, file, immutableCache, true)
	if err == nil {
		return nil
	}
	// Check existing bytes after a conflict or an ambiguous network failure.
	r, getErr := s.get(ctx, key)
	if getErr != nil {
		return fmt.Errorf("upload image %s: %w", key, err)
	}
	defer r.Close()
	h := sha256.New()
	if _, e := io.Copy(h, r); e != nil {
		return e
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return fmt.Errorf("immutable remote image conflict: %s", key)
	}
	return nil
}
func checkPublic(ctx context.Context, url string, want []byte) error {
	return checkPublicWithClient(ctx, &http.Client{Timeout: 30 * time.Second}, url, want)
}
func checkPublicWithClient(ctx context.Context, client *http.Client, url string, want []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Cache-Control", "no-cache")
	copyClient := *client
	copyClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many redirects")
		}
		if req.URL.Scheme != "https" {
			return fmt.Errorf("public URL redirected away from HTTPS")
		}
		return nil
	}
	resp, err := copyClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned HTTP %d", url, resp.StatusCode)
	}
	got, err := io.ReadAll(io.LimitReader(resp.Body, int64(len(want))+1))
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("public bytes differ: %s", url)
	}
	return nil
}
