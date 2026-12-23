package backup

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"ezpanel/internal/store"
)

func TestS3BuildURL(t *testing.T) {
	t.Run("virtual-hosted-style", func(t *testing.T) {
		u, _ := url.Parse("https://oss-cn-hangzhou.aliyuncs.com")
		target := channelTarget{url: u}
		reqURL, host, canonical := target.s3BuildURL(s3Metadata{Bucket: "my-bucket", Region: "cn-hangzhou"}, "ezpanel/site 1.tar.gz", nil)
		if host != "my-bucket.oss-cn-hangzhou.aliyuncs.com" {
			t.Fatalf("unexpected host: %s", host)
		}
		if canonical != "/ezpanel/site%201.tar.gz" {
			t.Fatalf("unexpected canonical URI: %s", canonical)
		}
		if reqURL != "https://my-bucket.oss-cn-hangzhou.aliyuncs.com/ezpanel/site%201.tar.gz" {
			t.Fatalf("unexpected reqURL: %s", reqURL)
		}
	})

	t.Run("virtual-hosted-style-no-duplicate-bucket", func(t *testing.T) {
		u, _ := url.Parse("https://my-bucket.oss-cn-hangzhou.aliyuncs.com")
		target := channelTarget{url: u}
		_, host, _ := target.s3BuildURL(s3Metadata{Bucket: "my-bucket", Region: "cn-hangzhou"}, "a.tar.gz", nil)
		if host != "my-bucket.oss-cn-hangzhou.aliyuncs.com" {
			t.Fatalf("bucket should not be duplicated in host: %s", host)
		}
	})

	t.Run("path-style", func(t *testing.T) {
		u, _ := url.Parse("http://minio.local:9000")
		target := channelTarget{url: u}
		reqURL, host, canonical := target.s3BuildURL(s3Metadata{Bucket: "backups", Region: "us-east-1", PathStyle: true}, "db/test.sql.gz", url.Values{"uploads": {""}})
		if host != "minio.local:9000" {
			t.Fatalf("unexpected host: %s", host)
		}
		if canonical != "/backups/db/test.sql.gz" {
			t.Fatalf("unexpected canonical URI: %s", canonical)
		}
		if reqURL != "http://minio.local:9000/backups/db/test.sql.gz?uploads=" {
			t.Fatalf("unexpected reqURL: %s", reqURL)
		}
	})

	t.Run("ip-endpoint-falls-back-to-path-style", func(t *testing.T) {
		u, _ := url.Parse("http://192.168.1.10:9000")
		target := channelTarget{url: u}
		reqURL, host, canonical := target.s3BuildURL(s3Metadata{Bucket: "backups", Region: "us-east-1", PathStyle: false}, "a.tar.gz", nil)
		if host != "192.168.1.10:9000" || canonical != "/backups/a.tar.gz" || reqURL != "http://192.168.1.10:9000/backups/a.tar.gz" {
			t.Fatalf("expected IP endpoint to use path style, got host=%s canonical=%s url=%s", host, canonical, reqURL)
		}
	})

	t.Run("ipv6-endpoint-brackets-default-port", func(t *testing.T) {
		u, _ := url.Parse("https://[::1]")
		target := channelTarget{url: u}
		reqURL, host, canonical := target.s3BuildURL(s3Metadata{Bucket: "backups", Region: "us-east-1"}, "a.tar.gz", nil)
		if host != "[::1]" || canonical != "/backups/a.tar.gz" || reqURL != "https://[::1]/backups/a.tar.gz" {
			t.Fatalf("unexpected IPv6 result: host=%s canonical=%s url=%s", host, canonical, reqURL)
		}
	})
}

