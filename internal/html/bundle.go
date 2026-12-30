package html

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/bs-tools/trailrunn.ing/web"
)

// bundle is the frontend's bundle embedded in the server.
var bundle = func() fs.FS {
	fsys, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		panic(err)
	}
	return fsys
}()

// bundleHashes returns the hashes of the bundle's files' contents, by path,
// e.g. "index.js". They're computed once, the first time they're needed,
// which takes a few milliseconds.
var bundleHashes = sync.OnceValue(func() map[string]string {
	hashes := map[string]string{}
	_ = fs.WalkDir(bundle, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		f, err := bundle.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		// Streamed, as reading the 6 MB source map would copy it.
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		hashes[p] = base64.RawURLEncoding.EncodeToString(h.Sum(nil)[:12])
		return nil
	})
	return hashes
})

// compressedFiles returns the bundle's script and styles compressed with
// gzip, by path. Cloud Run doesn't compress responses, and the script takes
// less than a third of its size compressed. Each file is compressed once, the
// first time it's asked for, as the server has a single CPU and often starts
// anew. The source map isn't, as only developer tools get it, and images and
// fonts are compressed already.
var compressedFiles = map[string]func() []byte{
	"index.js":  sync.OnceValue(func() []byte { return compressFile("index.js") }),
	"index.css": sync.OnceValue(func() []byte { return compressFile("index.css") }),
}

// compressFile returns a file of the bundle compressed with gzip, or nil if
// it can't be, to serve it as it is.
func compressFile(p string) []byte {
	f, err := bundle.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := io.Copy(w, f); err != nil {
		return nil
	}
	if err := w.Close(); err != nil {
		return nil
	}
	return b.Bytes()
}

// acceptsGzip reports whether a request accepts a response compressed with
// gzip.
func acceptsGzip(r *http.Request) bool {
	for _, header := range r.Header.Values("Accept-Encoding") {
		for encoding := range strings.SplitSeq(header, ",") {
			name, params, _ := strings.Cut(encoding, ";")
			if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
				continue
			}
			// A quality of zero, like "gzip;q=0", refuses it.
			quality, ok := strings.CutPrefix(strings.ToLower(strings.ReplaceAll(params, " ", "")), "q=")
			return !ok || strings.Trim(quality, "0.") != ""
		}
	}
	return false
}

// versionParam is the query parameter of a bundle file's URL with the hash of
// its contents, e.g. "/index.js?v=<hash>". A URL with the hash always
// serves the same contents, so browsers can keep it.
const versionParam = "v"

// bundleURL returns the URL of a file of the bundle, with the hash of its
// contents.
func bundleURL(p string) string {
	if hash, ok := bundleHashes()[p]; ok {
		return "/" + p + "?" + versionParam + "=" + hash
	}
	return "/" + p
}

// ServeBundle serves the files of the embedded bundle. The files have no
// modification times, so they're tagged with the hashes of their contents:
// browsers check that theirs is current, and get it again only when it
// changed. Requests for a file with its hash, as index.html makes for the
// script and styles, can be cached for good, as the next bundle has another
// hash. The script and styles are compressed for browsers that accept it.
func ServeBundle() http.Handler {
	files := http.FileServerFS(bundle)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		hash, ok := bundleHashes()[p]
		if ok {
			// FileServer answers conditional requests with the ETag.
			w.Header().Set("ETag", `"`+hash+`"`)
			if r.URL.Query().Get(versionParam) == hash {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
		}
		if compress, ok := compressedFiles[p]; ok {
			// Caches must keep the compressed file apart from the plain one.
			w.Header().Set("Vary", "Accept-Encoding")
			if acceptsGzip(r) {
				if b := compress(); b != nil {
					// An ETag stands for exact bytes, so the compressed file
					// has its own.
					w.Header().Set("ETag", `"`+hash+`-gzip"`)
					w.Header().Set("Content-Encoding", "gzip")
					http.ServeContent(w, r, p, time.Time{}, bytes.NewReader(b))
					return
				}
			}
		}
		files.ServeHTTP(w, r)
	})
}
