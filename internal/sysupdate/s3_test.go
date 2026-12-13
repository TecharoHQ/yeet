package sysupdate

import (
	"bytes"
	"context"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestS3ConditionalRequests(t *testing.T) {
	objects := map[string][]byte{}
	var caches []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			t.Error("missing AWS signature")
		}
		if !strings.HasPrefix(r.URL.Path, "/bucket/") {
			t.Errorf("path %s", r.URL.Path)
		}
		switch r.Method {
		case http.MethodPut:
			if r.Header.Get("If-None-Match") != "*" {
				t.Error("missing conditional create")
			}
			if _, ok := objects[r.URL.Path]; ok {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(412)
				fmt.Fprint(w, `<Error><Code>PreconditionFailed</Code></Error>`)
				return
			}
			b, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			objects[r.URL.Path] = b
			caches = append(caches, r.Header.Get("Cache-Control"))
			w.Header().Set("ETag", `"etag"`)
		case http.MethodGet:
			b, ok := objects[r.URL.Path]
			if !ok {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(404)
				fmt.Fprint(w, `<Error><Code>NoSuchKey</Code></Error>`)
				return
			}
			w.Write(b)
		case http.MethodDelete:
			delete(objects, r.URL.Path)
			w.WriteHeader(204)
		}
	}))
	defer server.Close()
	cert := filepath.Join(t.TempDir(), "ca.pem")
	os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600)
	t.Setenv("AWS_CA_BUNDLE", cert)
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_ENDPOINT_URL_S3", server.URL)
	t.Setenv("AWS_REGION", "auto")
	store, err := newS3Store(t.Context(), "bucket")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "image.raw")
	os.WriteFile(file, []byte("raw image payload"), 0600)
	sum, err := hashFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := uploadImage(t.Context(), store, "stable/image.raw", file, sum); err != nil {
			t.Fatal(err)
		}
	}
	if len(caches) != 1 || caches[0] != immutableCache {
		t.Fatalf("cache headers: %v", caches)
	}
	if !bytes.Equal(objects["/bucket/stable/image.raw"], []byte("raw image payload")) {
		t.Fatal("SDK changed uploaded bytes")
	}
	delete(objects, "/bucket/stable/image.raw")
	if _, err := getSmall(t.Context(), store, "stable/image.raw"); err == nil {
		t.Fatal("missing object accepted")
	}
}

func TestPublicVerification(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cache-Control") != "no-cache" {
			t.Error("missing revalidation request")
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "http://example.invalid/", 302)
			return
		}
		if r.URL.Path == "/missing" {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte("manifest"))
	}))
	defer server.Close()
	client := server.Client()
	for _, tt := range []struct {
		path, want string
		fail       bool
	}{{"/", "manifest", false}, {"/", "wrong", true}, {"/missing", "manifest", true}, {"/redirect", "manifest", true}} {
		err := checkPublicWithClient(context.Background(), client, server.URL+tt.path, []byte(tt.want))
		if (err != nil) != tt.fail {
			t.Errorf("%s: %v", tt.path, err)
		}
	}
}

func TestLockReleaseCannotOverwriteSuccessor(t *testing.T) {
	var body []byte
	exists := false
	failRelease := false
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		etag := `"` + digest(body) + `"`
		fail := func(status int, code string) {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(status)
			fmt.Fprintf(w, "<Error><Code>%s</Code></Error>", code)
		}
		if r.Method == http.MethodGet {
			if !exists {
				fail(404, "NoSuchKey")
				return
			}
			w.Header().Set("ETag", etag)
			w.Write(body)
			return
		}
		if r.Method != http.MethodPut {
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(405)
			return
		}
		if r.Header.Get("If-None-Match") == "*" && exists {
			fail(412, "PreconditionFailed")
			return
		}
		if match := r.Header.Get("If-Match"); match != "" && match != etag {
			fail(412, "PreconditionFailed")
			return
		}
		if r.Header.Get("If-None-Match") == "" && r.Header.Get("If-Match") == "" {
			t.Error("unconditional lock write")
		}
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		body = b
		exists = true
		if failRelease && len(b) == 0 {
			failRelease = false
			// The first release succeeded, but its response failed. A new publisher
			// acquires before the SDK retries the old request.
			body = []byte("successor")
			fail(500, "InternalError")
			return
		}
		w.Header().Set("ETag", `"`+digest(body)+`"`)
	}))
	defer server.Close()
	cert := filepath.Join(t.TempDir(), "ca.pem")
	os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600)
	t.Setenv("AWS_CA_BUNDLE", cert)
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_ENDPOINT_URL_S3", server.URL)
	t.Setenv("AWS_REGION", "auto")
	s, err := newS3Store(t.Context(), "bucket")
	if err != nil {
		t.Fatal(err)
	}
	if fresh, err := s.lock(t.Context(), "channel/.sysupdate.lock", "first"); err != nil || !fresh {
		t.Fatalf("first lock: %v %v", fresh, err)
	}
	if fresh, err := s.lock(t.Context(), "channel/.sysupdate.lock", "first"); err != nil || fresh {
		t.Fatalf("resume lock: %v %v", fresh, err)
	}
	if _, err := s.lock(t.Context(), "channel/.sysupdate.lock", "other"); err == nil {
		t.Fatal("accepted other owner")
	}
	failRelease = true
	if err := s.unlock(t.Context(), "channel/.sysupdate.lock", "first"); err == nil {
		t.Fatal("expected ambiguous release error")
	}
	if string(body) != "successor" {
		t.Fatalf("overwrote successor's lock: %q", body)
	}
	if err := s.unlock(t.Context(), "channel/.sysupdate.lock", "successor"); err != nil {
		t.Fatal(err)
	}
	if len(body) != 0 || !exists {
		t.Fatal("release must leave an empty persistent object")
	}
	if fresh, err := s.lock(t.Context(), "channel/.sysupdate.lock", "third"); err != nil || !fresh {
		t.Fatalf("claim released lock: %v %v", fresh, err)
	}
}
