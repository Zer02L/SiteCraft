package ui

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"os"
	"path"
	"strings"
	"sync"
)

//go:embed all:assets
var embeddedAssetsFS embed.FS

var (
	assetHashesOnce sync.Once
	assetHashes     map[string]string
)

func loadAssetHashes() {
	assetHashesOnce.Do(func() {
		hashes := make(map[string]string)
		fsys := AssetsFS()
		_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil //nolint:nilerr // best-effort skip unreadable embedded entry
			}
			if d.IsDir() || p == "." {
				return nil
			}
			data, readErr := fs.ReadFile(fsys, p)
			if readErr != nil {
				return nil //nolint:nilerr // best-effort skip unreadable asset file
			}
			sum := sha256.Sum256(data)
			hashes[p] = hex.EncodeToString(sum[:6])
			return nil
		})
		assetHashes = hashes
	})
}

func normalizeAssetRelPath(name string) string {
	clean := strings.TrimSpace(name)
	if idx := strings.IndexByte(clean, '?'); idx >= 0 {
		clean = clean[:idx]
	}
	clean = path.Clean("/" + clean)
	clean = strings.TrimPrefix(clean, "/")
	clean = strings.TrimPrefix(clean, "assets/")
	return clean
}

// AssetHash returns a short deterministic content hash (12 lowercase hex chars)
// for an embedded static asset, computed once at startup.
func AssetHash(name string) string {
	loadAssetHashes()
	return assetHashes[normalizeAssetRelPath(name)]
}

// AssetURL returns the cache-busted /assets/<path>?v=<hash> URL for a static asset.
func AssetURL(name string) string {
	rel := normalizeAssetRelPath(name)
	if rel == "" || rel == "." {
		return "/assets/"
	}
	u := "/assets/" + rel
	if h := AssetHash(rel); h != "" {
		return u + "?v=" + h
	}
	return u
}

// AssetsFS returns an fs.FS for serving static assets.
// If the local directory ./ui/assets exists (development mode), it uses os.DirFS
// to allow instant reloading of styles and assets without recompiling the Go binary.
// Otherwise, it falls back to the embedded filesystem for standalone binary deployments.
func AssetsFS() fs.FS {
	if fi, err := os.Stat("./ui/assets"); err == nil && fi.IsDir() {
		return os.DirFS("./ui/assets")
	}
	sub, err := fs.Sub(embeddedAssetsFS, "assets")
	if err != nil {
		return embeddedAssetsFS
	}
	return sub
}

// EmbeddedAssetsFS returns the pure in-memory embedded filesystem directly.
func EmbeddedAssetsFS() fs.FS {
	sub, err := fs.Sub(embeddedAssetsFS, "assets")
	if err != nil {
		return embeddedAssetsFS
	}
	return sub
}
