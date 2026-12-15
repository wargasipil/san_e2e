package san_e2e

import (
	"testing"
	"time"
)

func TestControlledInput(t *testing.T) {
	t.Parallel()
	p := fixture(t, "forms.html")
	in := p.Label("Controlled")
	in.Fill("hello")
	Expect(in).ToHaveValue("hello")
	Expect(p.CSS("#mirror")).ToHaveText("hello")
	in.Fill("bye") // replaces, does not append
	Expect(in).ToHaveValue("bye")
	Expect(p.CSS("#mirror")).ToHaveText("bye")
	in.Clear()
	Expect(in).ToHaveValue("")
	Expect(p.CSS("#mirror").IncludeHidden()).ToHaveText("") // an empty span has no width: hidden
	Expect(p.CSS("#mirror")).ToBeHidden()
	in.Type("abc")
	Expect(p.CSS("#mirror")).ToHaveText("abc")
	Expect(in).ToHaveValue("/^a.c$/")
}

func TestFillKinds(t *testing.T) {
	t.Parallel()
	p := fixture(t, "forms.html")
	p.Label("Comment").Fill("line 1\nline 2")
	Expect(p.Label("Comment")).ToHaveValue("line 1\nline 2")
	p.Label("Editor").Fill("new text")
	Expect(p.Label("Editor")).ToHaveText("new text")
	p.Label("Price").Fill("12.5")
	Expect(p.Label("Price")).ToHaveValue("12.5")
	p.Label("Expiry").Fill("2027-03-31")
	Expect(p.Label("Expiry")).ToHaveValue("2027-03-31")
	Expect(p.Role("status", "")).ToHaveText("expiry: 2027-03-31")

	base := fixtures(t)
	f := expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: 300 * time.Millisecond})
		p.Goto("/forms.html")
		p.Label("Read only").Fill("x")
	})
	mustContain(t, f.message(), "not editable")
	f = expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base})
		p.Goto("/forms.html")
		p.Label("Unit").Fill("x")
	})
	mustContain(t, f.message(), "use SelectOption")
}

func TestKeys(t *testing.T) {
	t.Parallel()
	p := fixture(t, "forms.html")
	status := p.Role("status", "")

	p.Press("F8") // a global shortcut
	Expect(status).ToHaveText("F8 pressed")

	p.Label("Note").Fill("buy milk")
	p.Label("Note").Press("Enter") // submits the form
	Expect(status).ToHaveText("submitted: buy milk")

	in := p.Label("Replace me")
	in.Focus()
	p.Press("End", "Control+A")
	in.Type("bye")
	Expect(in).ToHaveValue("bye")

	p.Label("Other").Focus()
	p.Press("Shift+Tab")
	var active string
	p.Evaluate(`document.activeElement.id`, &active)
	if active != "note" {
		t.Fatalf("Shift+Tab moved the focus to %q, want note", active)
	}
	p.Press("Tab")
	p.Evaluate(`document.activeElement.id`, &active)
	if active != "other" {
		t.Fatalf("Tab moved the focus to %q, want other", active)
	}
	p.Label("Note").Press("Control+A", "Backspace")
	Expect(p.Label("Note")).ToHaveValue("")
	p.Label("Note").Type("A b!")
	Expect(p.Label("Note")).ToHaveValue("A b!")
}

func TestCheckAndSelect(t *testing.T) {
	t.Parallel()
	p := fixture(t, "forms.html")
	agree := p.Label("I agree")
	Expect(agree).ToBeUnchecked()
	agree.Check()
	Expect(agree).ToBeChecked()
	agree.Check() // no-op: already checked
	Expect(agree).ToBeChecked()
	agree.Uncheck()
	Expect(agree).ToBeUnchecked()
	p.Role("checkbox", "I agree").Check()
	Expect(p.Role("checkbox", "I agree")).ToBeChecked()

	dark := p.Role("switch", "Dark mode")
	dark.Check()
	Expect(dark).ToBeChecked()
	Expect(dark).ToHaveAttr("aria-checked", "true")
	dark.Uncheck()
	Expect(dark).ToBeUnchecked()

	p.Role("radio", "Card").Check()
	Expect(p.Role("radio", "Card")).ToBeChecked()
	Expect(p.Role("radio", "Cash")).ToBeUnchecked()

	unit := p.Label("Unit")
	unit.SelectOption("box") // by value
	Expect(unit).ToHaveValue("box")
	Expect(p.Role("status", "")).ToHaveText("unit: box")
	unit.SelectOption("Strip") // by label
	Expect(unit).ToHaveValue("strip")

	base := fixtures(t)
	f := expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: 300 * time.Millisecond})
		p.Goto("/forms.html")
		p.Label("Unit").SelectOption("Crate")
	})
	mustContain(t, f.message(), `no option "Crate"`, `"Pieces"="pcs"`)
	f = expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: 300 * time.Millisecond})
		p.Goto("/forms.html")
		p.Label("Comment").Check()
	})
	mustContain(t, f.message(), "is not a checkbox")
}

func TestKeyEvents(t *testing.T) {
	for _, k := range []string{"F8", "Enter", "Escape", "Esc", "Tab", "Shift+Tab", "Control+A", "Ctrl+Shift+z", "ArrowDown", "a", "A", "1", "Space", "Delete", "Backspace", "Home", "Control++", "+"} {
		evs, err := keyEvents(k)
		if err != nil {
			t.Errorf("%s: %v", k, err)
			continue
		}
		if len(evs) < 2 {
			t.Errorf("%s: %d events", k, len(evs))
		}
	}
	for _, k := range []string{"Hyper+A", "NoSuchKey", "Control+"} {
		if _, err := keyEvents(k); err == nil {
			t.Errorf("%s: no error", k)
		}
	}
	evs, _ := keyEvents("Control+A")
	if len(evs) != 4 || evs[1].Key != "a" || evs[1].Modifiers != 2 || evs[1].Text != "" {
		t.Errorf("Control+A = %+v", evs)
	}
	evs, _ = keyEvents("Enter")
	if evs[0].Text != "\r" {
		t.Errorf("Enter must type \\r: %+v", evs[0])
	}
}
