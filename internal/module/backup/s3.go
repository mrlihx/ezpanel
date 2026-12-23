package backup

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"ezpanel/internal/localize"

	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	s3DefaultRegion     = "us-east-1"
	s3EmptyPayloadHash  = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	s3MultipartPartSize = 16 << 20 // 16 MiB per multipart chunk
)

// s3PartSize 可在测试中覆盖以验证分片上传逻辑。
var s3PartSize = s3MultipartPartSize

type s3Metadata struct {
	Bucket    string `json:"bucket"`
	Region    string `json:"region"`
	Prefix    string `json:"prefix,omitempty"`
	PathStyle bool   `json:"pathStyle,omitempty"`
}

func parseS3Metadata(raw string) s3Metadata {
	var meta s3Metadata
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &meta)
	}
	if strings.TrimSpace(meta.Region) == "" {
		meta.Region = s3DefaultRegion
	}
	return meta
}

func encodeS3Metadata(meta s3Metadata) string {
	data, _ := json.Marshal(meta)
	return string(data)
}

func normalizeS3Bucket(raw string) (string, error) {
	bucket := strings.TrimSpace(raw)
	if bucket == "" || len(bucket) > 63 {
		return "", localize.Error("backup.s3.bucket_length")
	}
	if strings.Contains(bucket, "..") || strings.HasPrefix(bucket, ".") || strings.HasSuffix(bucket, ".") || strings.HasPrefix(bucket, "-") || strings.HasSuffix(bucket, "-") {
		return "", localize.Error("backup.s3.bucket_format")
	}
	for _, r := range bucket {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.') {
			return "", localize.Error("backup.s3.bucket_chars")
		}
	}
	return bucket, nil
}

func normalizeS3Prefix(raw string) (string, error) {
	prefix := strings.TrimSpace(raw)
	prefix = strings.Trim(prefix, "/")
	if prefix == "" {
		return "", nil
	}
	if len(prefix) > 1024 || strings.Contains(prefix, "\\") || strings.IndexFunc(prefix, unicode.IsControl) >= 0 {
		return "", localize.Error("backup.s3.prefix_format")
	}
	cleaned := path.Clean(prefix)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", localize.Error("backup.s3.prefix_parent")
	}
	return strings.Trim(cleaned, "/"), nil
}

func normalizeS3Region(raw string) (string, error) {
	region := strings.TrimSpace(raw)
	if region == "" {
		return s3DefaultRegion, nil
	}
	if len(region) > 64 || strings.IndexFunc(region, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_')
	}) >= 0 {
		return "", localize.Error("backup.s3.region_format")
	}
	return region, nil
}

func (target channelTarget) s3Config() s3Metadata {
	return parseS3Metadata(target.Fingerprint)
}

func (target channelTarget) s3Client() *http.Client {
	if target.storage != nil && target.storage.webDAVClient != nil {
		return target.storage.webDAVClient
	}
	return webDAVClient
}

func s3ObjectKey(prefix, key string) string {
	prefix = strings.Trim(prefix, "/")
	key = strings.TrimLeft(key, "/")
	if prefix == "" {
		return key
	}
	if key == "" {
		return prefix
	}
	return prefix + "/" + key
}

// s3BuildURL 按 Path-Style 或 Virtual-Hosted-Style 构造请求 URL 与规范路径。
func (target channelTarget) s3BuildURL(meta s3Metadata, objectKey string, query url.Values) (reqURL string, hostHeader string, canonicalURI string) {
	base := *target.url
	hostname := base.Hostname()
	port := base.Port()

	// IP 地址无法使用虚拟主机风格（bucket.1.2.3.4），自动回退到 Path-Style。
	usePathStyle := meta.PathStyle || net.ParseIP(hostname) != nil

	var rawPath string
	if usePathStyle {
		if objectKey == "" {
			rawPath = "/" + meta.Bucket
		} else {
			rawPath = "/" + meta.Bucket + "/" + strings.TrimLeft(objectKey, "/")
		}
	} else {
		// 若用户已在 Endpoint 中包含了 bucket 前缀，避免重复拼接。
		if !strings.HasPrefix(strings.ToLower(hostname), strings.ToLower(meta.Bucket)+".") {
			hostname = meta.Bucket + "." + hostname
		}
		if objectKey == "" {
			rawPath = "/"
		} else {
			rawPath = "/" + strings.TrimLeft(objectKey, "/")
		}
	}

	if port != "" && !((base.Scheme == "https" && port == "443") || (base.Scheme == "http" && port == "80")) {
		hostHeader = net.JoinHostPort(hostname, port)
	} else if strings.Contains(hostname, ":") {
		hostHeader = "[" + hostname + "]"
	} else {
		hostHeader = hostname
	}

	canonicalURI = s3EncodePath(rawPath)
	reqURL = base.Scheme + "://" + hostHeader + canonicalURI
	if encodedQuery := s3CanonicalQuery(query); encodedQuery != "" {
		reqURL += "?" + encodedQuery
	}
	return reqURL, hostHeader, canonicalURI
}

