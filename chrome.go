package san_e2e

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Browser sources, in the order FindChrome tries them.
const (
	SourceOption     = "Options.ExecPath"
	SourceEnv        = "SAN_E2E_CHROME"
	SourceInstalled  = "san_e2e install"
	SourcePlaywright = "Playwright cache"
	SourceSystem     = "installed Chrome"
)

// FindChrome returns the browser binary san_e2e would use and where it came
// from. An empty path means "let chromedp find an installed Chrome, Chromium
// or Edge". A headless shell is preferred: it starts faster and uses less
// memory than a full Chrome.
func FindChrome() (path, source string) {
	if p := os.Getenv("SAN_E2E_CHROME"); p != "" {
		return p, SourceEnv
	}
	if p := newestShell(installRoot()); p != "" {
		return p, SourceInstalled
	}
	if p := newestShell(playwrightRoot()); p != "" {
		return p, SourcePlaywright
	}
	return "", SourceSystem
}

func shellName() string {
	if runtime.GOOS == "windows" {
		return "chrome-headless-shell.exe"
	}
	return "chrome-headless-shell"
}

// installRoot is where `san_e2e install` puts chrome-headless-shell:
// <user cache>/san_e2e/chrome-headless-shell/<version>/.
func installRoot() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "san_e2e", "chrome-headless-shell")
}

// playwrightRoot is Playwright's browser cache (PLAYWRIGHT_BROWSERS_PATH or the
// platform default), so a machine that ran Playwright needs no second download.
func playwrightRoot() string {
	if p := os.Getenv("PLAYWRIGHT_BROWSERS_PATH"); p != "" && p != "0" {
		return p
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		if l := os.Getenv("LOCALAPPDATA"); l != "" {
			return filepath.Join(l, "ms-playwright")
		}
	case "darwin":
		return filepath.Join(home, "Library", "Caches", "ms-playwright")
	}
	return filepath.Join(home, ".cache", "ms-playwright")
}

// newestShell finds chrome-headless-shell under root (any depth up to 3) and
// returns the one in the lexically greatest directory, i.e. the newest build.
func newestShell(root string) string {
	if root == "" {
		return ""
	}
	var found []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() && strings.Count(rel, string(filepath.Separator)) >= 3 {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == shellName() {
			found = append(found, p)
		}
		return nil
	})
	sort.Slice(found, func(i, j int) bool { return versionLess(found[i], found[j]) })
	if len(found) == 0 {
		return ""
	}
	return found[len(found)-1]
}

// versionLess compares two paths by the numbers in them, so "1259" > "999" and
// "131.0.6778.85" > "131.0.6778.9".
func versionLess(a, b string) bool {
	na, nb := numbers(a), numbers(b)
	for i := 0; i < len(na) && i < len(nb); i++ {
		if na[i] != nb[i] {
			return na[i] < nb[i]
		}
	}
	if len(na) != len(nb) {
		return len(na) < len(nb)
	}
	return a < b
}

func numbers(s string) []int {
	var out []int
	n, in := 0, false
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n, in = n*10+int(r-'0'), true
			continue
		}
		if in {
			out = append(out, n)
		}
		n, in = 0, false
	}
	if in {
		out = append(out, n)
	}
	return out
}

// knownGoodURL lists the Chrome for Testing builds; chrome-headless-shell is
// one of their downloads.
const knownGoodURL = "https://googlechromelabs.github.io/chrome-for-testing/last-known-good-versions-with-downloads.json"

func cftPlatform() (string, error) {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64", "windows/arm64":
		return "win64", nil
	case "windows/386":
		return "win32", nil
	case "linux/amd64":
		return "linux64", nil
	case "darwin/arm64":
		return "mac-arm64", nil
	case "darwin/amd64":
		return "mac-x64", nil
	}
	return "", fmt.Errorf("san_e2e: no chrome-headless-shell build for %s/%s; set SAN_E2E_CHROME", runtime.GOOS, runtime.GOARCH)
}

// InstallChrome downloads the Stable chrome-headless-shell from Chrome for
// Testing into the user cache (about 100 MB unpacked) and returns its path.
// It does nothing when that version is already there. Progress goes to log
// (nil for silence).
func InstallChrome(ctx context.Context, log io.Writer) (string, error) {
	if log == nil {
		log = io.Discard
	}
	platform, err := cftPlatform()
	if err != nil {
		return "", err
	}
	var index struct {
		Channels map[string]struct {
			Version   string `json:"version"`
			Downloads map[string][]struct {
				Platform string `json:"platform"`
				URL      string `json:"url"`
			} `json:"downloads"`
		} `json:"channels"`
	}
	if err := getJSON(ctx, knownGoodURL, &index); err != nil {
		return "", fmt.Errorf("san_e2e: read Chrome for Testing versions: %w", err)
	}
	stable, ok := index.Channels["Stable"]
	if !ok {
		return "", errors.New("san_e2e: Chrome for Testing has no Stable channel")
	}
	var url string
	for _, d := range stable.Downloads["chrome-headless-shell"] {
		if d.Platform == platform {
			url = d.URL
		}
	}
	if url == "" {
		return "", fmt.Errorf("san_e2e: Chrome for Testing %s has no chrome-headless-shell for %s", stable.Version, platform)
	}
	dest := filepath.Join(installRoot(), stable.Version)
	if p := newestShell(dest); p != "" {
		fmt.Fprintf(log, "chrome-headless-shell %s is already installed: %s\n", stable.Version, p)
		return p, nil
	}
	fmt.Fprintf(log, "downloading chrome-headless-shell %s (%s)\n  %s\n", stable.Version, platform, url)
	tmp, err := os.CreateTemp("", "san_e2e-chrome-*.zip")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if err := download(ctx, url, tmp, log); err != nil {
		tmp.Close()
		return "", err
	}
	tmp.Close()
	partial := dest + ".partial"
	_ = os.RemoveAll(partial)
	if err := unzip(tmp.Name(), partial); err != nil {
		return "", fmt.Errorf("san_e2e: unpack: %w", err)
	}
	if err := os.Rename(partial, dest); err != nil {
		return "", err
	}
	p := newestShell(dest)
	if p == "" {
		return "", fmt.Errorf("san_e2e: %s not found in the download", shellName())
	}
	fmt.Fprintf(log, "installed: %s\n", p)
	return p, nil
}

func getJSON(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func download(ctx context.Context, url string, w io.Writer, log io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, res.Status)
	}
	n, err := io.Copy(w, res.Body)
	if err != nil {
		return err
	}
	fmt.Fprintf(log, "  %.1f MB\n", float64(n)/(1<<20))
	return nil
}

func unzip(src, dest string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	root, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	for _, f := range r.File {
		p := filepath.Join(root, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(p, root+string(filepath.Separator)) {
			return fmt.Errorf("unsafe path in zip: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := extract(f, p); err != nil {
			return err
		}
	}
	return nil
}

func extract(f *zip.File, p string) error {
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	mode := f.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}
	out, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
