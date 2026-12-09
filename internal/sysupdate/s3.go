package sysupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

var (
	errObjectMissing = errors.New("object does not exist")
	errObjectExists  = errors.New("object already exists")
)

type objectStore interface {
	get(context.Context, string) (io.ReadCloser, error)
	put(context.Context, string, io.Reader, int64, string, bool) error
	lock(context.Context, string, string) (bool, error)
	unlock(context.Context, string, string) error
}

type s3Store struct {
	client *s3.Client
	bucket string
}

func parseDestination(raw string) (string, string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "s3" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || strings.ContainsAny(raw, "%?#") || !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*[a-z0-9]$`).MatchString(u.Host) {
		return "", "", fmt.Errorf("destination must be s3://bucket[/prefix]")
	}
	prefix := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), "/")
	if prefix != "" {
		for _, part := range strings.Split(prefix, "/") {
			if part == "." || part == ".." || !regexp.MustCompile(`^[A-Za-z0-9._-]+$`).MatchString(part) {
				return "", "", fmt.Errorf("invalid destination prefix")
			}
		}
	}
	return u.Host, prefix, nil
}

func newS3Store(ctx context.Context, bucket string) (objectStore, error) {
	region := os.Getenv("AWS_REGION")
	if region == "" {
		region = os.Getenv("AWS_DEFAULT_REGION")
	}
	if region == "" {
		region = "auto"
	}
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, err
	}
	endpoint := os.Getenv("AWS_ENDPOINT_URL_S3")
	if endpoint == "" {
		endpoint = os.Getenv("AWS_ENDPOINT_URL")
	}
	if endpoint == "" {
		endpoint = "https://t3.storage.dev"
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("S3 endpoint must be an HTTPS URL")
	}
	return &s3Store{client: s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = true
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
		o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
	}), bucket: bucket}, nil
}

func storeError(err error) error {
	var api smithy.APIError
	if errors.As(err, &api) {
		switch api.ErrorCode() {
		case "NoSuchKey", "NotFound":
			return fmt.Errorf("%w: %v", errObjectMissing, err)
		case "PreconditionFailed", "ConditionalRequestConflict":
			return fmt.Errorf("%w: %v", errObjectExists, err)
		}
	}
	return err
}
func (s *s3Store) get(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		return nil, storeError(err)
	}
	return out.Body, nil
}
func (s *s3Store) put(ctx context.Context, key string, body io.Reader, size int64, cache string, exclusive bool) error {
	in := &s3.PutObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key), Body: body, ContentLength: aws.Int64(size), CacheControl: aws.String(cache), ContentType: aws.String("application/octet-stream")}
	if exclusive {
		in.IfNoneMatch = aws.String("*")
	}
	_, err := s.client.PutObject(ctx, in)
	return storeError(err)
}

// lock uses a conditional create initially, then compare-and-swap for the
// persistent lock object. Empty content denotes an unlocked channel. Release
// never deletes the object: retries cannot delete a successor's lock.
func (s *s3Store) lock(ctx context.Context, key, token string) (bool, error) {
	err := s.put(ctx, key, strings.NewReader(token), int64(len(token)), metadataCache, true)
	if err == nil {
		return true, nil
	}
	body, etag, readErr := s.lockState(ctx, key)
	if readErr != nil {
		return false, errors.Join(err, readErr)
	}
	if string(body) == token {
		return false, nil
	}
	if len(body) != 0 {
		return false, fmt.Errorf("another publisher owns the channel lock")
	}
	err = s.swapLock(ctx, key, etag, token)
	if err == nil {
		return true, nil
	}
	body, _, readErr = s.lockState(ctx, key)
	if readErr == nil && string(body) == token {
		return true, nil
	}
	return false, err
}
func (s *s3Store) unlock(ctx context.Context, key, token string) error {
	body, etag, err := s.lockState(ctx, key)
	if err != nil {
		return err
	}
	if len(body) == 0 {
		return nil
	}
	if string(body) != token {
		return fmt.Errorf("channel lock belongs to another publisher")
	}
	err = s.swapLock(ctx, key, etag, "")
	if err == nil {
		return nil
	}
	// A lost response may mean release succeeded. Never retry against a new ETag.
	body, _, readErr := s.lockState(ctx, key)
	if readErr == nil && len(body) == 0 {
		return nil
	}
	return err
}
func (s *s3Store) lockState(ctx context.Context, key string) ([]byte, string, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		return nil, "", storeError(err)
	}
	defer out.Body.Close()
	body, err := io.ReadAll(io.LimitReader(out.Body, 1025))
	if err != nil {
		return nil, "", err
	}
	if len(body) > 1024 || out.ETag == nil || *out.ETag == "" {
		return nil, "", fmt.Errorf("invalid lock state")
	}
	return body, *out.ETag, nil
}
func (s *s3Store) swapLock(ctx context.Context, key, etag, token string) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key), Body: bytes.NewReader([]byte(token)), ContentLength: aws.Int64(int64(len(token))), CacheControl: aws.String(metadataCache), IfMatch: aws.String(etag)})
	return storeError(err)
}