func s3EncodePath(p string) string {
	if p == "" {
		return "/"
	}
	segments := strings.Split(p, "/")
	for i, seg := range segments {
		segments[i] = s3PercentEncode(seg)
	}
	encoded := strings.Join(segments, "/")
	if !strings.HasPrefix(encoded, "/") {
		encoded = "/" + encoded
	}
	return encoded
}

func s3PercentEncode(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func s3CanonicalQuery(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	type pair struct {
		k, v string
	}
	pairs := make([]pair, 0, len(query))
	for k, vals := range query {
		ek := s3PercentEncode(k)
		if len(vals) == 0 {
			pairs = append(pairs, pair{k: ek, v: ""})
			continue
		}
		for _, v := range vals {
			pairs = append(pairs, pair{k: ek, v: s3PercentEncode(v)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k != pairs[j].k {
			return pairs[i].k < pairs[j].k
		}
		return pairs[i].v < pairs[j].v
	})
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.k + "=" + p.v
	}
	return strings.Join(parts, "&")
}

func s3HMACSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

func s3SHA256Hex(data []byte) string {
	if len(data) == 0 {
		return s3EmptyPayloadHash
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (target channelTarget) s3Do(ctx context.Context, method, objectKey string, query url.Values, body []byte, contentType string) (*http.Response, error) {
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	return target.s3DoStream(ctx, method, objectKey, query, bodyReader, int64(len(body)), s3SHA256Hex(body), contentType)
}

func (target channelTarget) s3DoStream(ctx context.Context, method, objectKey string, query url.Values, body io.Reader, contentLength int64, payloadHash, contentType string) (*http.Response, error) {
	meta := target.s3Config()
	reqURL, hostHeader, canonicalURI := target.s3BuildURL(meta, objectKey, query)

	if payloadHash == "" {
		payloadHash = s3EmptyPayloadHash
	}
	if body != nil {
		body = io.NopCloser(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, reqURL, body)
	if err != nil {
		return nil, err
	}
	req.Host = hostHeader
	if contentLength > 0 {
		req.ContentLength = contentLength
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	headersToSign := map[string]string{
		"host":                 hostHeader,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if contentType != "" {
		headersToSign["content-type"] = contentType
	}
	headerNames := make([]string, 0, len(headersToSign))
	for k := range headersToSign {
		headerNames = append(headerNames, k)
	}
	sort.Strings(headerNames)

	var canonicalHeaders strings.Builder
	for _, k := range headerNames {
		canonicalHeaders.WriteString(k)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(strings.TrimSpace(headersToSign[k]))
		canonicalHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(headerNames, ";")
	canonicalQuery := s3CanonicalQuery(query)

	canonicalRequest := strings.Join([]string{
		method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, meta.Region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		s3SHA256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := s3HMACSHA256([]byte("AWS4"+target.password), dateStamp)
	kRegion := s3HMACSHA256(kDate, meta.Region)
	kService := s3HMACSHA256(kRegion, "s3")
	kSigning := s3HMACSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(s3HMACSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		target.Username, credentialScope, signedHeaders, signature)
	req.Header.Set("Authorization", authHeader)

	res, err := target.s3Client().Do(req)
	if err != nil {
		return nil, localize.Wrap("backup.s3.connect_failed", 0, err)
	}
	return res, nil
}

type s3ErrorXML struct {
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

func parseS3Error(res *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(res.Body, 16<<10))
	var apiErr s3ErrorXML
	if len(body) > 0 {
		_ = xml.Unmarshal(body, &apiErr)
	}
	switch apiErr.Code {
	case "InvalidAccessKeyId":
		return localize.Error("backup.s3.auth_failed")
	case "SignatureDoesNotMatch":
		return localize.Error("backup.s3.signature_invalid")
	case "NoSuchBucket":
		return localize.Error("backup.s3.bucket_missing")
	case "AccessDenied":
		return localize.Error("backup.s3.access_denied")
	case "NoSuchKey":
		return localize.Wrap("backup.s3.object_missing", 0, os.ErrNotExist)
	case "PermanentRedirect", "AuthorizationHeaderMalformed":
		if apiErr.Message != "" {
			return localize.Error("backup.s3.region_detail", apiErr.Message)
		}
		return localize.Error("backup.s3.region_mismatch")
	}
	if res.StatusCode == http.StatusNotFound {
		return localize.Wrap("backup.s3.not_found_http", 0, os.ErrNotExist)
	}
	if apiErr.Code != "" {
		if apiErr.Message != "" {
			return localize.Error("backup.s3.error_detail", apiErr.Code, apiErr.Message)
		}
		return localize.Error("backup.s3.error_http", apiErr.Code, res.StatusCode)
	}
	if res.StatusCode == http.StatusMovedPermanently || res.StatusCode == http.StatusTemporaryRedirect {
		return localize.Error("backup.s3.redirect", res.StatusCode)
	}
	return localize.Error("backup.s3.http_error", res.StatusCode)
}

func (target channelTarget) s3Test(ctx context.Context) error {
	meta := target.s3Config()
	query := url.Values{
		"list-type": {"2"},
		"max-keys":  {"1"},
	}
	if meta.Prefix != "" {
		query.Set("prefix", meta.Prefix+"/")
	}
	res, err := target.s3Do(ctx, http.MethodGet, "", query, nil, "")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return parseS3Error(res)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	return nil
}

func (target channelTarget) s3Upload(ctx context.Context, key string, source io.Reader) (err error) {
	meta := target.s3Config()
	objectKey := s3ObjectKey(meta.Prefix, key)

	partSize := s3PartSize
	if partSize <= 0 {
		partSize = s3MultipartPartSize
	}
	// 当来源为本地文件且不超过单分片大小时，直接流式计算 SHA-256 并上传，避免分配 16 MiB 缓冲。
	if file, ok := source.(*os.File); ok {
		if info, statErr := file.Stat(); statErr == nil && info.Mode().IsRegular() && info.Size() <= int64(partSize) {
			return target.s3PutFile(ctx, objectKey, file, info.Size())
		}
	}
	buf := make([]byte, partSize+1)
	n, err := readFullChunk(source, buf)
	if err != nil {
		return err
	}
	// 数据量不超过单个分片大小时，直接单次 PutObject 上传。
	if n <= partSize {
		return target.s3PutObject(ctx, objectKey, buf[:n])
	}

	// 超过单个分片大小时，采用 S3 分片上传（Multipart Upload）。
	uploadID, err := target.s3InitiateMultipart(ctx, objectKey)
	if err != nil {
		return err
	}
	type completedPart struct {
		PartNumber int    `xml:"PartNumber"`
		ETag       string `xml:"ETag"`
	}
	var parts []completedPart
	defer func() {
		if err == nil || errors.Is(err, errS3CompleteUnknown) {
			return
		}
		abortCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if abortErr := target.s3AbortMultipart(abortCtx, objectKey, uploadID); abortErr != nil {
			err = errors.Join(err, fmt.Errorf("%w: %w", errS3AbortPending, abortErr))
		}
	}()

	if journal, ok := ctx.Value(multipartJournalKey{}).(func(string) error); ok {
		if err := journal(uploadID); err != nil {
			return err
		}
	}

	partNum := 1
	etag, err := target.s3UploadPart(ctx, objectKey, uploadID, partNum, buf[:partSize])
	if err != nil {
		return err
	}
	parts = append(parts, completedPart{PartNumber: partNum, ETag: etag})

	// 将已多读的 1 字节保留到下一个分片开头。
	carry := buf[partSize]
	for {
		buf[0] = carry
		readN, readErr := readFullChunk(source, buf[1:])
		if readErr != nil {
			return readErr
		}
		total := 1 + readN
		partNum++
		if total <= partSize {
			etag, err = target.s3UploadPart(ctx, objectKey, uploadID, partNum, buf[:total])
			if err != nil {
				return err
			}
			parts = append(parts, completedPart{PartNumber: partNum, ETag: etag})
			break
		}
		etag, err = target.s3UploadPart(ctx, objectKey, uploadID, partNum, buf[:partSize])
		if err != nil {
			return err
		}
		parts = append(parts, completedPart{PartNumber: partNum, ETag: etag})
		carry = buf[partSize]
	}

	var completePayload struct {
		XMLName xml.Name        `xml:"CompleteMultipartUpload"`
		Parts   []completedPart `xml:"Part"`
	}
	completePayload.Parts = parts
	xmlBody, err := xml.Marshal(completePayload)
	if err != nil {
		return err
	}
	res, err := target.s3Do(ctx, http.MethodPost, objectKey, url.Values{"uploadId": {uploadID}}, xmlBody, "application/xml")
	if err != nil {
		return fmt.Errorf("%w: %w", errS3CompleteUnknown, err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		err = parseS3Error(res)
		if res.StatusCode >= 500 {
			return fmt.Errorf("%w: %w", errS3CompleteUnknown, err)
		}
		return err
	}
	return readS3Completion(res.Body, objectKey)
}

var (
	errS3CompleteUnknown = errors.New("S3 分片合并结果未确认，本地备份将保留")
	errS3AbortPending    = errors.New("S3 分片取消尚未确认，将重试清理")
)

func readS3Completion(body io.Reader, key string) error {
	const limit = 64 << 10
	payload, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return fmt.Errorf("%w: %w", errS3CompleteUnknown, err)
	}
	if len(payload) > limit {
		return errS3CompleteUnknown
	}
	var result struct {
		XMLName xml.Name
		Key     string `xml:"Key"`
		ETag    string `xml:"ETag"`
		s3ErrorXML
	}
	decoder := xml.NewDecoder(bytes.NewReader(payload))
	if err := decoder.Decode(&result); err != nil || len(bytes.TrimSpace(payload[decoder.InputOffset():])) != 0 {
		return errS3CompleteUnknown
	}
	// S3 的 HTTP 200 也可能携带合并错误。
	switch result.XMLName.Local {
	case "Error":
		if result.Code != "" {
			if result.Message != "" {
				return localize.Error("backup.s3.multipart_complete_detail", result.Code, result.Message)
			}
			return localize.Error("backup.s3.multipart_complete", result.Code)
		}
	case "CompleteMultipartUploadResult":
		if result.Key == key && strings.TrimSpace(result.ETag) != "" {
			return nil
		}
	}
	return errS3CompleteUnknown
}

func (target channelTarget) s3PutFile(ctx context.Context, objectKey string, file *os.File, size int64) error {
	payloadHash := s3EmptyPayloadHash
	var body io.Reader
	if size > 0 {
		hasher := sha256.New()
		if _, err := io.Copy(hasher, file); err != nil {
			return err
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		payloadHash = hex.EncodeToString(hasher.Sum(nil))
		body = file
	}
	res, err := target.s3DoStream(ctx, http.MethodPut, objectKey, nil, body, size, payloadHash, "application/octet-stream")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return parseS3Error(res)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 16<<10))
	return nil
}

func readFullChunk(r io.Reader, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.Read(buf[total:])
		total += n
		if err == io.EOF {
			return total, nil
		}
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func (target channelTarget) s3PutObject(ctx context.Context, objectKey string, data []byte) error {
	res, err := target.s3Do(ctx, http.MethodPut, objectKey, nil, data, "application/octet-stream")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return parseS3Error(res)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 16<<10))
	return nil
}

func (target channelTarget) s3InitiateMultipart(ctx context.Context, objectKey string) (string, error) {
	res, err := target.s3Do(ctx, http.MethodPost, objectKey, url.Values{"uploads": {""}}, nil, "application/octet-stream")
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", parseS3Error(res)
	}
	var out struct {
		UploadID string `xml:"UploadId"`
	}
	if err := xml.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out); err != nil || out.UploadID == "" {
		return "", localize.Error("backup.s3.multipart_missing_upload_id")
	}
	return out.UploadID, nil
}

func (target channelTarget) s3UploadPart(ctx context.Context, objectKey, uploadID string, partNumber int, data []byte) (string, error) {
	query := url.Values{
		"partNumber": {strconv.Itoa(partNumber)},
		"uploadId":   {uploadID},
	}
	res, err := target.s3Do(ctx, http.MethodPut, objectKey, query, data, "application/octet-stream")
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", parseS3Error(res)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 16<<10))
	etag := strings.TrimSpace(res.Header.Get("ETag"))
	if etag == "" {
		return "", localize.Error("backup.s3.multipart_missing_etag", partNumber)
	}
	return etag, nil
}

func (target channelTarget) s3AbortMultipart(ctx context.Context, objectKey, uploadID string) error {
	res, err := target.s3Do(ctx, http.MethodDelete, objectKey, url.Values{"uploadId": {uploadID}}, nil, "")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if (res.StatusCode < 200 || res.StatusCode >= 300) && res.StatusCode != http.StatusNotFound {
		return parseS3Error(res)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 16<<10))
	return nil
}

func (target channelTarget) s3Open(ctx context.Context, key string) (io.ReadCloser, error) {
	meta := target.s3Config()
	objectKey := s3ObjectKey(meta.Prefix, key)
	res, err := target.s3Do(ctx, http.MethodGet, objectKey, nil, nil, "")
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		defer res.Body.Close()
		return nil, parseS3Error(res)
	}
	return res.Body, nil
}

func (target channelTarget) s3Delete(ctx context.Context, key string) error {
	meta := target.s3Config()
	objectKey := s3ObjectKey(meta.Prefix, key)
	res, err := target.s3Do(ctx, http.MethodDelete, objectKey, nil, nil, "")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusNoContent || (res.StatusCode >= 200 && res.StatusCode < 300) {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 16<<10))
		return nil
	}
	return parseS3Error(res)
}
