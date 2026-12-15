package san_e2e

import (
	"testing"
	"time"
)

func TestLocators(t *testing.T) {
	t.Parallel()
	p := fixture(t, "locators.html")
	status := p.Role("status", "")

	p.Role("button", "Close dialog").Click() // aria-label
	Expect(status).ToHaveText("close")

	p.Label("Email address").Fill("a@b.c") // <label for>
	Expect(p.CSS("#email")).ToHaveValue("a@b.c")
	p.Label("Full name").Fill("Ann") // wrapping label, whitespace normalized
	Expect(p.CSS("#name")).ToHaveValue("Ann")
	p.Label("Quantity").Fill("3") // aria-labelledby
	Expect(p.CSS("#qty")).ToHaveValue("3")
	Expect(p.Label("Unit")).ToHaveValue("pcs") // label text without the options
	Expect(p.Role("combobox", "Unit")).ToBeVisible()

	p.Placeholder("Search products").Fill("para")
	Expect(p.CSS("#search")).ToHaveValue("para")
	Expect(p.Placeholder("/^search/i")).ToHaveValue("para")

	Expect(p.TestID("total")).ToHaveText("Rp 12.000")
	Expect(p.Text("Some bold note")).ToHaveAttr("class", "note") // innermost element with all the text
	Expect(p.Text("bold")).ToHaveCount(1)
	Expect(p.Text("/^Some/")).ToHaveCount(1)

	p.Role("link", "Go to X").Click()
	Expect(status).ToHaveText("link")
	p.Text("Send it").Click() // input type=submit by value
	Expect(status).ToHaveText("send")
	p.Role("button", "Send it").Click()

	// Chained and filtered.
	p.CSS(".card").Filter("Beta").Role("button", "Edit").Click()
	Expect(status).ToHaveText("edit-beta")
	p.Role("button", "Edit").First().Click()
	Expect(status).ToHaveText("edit-alpha")
	p.Role("button", "Edit").Last().Click()
	Expect(status).ToHaveText("edit-beta")
	p.Role("button", "Edit").Nth(0).Click()
	Expect(status).ToHaveText("edit-alpha")
	p.CSS(".card").Nth(1).Role("heading", "").Click()
	Expect(p.CSS(".card").Nth(1).Role("heading", "")).ToHaveText("Beta")
	Expect(p.Role("heading", "/^(Alpha|Beta)$/")).ToHaveCount(2)

	// Desktop and phone copies: only the visible one matches.
	Expect(p.Role("button", "Pay")).ToHaveCount(1)
	Expect(p.Role("button", "Pay").IncludeHidden()).ToHaveCount(2)
	p.Role("button", "Pay").Click()
	Expect(status).ToHaveText("pay-desktop")

	// Hidden from accessibility, zero size: not matched by default.
	Expect(p.Role("button", "Ghost")).ToBeHidden()
	Expect(p.Role("button", "Zero")).ToBeHidden()
	Expect(p.Role("button", "Zero").IncludeHidden()).ToHaveCount(1)
	Expect(p.Role("button", "Nope")).ToBeHidden()

	if n := p.Role("button", "Save").Count(); n != 2 {
		t.Fatalf("Count = %d, want 2", n)
	}
	if !p.Role("button", "Save").First().IsVisible() || p.Role("button", "Ghost").IsVisible() {
		t.Fatal("IsVisible is wrong")
	}
	if got := p.TestID("total").InnerText(); got != "Rp 12.000" {
		t.Fatalf("InnerText = %q", got)
	}
	if got := p.Placeholder("Search products").Attr("id"); got != "search" {
		t.Fatalf("Attr = %q", got)
	}
	if box := p.TestID("total").BoundingBox(); box.Width <= 0 || box.Height <= 0 {
		t.Fatalf("BoundingBox = %+v", box)
	}
	if p.Title() != "Locators" {
		t.Fatalf("Title = %q", p.Title())
	}
}

func TestStrictMode(t *testing.T) {
	t.Parallel()
	base := fixtures(t)
	var start time.Time
	f := expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: 5 * time.Second})
		p.Goto("/locators.html")
		start = time.Now()
		p.Role("button", "Save").Click()
	})
	mustContain(t, f.message(), "strict mode", `Role("button", "Save") matched 2 elements`, `<button> "Save"`, ".First()")
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("a strict mode violation must fail at once, it took %s", d)
	}

	f = expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: time.Second})
		p.Goto("/locators.html")
		Expect(p.Role("button", "Save")).ToHaveText("Save")
	})
	mustContain(t, f.message(), "strict mode")

	p := fixture(t, "locators.html")
	p.Role("button", "Save").First().Click()
	Expect(p.Role("status", "")).ToHaveText("save1")
	p.CSS("#strict").Role("button", "Save").Nth(1).Click()
	Expect(p.Role("status", "")).ToHaveText("save2")
}

func TestHiddenDiagnostics(t *testing.T) {
	t.Parallel()
	base := fixtures(t)
	f := expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: 700 * time.Millisecond})
		p.Goto("/locators.html")
		p.Role("button", "Zero").Click()
	})
	mustContain(t, f.message(), "timeout", "no visible element matches", `<button class="zero"> "Zero" 0x32 hidden (zero size)`)

	f = expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: 700 * time.Millisecond})
		p.Goto("/locators.html")
		p.CSS(".phone button").Click()
	})
	mustContain(t, f.message(), `display:none on <div class="phone">`)

	f = expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: 700 * time.Millisecond})
		p.Goto("/locators.html")
		p.Role("button", "Ghost").Click()
	})
	mustContain(t, f.message(), "hidden from accessibility")

	f = expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: 500 * time.Millisecond})
		p.Goto("/locators.html")
		p.Role("button", "Does not exist").Click()
	})
	mustContain(t, f.message(), `no element matches Role("button", "Does not exist")`)

	f = expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: 500 * time.Millisecond})
		p.Goto("/locators.html")
		Expect(p.TestID("total")).ToHaveText("Rp 13.000")
	})
	mustContain(t, f.message(), `ToHaveText("Rp 13.000") failed after 500ms: its text is "Rp 12.000"`)

	f = expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base})
		p.Goto("/locators.html")
		p.CSS("button[").Click()
	})
	mustContain(t, f.message(), "invalid CSS selector")

	f = expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base})
		p.Text("/(?=x)/")
	})
	mustContain(t, f.message(), "invalid regular expression")
}
