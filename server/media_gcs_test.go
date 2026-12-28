package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type gcsTransport func(*http.Request) (*http.Response, error)

func (f gcsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestGCSStore(t *testing.T) {
	ctx := t.Context()
	const key = "evidence/photo #1.jpg"
	const objectURL = "https://storage.googleapis.com/private-media/evidence/photo%20%231.jpg"
	t.Run("upload", func(t *testing.T) {
		store := gcsStore{bucket: "private-media", client: &http.Client{Transport: gcsTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodPut || req.URL.String() != objectURL ||
				req.ContentLength != 5 || req.Header.Get("Content-Type") != "image/jpeg" {
				t.Fatalf("unexpected upload request: %s %s %d %v", req.Method, req.URL, req.ContentLength, req.Header)
			}
			defer req.Body.Close()
			if body, err := io.ReadAll(req.Body); err != nil || string(body) != "photo" {
				t.Fatalf("upload body = %q, %v", body, err)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		})}}
		if err := store.put(ctx, key, "image/jpeg", strings.NewReader("photo"), 5); err != nil {
			t.Fatal(err)
		}
	})
	for _, status := range []int{http.StatusNoContent, http.StatusNotFound, http.StatusForbidden} {
		store := gcsStore{bucket: "private-media", client: &http.Client{Transport: gcsTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodDelete || req.URL.String() != objectURL {
				t.Fatalf("unexpected delete: %s %s", req.Method, req.URL)
			}
			return &http.Response{StatusCode: status, Body: http.NoBody}, nil
		})}}
		if err := store.remove(ctx, key); (err != nil) != (status == http.StatusForbidden) {
			t.Fatalf("delete returned %v for status %d", err, status)
		}
	}
	for _, tc := range []struct {
		name, method, byteRange string
		head                    bool
		status                  int
		contentRange, body      string
		contentLength           int64
		wantErr                 error
	}{
		{name: "metadata", method: http.MethodHead, head: true, status: http.StatusOK, contentLength: 5},
		{name: "range", method: http.MethodGet, byteRange: "bytes=0-1", status: http.StatusPartialContent, contentRange: "bytes 0-1/5", contentLength: 2, body: "ph"},
		{name: "range metadata", method: http.MethodGet, byteRange: "bytes=0-1", head: true, status: http.StatusPartialContent, contentRange: "bytes 0-1/5", contentLength: 2, body: "ph"},
		{name: "missing", method: http.MethodGet, status: http.StatusNotFound, wantErr: errObjectMissing},
		{name: "invalid range", method: http.MethodGet, byteRange: "bytes=8-", status: http.StatusRequestedRangeNotSatisfiable, wantErr: errObjectRange},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := gcsStore{bucket: "private-media", client: &http.Client{Transport: gcsTransport(func(req *http.Request) (*http.Response, error) {
				if req.Method != tc.method || req.URL.String() != objectURL || req.Header.Get("Range") != tc.byteRange {
					t.Fatalf("unexpected read request: %s %s %v", req.Method, req.URL, req.Header)
				}
				return &http.Response{
					StatusCode: tc.status, ContentLength: tc.contentLength,
					Header: http.Header{"Content-Range": {tc.contentRange}},
					Body:   io.NopCloser(strings.NewReader(tc.body)),
				}, nil
			})}}
			object, err := store.open(ctx, key, tc.byteRange, tc.head)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("open: got %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				return
			}
			defer object.body.Close()
			if object.length == nil || *object.length != tc.contentLength || object.contentRange != tc.contentRange {
				t.Fatalf("unexpected object metadata: %+v", object)
			}
			if body, err := io.ReadAll(object.body); err != nil || string(body) != tc.body {
				t.Fatalf("download body = %q, %v", body, err)
			}
		})
	}
}
