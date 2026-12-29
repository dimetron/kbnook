package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/dimetron/kbnook/internal/notebook"
)

// S3Config says where and how to reach a bucket.
type S3Config struct {
	Bucket string
	// Prefix is prepended to every key, so several deployments can share a
	// bucket. Empty, or a path ending in "/".
	Prefix string
	// Endpoint is the service URL, e.g. "http://minio:9000". Empty means
	// AWS S3.
	Endpoint string
	Region   string
	// Static credentials. When AccessKey is empty the client uses the
	// ambient AWS identity: the shared credentials file, then the
	// container, pod or instance role.
	AccessKey, SecretKey, SessionToken string
}

// S3 stores each object in an S3-compatible bucket. An object's version is
// its ETag, and conditional writes use the service's If-Match and
// If-None-Match support, so any number of servers can share one bucket
// without losing updates.
type S3 struct {
	client *minio.Client
	bucket string
	prefix string
}

// OpenS3 returns a store on the configured bucket after checking that the
// bucket is reachable.
func OpenS3(ctx context.Context, cfg S3Config) (*S3, error) {
	endpoint, secure := "s3.amazonaws.com", true
	if cfg.Endpoint != "" {
		u, err := url.Parse(cfg.Endpoint)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("open s3: endpoint %q is not a URL like http://host:9000", cfg.Endpoint)
		}
		endpoint, secure = u.Host, u.Scheme == "https"
	}
	creds := credentials.NewChainCredentials([]credentials.Provider{
		&credentials.FileAWSCredentials{},
		&credentials.IAM{},
	})
	if cfg.AccessKey != "" {
		creds = credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, cfg.SessionToken)
	}
	client, err := minio.New(endpoint, &minio.Options{Creds: creds, Secure: secure, Region: cfg.Region})
	if err != nil {
		return nil, fmt.Errorf("open s3: %w", err)
	}
	ok, err := client.BucketExists(ctx, cfg.Bucket)
	if err != nil {
		return nil, fmt.Errorf("open s3 bucket %q: %w", cfg.Bucket, err)
	}
	if !ok {
		return nil, fmt.Errorf("open s3 bucket %q: bucket does not exist", cfg.Bucket)
	}
	return &S3{client: client, bucket: cfg.Bucket, prefix: cfg.Prefix}, nil
}

// Get implements notebook.Store.
//
// A read takes two requests: a Stat, then the body, and the client
// conditions the body on the ETag the Stat reported. Another writer that
// replaces the object between the two makes the body read fail with 412.
// That is a change, not a failure: Get starts again from a fresh Stat, so a
// caller always gets one object's content and the version that content has,
// even while the object is being replaced under it.
func (s *S3) Get(ctx context.Context, key string) ([]byte, string, error) {
	const attempts = 4
	for attempt := 1; ; attempt++ {
		data, version, err := s.get(ctx, key)
		if err == nil || attempt == attempts || !replacedWhileReading(err) {
			return data, version, err
		}
	}
}

// replacedWhileReading reports whether err is the 412 a body read gets when
// the object changed after the Stat that preceded it.
func replacedWhileReading(err error) bool {
	var resp minio.ErrorResponse
	return errors.As(err, &resp) && resp.StatusCode == http.StatusPreconditionFailed
}

// get reads key once: a Stat for the version, then the body.
func (s *S3) get(ctx context.Context, key string) ([]byte, string, error) {
	obj, err := s.client.GetObject(ctx, s.bucket, s.prefix+key, minio.GetObjectOptions{})
	if err != nil {
		return nil, "", fmt.Errorf("get %q: %w", key, err)
	}
	defer obj.Close() // read-only; a close error loses nothing
	// Stat makes the request, so a missing object shows here, before the body.
	var data []byte
	info, err := obj.Stat()
	if err == nil {
		data, err = io.ReadAll(obj)
	}
	if err != nil {
		if minio.ToErrorResponse(err).StatusCode == http.StatusNotFound {
			return nil, "", fmt.Errorf("get %q: %w", key, notebook.ErrNotFound)
		}
		return nil, "", fmt.Errorf("get %q: %w", key, err)
	}
	return data, info.ETag, nil
}

// Put implements notebook.Store.
func (s *S3) Put(ctx context.Context, key string, data []byte, cond notebook.Cond) (string, error) {
	opts := minio.PutObjectOptions{ContentType: contentType(key)}
	switch {
	case cond.Absent:
		opts.SetMatchETagExcept("*")
	case cond.Version != "":
		opts.SetMatchETag(cond.Version)
	}
	info, err := s.client.PutObject(ctx, s.bucket, s.prefix+key, bytes.NewReader(data), int64(len(data)), opts)
	if err != nil {
		switch minio.ToErrorResponse(err).StatusCode {
		// 412: the condition is false. 409: a concurrent write to the same
		// key is in flight. 404: If-Match on an object that is gone.
		case http.StatusPreconditionFailed, http.StatusConflict, http.StatusNotFound:
			if cond != (notebook.Cond{}) {
				return "", fmt.Errorf("put %q: %w", key, notebook.ErrConflict)
			}
		}
		return "", fmt.Errorf("put %q: %w", key, err)
	}
	return info.ETag, nil
}

func contentType(key string) string {
	if strings.HasSuffix(key, ".json") {
		return "application/json"
	}
	return "text/markdown; charset=utf-8"
}

// Delete implements notebook.Store.
func (s *S3) Delete(ctx context.Context, key string) error {
	if err := s.client.RemoveObject(ctx, s.bucket, s.prefix+key, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("delete %q: %w", key, err)
	}
	return nil
}

// List implements notebook.Store.
func (s *S3) List(ctx context.Context, prefix string) ([]notebook.Object, error) {
	// Cancelling stops the listing goroutine if we return early.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var objects []notebook.Object
	for obj := range s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: s.prefix + prefix, Recursive: true}) {
		if obj.Err != nil {
			return nil, fmt.Errorf("list %q: %w", prefix, obj.Err)
		}
		objects = append(objects, notebook.Object{Key: strings.TrimPrefix(obj.Key, s.prefix), Version: obj.ETag})
	}
	return objects, nil
}