func TestS3LifecycleAndMultipart(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	uploads := map[string]map[int][]byte{}
	nextUpload := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKTEST/") || !strings.Contains(auth, "/ap-guangzhou/s3/aws4_request,") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<Error><Code>InvalidAccessKeyId</Code><Message>bad key</Message></Error>`))
			return
		}
		if r.Header.Get("x-amz-date") == "" || r.Header.Get("x-amz-content-sha256") == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		q := r.URL.Query()
		mu.Lock()
		defer mu.Unlock()

		// ListObjectsV2
		if r.Method == http.MethodGet && q.Get("list-type") == "2" {
			if r.URL.Path != "/test-bucket" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`<Error><Code>NoSuchBucket</Code><Message>no bucket</Message></Error>`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<ListBucketResult><Name>test-bucket</Name></ListBucketResult>`))
			return
		}

		// Initiate Multipart Upload
		if r.Method == http.MethodPost && q.Has("uploads") {
			nextUpload++
			uid := fmt.Sprintf("up-%d", nextUpload)
			uploads[uid] = map[int][]byte{}
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, `<InitiateMultipartUploadResult><UploadId>%s</UploadId></InitiateMultipartUploadResult>`, uid)
			return
		}

		// Upload Part
		if r.Method == http.MethodPut && q.Get("uploadId") != "" {
			uid := q.Get("uploadId")
			partNum, _ := strconv.Atoi(q.Get("partNumber"))
			body, _ := io.ReadAll(r.Body)
			uploads[uid][partNum] = body
			w.Header().Set("ETag", fmt.Sprintf(`"etag-%d"`, partNum))
			w.WriteHeader(http.StatusOK)
			return
		}

		// Complete Multipart Upload
		if r.Method == http.MethodPost && q.Get("uploadId") != "" {
			uid := q.Get("uploadId")
			var req struct {
				Parts []struct {
					PartNumber int    `xml:"PartNumber"`
					ETag       string `xml:"ETag"`
				} `xml:"Part"`
			}
			if err := xml.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var combined bytes.Buffer
			for _, p := range req.Parts {
				combined.Write(uploads[uid][p.PartNumber])
			}
			objects[r.URL.Path] = combined.Bytes()
			delete(uploads, uid)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<CompleteMultipartUploadResult><Key>` + strings.TrimPrefix(r.URL.Path, "/test-bucket/") + `</Key><ETag>test</ETag></CompleteMultipartUploadResult>`))
			return
		}

		// Abort Multipart Upload
		if r.Method == http.MethodDelete && q.Get("uploadId") != "" {
			delete(uploads, q.Get("uploadId"))
			w.WriteHeader(http.StatusNoContent)
			return
		}

		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = body
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			data, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`<Error><Code>NoSuchKey</Code><Message>missing</Message></Error>`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		case http.MethodDelete:
			delete(objects, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	storage := &channelStorage{webDAVClient: srv.Client()}
	target := channelTarget{
		backupChannel: backupChannel{
			Protocol:    "s3",
			Endpoint:    srv.URL,
			Username:    "AKTEST",
			Fingerprint: encodeS3Metadata(s3Metadata{Bucket: "test-bucket", Region: "ap-guangzhou", Prefix: "ezpanel", PathStyle: true}),
		},
		url:      u,
		password: "SKTEST-SECRET",
		storage:  storage,
	}

	ctx := context.Background()
	if err := target.test(ctx); err != nil {
		t.Fatalf("s3 test failed: %v", err)
	}

	// Single-part upload
	smallData := []byte("hello ezpanel s3 backup")
	if err := target.s3Upload(ctx, "site/small.tar.gz", bytes.NewReader(smallData)); err != nil {
		t.Fatalf("single upload failed: %v", err)
	}
	rc, err := target.s3Open(ctx, "site/small.tar.gz")
	if err != nil {
		t.Fatalf("open small failed: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, smallData) {
		t.Fatalf("small object mismatch: got %q", string(got))
	}

	// Single-part *os.File streaming upload (zero 16 MiB buffer allocation)
	tmpFile, err := os.CreateTemp(t.TempDir(), "s3-small-*.tar.gz")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	fileData := []byte("streamed local file backup payload")
	if _, err := tmpFile.Write(fileData); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	_, _ = tmpFile.Seek(0, io.SeekStart)
	if err := target.s3Upload(ctx, "site/file.tar.gz", tmpFile); err != nil {
		t.Fatalf("file upload failed: %v", err)
	}
	_ = tmpFile.Close()
	rc, err = target.s3Open(ctx, "site/file.tar.gz")
	if err != nil {
		t.Fatalf("open file failed: %v", err)
	}
	gotFile, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(gotFile, fileData) {
		t.Fatalf("file object mismatch: got %q", string(gotFile))
	}

	// Multi-part upload (override part size to 1024 bytes)
	oldPartSize := s3PartSize
	s3PartSize = 1024
	defer func() { s3PartSize = oldPartSize }()

	largeData := bytes.Repeat([]byte("0123456789abcdef"), 200) // 3200 bytes -> 4 parts (1024, 1024, 1024, 128)
	if err := target.s3Upload(ctx, "db/large.sql.gz", bytes.NewReader(largeData)); err != nil {
		t.Fatalf("multipart upload failed: %v", err)
	}
	rc, err = target.s3Open(ctx, "db/large.sql.gz")
	if err != nil {
		t.Fatalf("open large failed: %v", err)
	}
	gotLarge, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(gotLarge, largeData) {
		t.Fatalf("multipart object mismatch: got %d bytes, want %d", len(gotLarge), len(largeData))
	}

	// Delete and verify 404 wraps os.ErrNotExist
	if err := target.s3Delete(ctx, "site/small.tar.gz"); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	if _, err := target.s3Open(ctx, "site/small.tar.gz"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist after delete, got %v", err)
	}
	// Idempotent delete on missing object
	if err := target.s3Delete(ctx, "site/small.tar.gz"); err != nil {
		t.Fatalf("idempotent delete failed: %v", err)
	}
}

func TestS3DraftAndSecretPreservation(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x42}, 32))
	s := &channelStorage{key: key}
	prefix := "/ezpanel/backups/"

	target, err := s.draft(channelInput{
		Name:      "Aliyun OSS",
		Protocol:  "s3",
		Endpoint:  "https://oss-cn-hangzhou.aliyuncs.com/",
		Bucket:    "my-backup-bucket",
		Region:    "cn-hangzhou",
		Username:  "LTAI-test",
		Password:  "secret-123",
		Directory: &prefix,
		PathStyle: false,
		Enabled:   true,
	}, backupChannel{})
	if err != nil {
		t.Fatalf("draft failed: %v", err)
	}
	if target.Endpoint != "https://oss-cn-hangzhou.aliyuncs.com" {
		t.Fatalf("unexpected endpoint: %s", target.Endpoint)
	}
	view := target.backupChannel.view()
	if view.Bucket != "my-backup-bucket" || view.Region != "cn-hangzhou" || view.Directory != "ezpanel/backups" || view.PathStyle {
		t.Fatalf("unexpected view: %+v", view)
	}

	// Simulate editing without re-entering Secret Access Key
	enc, err := store.Encrypt(key, target.password)
	if err != nil {
		t.Fatalf("encrypt failed: %v", err)
	}
	old := target.backupChannel
	old.ID = "ch-1"
	old.Secret = enc

	updated, err := s.draft(channelInput{
		Name:      "Aliyun OSS Updated",
		Protocol:  "s3",
		Endpoint:  "https://oss-cn-hangzhou.aliyuncs.com",
		Bucket:    "my-backup-bucket",
		Region:    "cn-hangzhou",
		Username:  "LTAI-test",
		Password:  "",
		Directory: &prefix,
		PathStyle: true,
		Enabled:   true,
	}, old)
	if err != nil {
		t.Fatalf("draft edit failed: %v", err)
	}
	if updated.password != "secret-123" {
		t.Fatalf("expected preserved secret, got %q", updated.password)
	}
	if !updated.backupChannel.view().PathStyle {
		t.Fatalf("expected pathStyle to be updated to true")
	}
}

