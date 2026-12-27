package media

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/DamiaPoquet/armarito/internal/domain"
)

const MaxUploadBytes = 10 << 20 // 10 MiB

var safeFilenameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

var allowedMIME = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

// Store handles local sanitized media uploads for products and recipes.
type Store struct {
	rootDir string
}

func NewStore(rootDir string) *Store {
	return &Store{rootDir: rootDir}
}

func validBucket(bucket string) bool {
	return bucket == "products" || bucket == "recipes"
}

func (s *Store) resolveParts(bucket, filename string) (bucketDir, cleanName string, err error) {
	if !validBucket(bucket) {
		return "", "", domain.InvalidInput("media bucket must be products or recipes")
	}
	base := filepath.Base(filename)
	if base != filename || !safeFilenameRe.MatchString(base) || strings.Contains(base, "..") {
		return "", "", domain.InvalidInput("invalid media filename")
	}
	return filepath.Join(s.rootDir, bucket), base, nil
}

func (s *Store) resolvePath(bucket, filename string) (string, error) {
	dir, name, err := s.resolveParts(bucket, filename)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// Put validates MIME type and size, writes atomically, and returns ETag and MIME type.
func (s *Store) Put(bucket, filename string, r io.Reader) (etag string, mimeType string, err error) {
	target, err := s.resolvePath(bucket, filename)
	if err != nil {
		return "", "", err
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxUploadBytes+1))
	if err != nil {
		return "", "", fmt.Errorf("read upload: %w", err)
	}
	if len(data) == 0 {
		return "", "", domain.InvalidInput("empty upload body")
	}
	if len(data) > MaxUploadBytes {
		return "", "", domain.InvalidInput("file exceeds 10 MiB limit")
	}
	detected := http.DetectContentType(data)
	if _, ok := allowedMIME[detected]; !ok {
		return "", "", domain.InvalidInput(fmt.Sprintf("unsupported media type %q (allowed: jpeg, png, webp, gif)", detected))
	}

	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return "", "", fmt.Errorf("create media dir: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".upload-*")
	if err != nil {
		return "", "", fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", "", err
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return "", "", err
	}
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:16]) + `"`, detected, nil
}

// Open returns file bytes, MIME type, and strong ETag.
func (s *ServiceFile) ReadBytes() []byte { return s.Data }

type ServiceFile struct {
	Data     []byte
	MIMEType string
	ETag     string
}

func (s *Store) Get(bucket, filename string) (ServiceFile, error) {
	dir, name, err := s.resolveParts(bucket, filename)
	if err != nil {
		return ServiceFile{}, err
	}
	root, err := os.OpenRoot(dir)
	if os.IsNotExist(err) {
		return ServiceFile{}, domain.NotFound("media", bucket+"/"+filename)
	}
	if err != nil {
		return ServiceFile{}, err
	}
	defer root.Close()
	data, err := root.ReadFile(name)
	if os.IsNotExist(err) {
		return ServiceFile{}, domain.NotFound("media", bucket+"/"+filename)
	}
	if err != nil {
		return ServiceFile{}, err
	}
	sum := sha256.Sum256(data)
	return ServiceFile{
		Data:     data,
		MIMEType: http.DetectContentType(data),
		ETag:     `"` + hex.EncodeToString(sum[:16]) + `"`,
	}, nil
}

func (s *Store) Delete(bucket, filename string) error {
	dir, name, err := s.resolveParts(bucket, filename)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if os.IsNotExist(err) {
		return domain.NotFound("media", bucket+"/"+filename)
	}
	if err != nil {
		return err
	}
	defer root.Close()
	err = root.Remove(name)
	if os.IsNotExist(err) {
		return domain.NotFound("media", bucket+"/"+filename)
	}
	return err
}
