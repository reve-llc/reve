package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"golang.org/x/oauth2/google"
)

type gcsStore struct {
	client *http.Client
	bucket string
}

func newGCSStore(ctx context.Context, bucket string) (objectStore, error) {
	client, err := google.DefaultClient(context.WithoutCancel(ctx), "https://www.googleapis.com/auth/devstorage.read_write")
	if err != nil {
		return nil, errors.New("could not load Google application default credentials for media")
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &gcsStore{client: client, bucket: bucket}, nil
}

func (s *gcsStore) request(ctx context.Context, method, key string, body io.Reader) (*http.Request, error) {
	address := url.URL{Scheme: "https", Host: "storage.googleapis.com", Path: "/" + s.bucket + "/" + key}
	return http.NewRequestWithContext(ctx, method, address.String(), body)
}

func (s *gcsStore) open(ctx context.Context, key, byteRange string, head bool) (storedObject, error) {
	method := http.MethodGet
	if head && byteRange == "" {
		method = http.MethodHead
	}
	req, err := s.request(ctx, method, key, nil)
	if err != nil {
		return storedObject{}, err
	}
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	response, err := s.client.Do(req)
	if err != nil {
		return storedObject{}, err
	}
	if response.StatusCode == http.StatusOK || response.StatusCode == http.StatusPartialContent {
		object := storedObject{body: response.Body, contentRange: response.Header.Get("Content-Range")}
		if response.ContentLength >= 0 {
			object.length = &response.ContentLength
		}
		return object, nil
	}
	response.Body.Close()
	switch response.StatusCode {
	case http.StatusNotFound:
		return storedObject{}, errObjectMissing
	case http.StatusRequestedRangeNotSatisfiable:
		return storedObject{}, errObjectRange
	default:
		return storedObject{}, fmt.Errorf("Cloud Storage read returned HTTP %d", response.StatusCode)
	}
}

func (s *gcsStore) remove(ctx context.Context, key string) error {
	req, err := s.request(ctx, http.MethodDelete, key, nil)
	if err != nil {
		return err
	}
	response, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent && response.StatusCode != http.StatusNotFound {
		return fmt.Errorf("Cloud Storage deletion returned HTTP %d", response.StatusCode)
	}
	return nil
}

func (s *gcsStore) put(ctx context.Context, key, contentType string, body io.ReadSeeker, length int64) error {
	req, err := s.request(ctx, http.MethodPut, key, body)
	if err != nil {
		return err
	}
	req.ContentLength = length
	req.Header.Set("Content-Type", contentType)
	response, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Cloud Storage write returned HTTP %d", response.StatusCode)
	}
	return nil
}
