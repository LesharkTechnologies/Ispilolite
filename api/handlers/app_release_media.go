package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const defaultAppReleaseMaxBytes int64 = 300 << 20

func appReleaseMaxBytes() int64 {
	if raw := strings.TrimSpace(os.Getenv("APP_RELEASE_MAX_BYTES")); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
			return parsed
		}
	}
	return defaultAppReleaseMaxBytes
}

func appReleaseExtension(platform, filename string) (string, string, error) {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "android":
		if ext != ".apk" {
			return "", "", fmt.Errorf("Android releases must be .apk files")
		}
		return ext, "application/vnd.android.package-archive", nil
	case "ios":
		if ext != ".ipa" {
			return "", "", fmt.Errorf("iOS releases must be .ipa files")
		}
		return ext, "application/octet-stream", nil
	case "web":
		if ext != ".zip" {
			return "", "", fmt.Errorf("web releases must be .zip files")
		}
		return ext, "application/zip", nil
	default:
		return "", "", fmt.Errorf("unsupported platform")
	}
}

func (h *MediaHandler) appReleaseKey(platform, versionName, ext string) (string, error) {
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	version := sanitizePathPart(strings.ReplaceAll(strings.TrimSpace(versionName), " ", "-"))
	if version == "" {
		version = "release"
	}
	return strings.Join([]string{h.folderPrefix, "app-releases", strings.ToLower(strings.TrimSpace(platform)), version + "-" + hex.EncodeToString(random[:]) + ext}, "/"), nil
}

// uploadAppRelease streams a build to R2 without buffering the whole file in
// memory. It returns the object key and SHA-256 digest.
func (h *MediaHandler) uploadAppRelease(ctx context.Context, key, contentType string, size int64, body io.Reader) (string, string, error) {
	if !h.configured() {
		return "", "", fmt.Errorf("R2 storage is not configured")
	}
	uploadURL, _, err := h.presignedPutURL(key, h.now().UTC(), 30*time.Minute)
	if err != nil {
		return "", "", err
	}
	hash := sha256.New()
	client := &http.Client{Timeout: 30 * time.Minute}
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, io.TeeReader(body, hash))
	if err != nil {
		return "", "", err
	}
	request.Header.Set("Content-Type", contentType)
	if size > 0 {
		request.ContentLength = size
	}
	response, err := client.Do(request)
	if err != nil {
		return "", "", err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return "", "", fmt.Errorf("R2 upload failed with status %d", response.StatusCode)
	}
	return key, hex.EncodeToString(hash.Sum(nil)), nil
}

func validReleaseDownloadURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("download_url is required when no file is uploaded")
	}
	parsed, err := url.ParseRequestURI(raw)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.User != nil || parsed.Hostname() == "" {
		return "", fmt.Errorf("download_url must be an HTTPS URL")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("download_url must be a direct file URL")
	}
	allowed := []string{"lite.ispilo.co.ke", "media.ispilo.co.ke"}
	if base := strings.TrimSpace(os.Getenv("R2_PUBLIC_BASE_URL")); base != "" {
		if parsedBase, err := url.Parse(base); err == nil && parsedBase.Hostname() != "" {
			allowed = append(allowed, strings.ToLower(parsedBase.Hostname()))
		}
	}
	for _, host := range strings.Split(os.Getenv("R2_ALLOWED_HOSTS"), ",") {
		if host = strings.ToLower(strings.TrimSpace(host)); host != "" {
			allowed = append(allowed, host)
		}
	}
	host := strings.ToLower(parsed.Hostname())
	for _, candidate := range allowed {
		if host == candidate || strings.HasSuffix(host, "."+candidate) {
			return raw, nil
		}
	}
	return "", fmt.Errorf("download_url host is not an allowed R2 host")
}
