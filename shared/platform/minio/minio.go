// Package minio wraps minio-go for private object storage with presigned access.
package minio

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"time"

	miniogo "github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/SandeepHemba/HRMS/shared/config"
)

type Client struct {
	mc         *miniogo.Client
	signer     *miniogo.Client // signs presigned URLs for the browser-facing host
	bucket     string
	presignTTL time.Duration
}

// New connects and ensures the (private) bucket exists.
func New(ctx context.Context, cfg config.MinIO) (*Client, error) {
	mc, err := miniogo.New(cfg.Endpoint, &miniogo.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("minio: new client: %w", err)
	}
	exists, err := mc.BucketExists(ctx, cfg.Bucket)
	if err != nil {
		return nil, fmt.Errorf("minio: bucket exists: %w", err)
	}
	if !exists {
		if err := mc.MakeBucket(ctx, cfg.Bucket, miniogo.MakeBucketOptions{}); err != nil {
			return nil, fmt.Errorf("minio: make bucket: %w", err)
		}
	}
	signer := mc
	if cfg.PublicEndpoint != "" && cfg.PublicEndpoint != cfg.Endpoint {
		// A fixed region means signing is purely local (no network call to the public host).
		signer, err = miniogo.New(cfg.PublicEndpoint, &miniogo.Options{
			Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
			Secure: cfg.PublicUseSSL,
			Region: "us-east-1",
		})
		if err != nil {
			return nil, fmt.Errorf("minio: new public signer: %w", err)
		}
	}
	return &Client{mc: mc, signer: signer, bucket: cfg.Bucket, presignTTL: cfg.PresignTTL}, nil
}

// Put stores an object. Buckets are never public; access is only via PresignGet.
func (c *Client) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	_, err := c.mc.PutObject(ctx, c.bucket, key, r, size, miniogo.PutObjectOptions{
		ContentType:          contentType,
		ServerSideEncryption: nil,
	})
	if err != nil {
		return fmt.Errorf("minio: put %s: %w", key, err)
	}
	return nil
}

func (c *Client) Remove(ctx context.Context, key string) error {
	if err := c.mc.RemoveObject(ctx, c.bucket, key, miniogo.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("minio: remove %s: %w", key, err)
	}
	return nil
}

// Get opens a stored object for reading.
func (c *Client) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	o, err := c.mc.GetObject(ctx, c.bucket, key, miniogo.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("minio: get %s: %w", key, err)
	}
	return o, nil
}

// PresignGet returns a short-lived download URL. filename sets Content-Disposition.
func (c *Client) PresignGet(ctx context.Context, key, filename string) (string, time.Time, error) {
	q := url.Values{}
	q.Set("response-content-disposition", fmt.Sprintf("attachment; filename=%q", filename))
	u, err := c.signer.PresignedGetObject(ctx, c.bucket, key, c.presignTTL, q)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("minio: presign %s: %w", key, err)
	}
	return u.String(), time.Now().Add(c.presignTTL), nil
}

func (c *Client) Healthy(ctx context.Context) bool {
	_, err := c.mc.BucketExists(ctx, c.bucket)
	return err == nil
}