func TestS3CompleteNeedsConfirmedResult(t *testing.T) {
	const result = "<CompleteMultipartUploadResult><Key>backup/file</Key><ETag>etag</ETag></CompleteMultipartUploadResult>"
	for _, body := range []string{"", " ", "<html>proxy error</html>", result[:len(result)-1],
		result + "<second/>", strings.Replace(result, "backup/file", "wrong", 1), strings.Repeat(" ", 64<<10) + result} {
		if err := readS3Completion(strings.NewReader(body), "backup/file"); !errors.Is(err, errS3CompleteUnknown) {
			t.Fatalf("expected uncertain completion (%d bytes), got %v", len(body), err)
		}
	}
	upstreamErr := errors.New("upstream interrupted")
	body := io.MultiReader(strings.NewReader(result), iotest.ErrReader(upstreamErr))
	if err := readS3Completion(body, "backup/file"); !errors.Is(err, errS3CompleteUnknown) || !errors.Is(err, upstreamErr) {
		t.Fatalf("incomplete body read should retain the backup: %v", err)
	}
	if err := readS3Completion(strings.NewReader(" \n"+result+"\n"), "backup/file"); err != nil {
		t.Fatal(err)
	}
	serverErr := "<Error><Code>InvalidPart</Code><Message>missing part</Message></Error>"
	if err := readS3Completion(strings.NewReader(serverErr), "backup/file"); err == nil || errors.Is(err, errS3CompleteUnknown) {
		t.Fatalf("expected explicit S3 rejection, got %v", err)
	}
}

func TestS3PutFileDoesNotCloseCallerFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.CreateTemp(t.TempDir(), "backup-*.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("small-s3-backup-payload")
	if _, err := f.Write(content); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}

	target := channelTarget{
		backupChannel: backupChannel{
			Protocol:    "s3",
			Username:    "ak",
			Fingerprint: `{"bucket":"backups","region":"us-east-1","pathStyle":true}`,
		},
		url:      u,
		password: "sk",
		storage:  &channelStorage{webDAVClient: srv.Client()},
	}
	if err := target.s3PutFile(t.Context(), "site/small.tar.gz", f, int64(len(content))); err != nil {
		t.Fatalf("s3PutFile failed: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("caller file.Close() failed after s3PutFile (expected file to remain open): %v", err)
	}
}
