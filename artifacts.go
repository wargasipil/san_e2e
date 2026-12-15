package san_e2e

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

// artifactsName returns the directory name for the next page of a test:
// "TestX_sub" for the first page, "TestX_sub-page2" for a second one.
func (b *Browser) artifactsName(test string) string {
	name := sanitize(test)
	b.namesMu.Lock()
	defer b.namesMu.Unlock()
	if b.names == nil {
		b.names = map[string]int{}
	}
	b.names[name]++
	if n := b.names[name]; n > 1 {
		name = fmt.Sprintf("%s-page%d", name, n)
	}
	return name
}

func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := b.String()
	if len(out) > 120 {
		out = out[:120]
	}
	if out == "" {
		out = "test"
	}
	return out
}

// ArtifactsDir is where this page writes its artifacts when its test fails.
func (p *Page) ArtifactsDir() string {
	return filepath.Join(p.b.opts.ArtifactsDir, p.dir)
}

// writeArtifacts saves what a person needs to see why the test failed:
// screenshot.png, page.html, console.txt, network.txt, steps.txt, url.txt.
func (p *Page) writeArtifacts() {
	dir := p.ArtifactsDir()
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		p.t.Logf("san_e2e: artifacts: %v", err)
		return
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			p.t.Logf("san_e2e: artifacts: %v", err)
		}
	}
	ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
	defer cancel()

	var notes []string
	if buf, err := chromedp.Run(ctx, chromedp.CaptureScreenshot()); err == nil {
		if err := os.WriteFile(filepath.Join(dir, "screenshot.png"), buf, 0o644); err != nil {
			notes = append(notes, "screenshot: "+err.Error())
		}
	} else {
		notes = append(notes, "screenshot: "+err.Error())
	}
	var html string
	if err := p.eval(ctx, "document.documentElement ? '<!DOCTYPE html>\\n' + document.documentElement.outerHTML : ''", &html); err == nil {
		write("page.html", html)
	} else {
		notes = append(notes, "page.html: "+err.Error())
	}
	var loc struct{ URL, Title string }
	_ = p.eval(ctx, "({URL: location.href, Title: document.title})", &loc)

	p.sync()
	p.mu.Lock()
	console := append([]ConsoleMessage(nil), p.console...)
	network := append([]string(nil), p.network...)
	steps := append([]stepRecord(nil), p.steps...)
	p.mu.Unlock()

	var b strings.Builder
	for _, m := range console {
		fmt.Fprintf(&b, "%s %s\n", m.Time.Format("15:04:05.000"), m)
	}
	write("console.txt", b.String())
	write("network.txt", strings.Join(network, "\n")+"\n")

	b.Reset()
	for _, s := range steps {
		status := "ok"
		if s.err != "" {
			status = "FAILED: " + s.err
		}
		fmt.Fprintf(&b, "%s %7s  %s  %s\n", s.at.Format("15:04:05.000"), s.dur.Round(time.Millisecond), s.name, status)
	}
	write("steps.txt", b.String())

	urlTxt := loc.URL + "\n" + "title: " + loc.Title + "\n"
	for _, n := range notes {
		urlTxt += "note: " + n + "\n"
	}
	write("url.txt", urlTxt)

	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	p.t.Logf("san_e2e: artifacts of the failed test: %s", abs)
}
