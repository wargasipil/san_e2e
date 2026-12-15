package san_e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ServeHandler serves h on 127.0.0.1 at a free port for the length of the
// test and returns its base URL ("http://127.0.0.1:54321").
func ServeHandler(t testing.TB, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
	})
	return srv.URL
}

// WaitHTTP waits until url answers an HTTP request (any status), polling
// every 100ms, and fails the test after timeout. Use it for a server that
// runs in another process.
func WaitHTTP(t testing.TB, url string, timeout time.Duration) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(timeout)
	var last error
	for time.Now().Before(deadline) {
		res, err := client.Get(url)
		if err == nil {
			res.Body.Close()
			return
		}
		last = err
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("san_e2e: %s did not answer within %s: %v", url, timeout, last)
}

// SPAHandler serves a built single page app the way production does, without
// a dev server: requests under an API prefix (default "/api/") go to api,
// files that exist in distDir are served from it, and every other page
// request gets distDir/index.html so the client router can handle the path.
// A missing asset (a path with an extension that the browser does not ask
// for as a page) is a 404, so a broken build shows up as an error.
//
//	base := san_e2e.ServeHandler(t, san_e2e.SPAHandler("frontend/dist", apiHandler))
func SPAHandler(distDir string, api http.Handler, apiPrefixes ...string) http.Handler {
	if len(apiPrefixes) == 0 {
		apiPrefixes = []string{"/api/"}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if api != nil {
			for _, pre := range apiPrefixes {
				if strings.HasPrefix(r.URL.Path, pre) || r.URL.Path == strings.TrimSuffix(pre, "/") {
					api.ServeHTTP(w, r)
					return
				}
			}
		}
		clean := path.Clean("/" + r.URL.Path)
		if serveFile(w, r, filepath.Join(distDir, filepath.FromSlash(clean)), false) {
			return
		}
		page := strings.Contains(r.Header.Get("Accept"), "text/html") || path.Ext(clean) == ""
		if !page {
			http.NotFound(w, r)
			return
		}
		if !serveFile(w, r, filepath.Join(distDir, "index.html"), true) {
			http.Error(w, "san_e2e: "+filepath.Join(distDir, "index.html")+" not found; build the app first", http.StatusInternalServerError)
		}
	})
}

func serveFile(w http.ResponseWriter, r *http.Request, name string, noCache bool) bool {
	f, err := os.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		return false
	}
	if noCache {
		w.Header().Set("Cache-Control", "no-store")
	}
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
	return true
}
