package media_test

import (
	"bytes"
	"testing"

	"github.com/DamiaPoquet/armarito/internal/domain/media"
)

func TestMediaStoreValidationPathTraversalAndETag(t *testing.T) {
	st := media.NewStore(t.TempDir())

	// Reject path traversal
	if _, _, err := st.Put("products", "../evil.png", bytes.NewReader([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})); err == nil {
		t.Fatal("expected path traversal rejection")
	}
	// Reject invalid bucket
	if _, _, err := st.Put("secrets", "a.png", bytes.NewReader([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})); err == nil {
		t.Fatal("expected invalid bucket rejection")
	}
	// Reject non-image payload (HTML/JS XSS attempt)
	if _, _, err := st.Put("products", "xss.png", bytes.NewReader([]byte("<script>alert(1)</script>"))); err == nil {
		t.Fatal("expected non-image MIME rejection")
	}

	// Valid minimal PNG header passes and returns deterministic ETag
	pngBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 0}
	etag, mime, err := st.Put("products", "milk.png", bytes.NewReader(pngBytes))
	if err != nil || mime != "image/png" || etag == "" {
		t.Fatalf("valid put failed: etag=%s mime=%s err=%v", etag, mime, err)
	}
	got, err := st.Get("products", "milk.png")
	if err != nil || got.ETag != etag || !bytes.Equal(got.Data, pngBytes) {
		t.Fatalf("get mismatch: %+v err=%v", got, err)
	}
	if err := st.Delete("products", "milk.png"); err != nil {
		t.Fatalf("delete: %v", err)
	}
}
