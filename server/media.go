package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

var (
	errObjectMissing = errors.New("media object missing")
	errObjectRange   = errors.New("invalid media range")
)

type storedObject struct {
	body         io.ReadCloser
	length       *int64
	contentRange string
}

type objectStore interface {
	open(ctx context.Context, key, byteRange string, head bool) (storedObject, error)
	put(ctx context.Context, key, contentType string, body io.ReadSeeker, length int64) error
	remove(ctx context.Context, key string) error
}

// Only discard pending uploads after a permanent conflict observed under
// the job lock. An ambiguous commit or retryable failure must keep its key.
func (a *app) discardSupersededUpload(ctx context.Context, key string) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := a.objects.remove(cleanup, key); err != nil {
		slog.Warn("could not remove superseded upload", "key", key, "error", err)
	}
}

type s3Store struct {
	client *s3.Client
	bucket string
}

func configuredStore(ctx context.Context, local bool) (objectStore, error) {
	bucket := os.Getenv("REVE_MEDIA_BUCKET")
	if bucket == "" {
		if local {
			return nil, nil
		}
		return nil, errors.New("set REVE_MEDIA_BUCKET to a private media bucket")
	}
	switch os.Getenv("REVE_MEDIA_BACKEND") {
	case "gcs":
		return newGCSStore(ctx, bucket)
	case "", "s3":
		return newS3Store(ctx, bucket, local)
	default:
		return nil, errors.New("REVE_MEDIA_BACKEND must be s3 or gcs")
	}
}

func newS3Store(ctx context.Context, bucket string, local bool) (objectStore, error) {
	endpoint := os.Getenv("REVE_S3_ENDPOINT")
	if endpoint != "" {
		address, err := url.Parse(endpoint)
		if err != nil || address.Host == "" || address.User != nil || address.RawQuery != "" || address.Fragment != "" ||
			(address.Scheme != "https" && !(local && address.Scheme == "http")) {
			return nil, errors.New("REVE_S3_ENDPOINT must be an HTTPS service URL (local HTTP is available for development)")
		}
	}
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.Region == "" {
		return nil, errors.New("set AWS_REGION for the media bucket")
	}
	client := s3.NewFromConfig(cfg, func(options *s3.Options) {
		if endpoint != "" {
			options.BaseEndpoint = aws.String(endpoint)
			options.UsePathStyle = true
		}
	})
	return &s3Store{client, bucket}, nil
}

func (s *s3Store) open(ctx context.Context, key, byteRange string, head bool) (storedObject, error) {
	if head && byteRange == "" {
		result, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &s.bucket, Key: &key})
		if err != nil {
			return storedObject{}, classifyObjectError(err)
		}
		return storedObject{length: result.ContentLength}, nil
	}
	input := s3.GetObjectInput{Bucket: &s.bucket, Key: &key}
	if byteRange != "" {
		input.Range = &byteRange
	}
	result, err := s.client.GetObject(ctx, &input)
	if err != nil {
		return storedObject{}, classifyObjectError(err)
	}
	return storedObject{body: result.Body, length: result.ContentLength, contentRange: aws.ToString(result.ContentRange)}, nil
}

func (s *s3Store) put(ctx context.Context, key, contentType string, body io.ReadSeeker, length int64) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &s.bucket, Key: &key, ContentType: &contentType, Body: body, ContentLength: &length,
	})
	return err
}

func (s *s3Store) remove(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: &key})
	return err
}

func classifyObjectError(err error) error {
	var serviceError smithy.APIError
	if errors.As(err, &serviceError) {
		switch serviceError.ErrorCode() {
		case "NoSuchKey", "NotFound":
			return errObjectMissing
		case "InvalidRange":
			return errObjectRange
		}
	}
	return err
}

func copyMedia(w io.Writer, body io.Reader) {
	if _, err := io.Copy(w, body); err != nil {
		slog.Warn("media stream interrupted", "error", err)
	}
}
