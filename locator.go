package san_e2e

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Locator finds elements in a page. It is a description, not an element: it
// is resolved again for every action and every poll of an assertion, so it
// survives re-renders. Locators are immutable; every method returns a new
// one, so a base locator can be shared:
//
//	row := p.CSS("tr").Filter("Paracetamol")
//	row.Role("button", "Edit").Click()
//
// By default a locator matches VISIBLE elements only (attached, rendered,
// with a non-zero size; for Role also not aria-hidden or inert). An app that renders a
// desktop and a phone copy of the same control therefore matches one of them.
// IncludeHidden turns this off.
//
// Actions and assertions on a locator are strict: when it matches more than
// one element they fail with the list of matches. Use First, Last or Nth, or
// a narrower locator.
type Locator struct {
	p       *Page
	steps   []step
	hidden  bool
	timeout time.Duration
}

type step struct {
	kind string // role css testid text label placeholder filter nth
	arg  string
	m    *match
	n    int
	desc string
}

// match is a text matcher: exact after whitespace normalization, a substring,
// or a regular expression.
type match struct {
	K  string `json:"k"` // exact, contains, re
	S  string `json:"s"`
	F  string `json:"f,omitempty"` // JavaScript flags of a regular expression
	re *regexp.Regexp
}

var reLiteral = regexp.MustCompile(`^/(.*)/([imsu]*)$`)

// parseMatch reads s as "/pattern/flags" or a plain string; plain strings are
// exact (or a substring when contains is true).
func parseMatch(s string, contains bool) (*match, error) {
	if m := reLiteral.FindStringSubmatch(s); m != nil && len(s) > 2 {
		goFlags := strings.ReplaceAll(m[2], "u", "")
		expr := m[1]
		if goFlags != "" {
			expr = "(?" + goFlags + ")" + expr
		}
		re, err := regexp.Compile(expr)
		if err != nil {
			return nil, fmt.Errorf("invalid regular expression %s: %v (use the subset that Go and JavaScript share)", s, err)
		}
		return &match{K: "re", S: m[1], F: m[2], re: re}, nil
	}
	if contains {
		return &match{K: "contains", S: s}, nil
	}
	return &match{K: "exact", S: s}, nil
}

func normSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// matchGo matches like the engine does, for names computed in Go.
func (m *match) matchGo(s string) bool {
	s = normSpace(s)
	switch m.K {
	case "re":
		return m.re.MatchString(s)
	case "contains":
		return strings.Contains(s, normSpace(m.S))
	}
	return s == normSpace(m.S)
}

func (l Locator) add(s step) Locator {
	n := l
	n.steps = append(slices.Clip(l.steps), s)
	return n
}

func (l Locator) addMatch(kind, fn, text string, contains bool) Locator {
	l.p.t.Helper()
	m, err := parseMatch(text, contains)
	if err != nil {
		l.p.t.Fatalf("san_e2e: %s(%q): %v", fn, text, err)
	}
	return l.add(step{kind: kind, m: m, desc: fmt.Sprintf("%s(%q)", fn, text)})
}

// String describes the locator the way it was built, for messages.
func (l Locator) String() string {
	parts := make([]string, 0, len(l.steps)+1)
	for _, s := range l.steps {
		parts = append(parts, s.desc)
	}
	if l.hidden {
		parts = append(parts, "IncludeHidden()")
	}
	if len(parts) == 0 {
		return "Page"
	}
	return strings.Join(parts, ".")
}

// Page is the page of the locator.
func (l Locator) Page() *Page { return l.p }

func (p *Page) root() Locator { return Locator{p: p} }

// Role finds elements by their ARIA role and accessible name, as Chrome
// computes them (the same values the DevTools Accessibility pane shows):
// implicit roles count, so a <button> is a "button" and an <a href> a "link".
// name matches the accessible name exactly after whitespace normalization, or
// as a regular expression in the form "/pattern/flags". An empty name
// matches any name.
//
//	p.Role("button", "Simpan")
//	p.Role("button", `/^XX.* · /`)
func (p *Page) Role(role, name string) Locator { p.t.Helper(); return p.root().Role(role, name) }

// Label finds form controls (input, textarea, select, contenteditable and
// the ARIA widget roles) by their label: a <label for>, a wrapping <label>,
// aria-labelledby or aria-label. Matching is as for Role.
func (p *Page) Label(text string) Locator { p.t.Helper(); return p.root().Label(text) }

// Text finds the innermost elements whose text matches: exact after
// whitespace normalization, or "/pattern/flags". <input type=button|submit>
// match by their value.
func (p *Page) Text(text string) Locator { p.t.Helper(); return p.root().Text(text) }

// Placeholder finds inputs and textareas by their placeholder attribute.
func (p *Page) Placeholder(text string) Locator { p.t.Helper(); return p.root().Placeholder(text) }

// TestID finds elements by their data-testid attribute (exact).
func (p *Page) TestID(id string) Locator { return p.root().TestID(id) }

// CSS finds elements by a CSS selector.
func (p *Page) CSS(selector string) Locator { return p.root().CSS(selector) }

// Role finds elements with the role and name inside the elements of l. See
// Page.Role.
func (l Locator) Role(role, name string) Locator {
	l.p.t.Helper()
	s := step{kind: "role", arg: role, desc: fmt.Sprintf("Role(%q, %q)", role, name)}
	if name != "" {
		m, err := parseMatch(name, false)
		if err != nil {
			l.p.t.Fatalf("san_e2e: Role(%q, %q): %v", role, name, err)
		}
		s.m = m
	} else {
		s.desc = fmt.Sprintf("Role(%q)", role)
	}
	return l.add(s)
}

// Label finds form controls by label inside the elements of l.
func (l Locator) Label(text string) Locator {
	l.p.t.Helper()
	return l.addMatch("label", "Label", text, false)
}

// Text finds elements by text inside the elements of l.
func (l Locator) Text(text string) Locator {
	l.p.t.Helper()
	return l.addMatch("text", "Text", text, false)
}

// Placeholder finds inputs by placeholder inside the elements of l.
func (l Locator) Placeholder(text string) Locator {
	l.p.t.Helper()
	return l.addMatch("placeholder", "Placeholder", text, false)
}

// TestID finds elements by data-testid inside the elements of l.
func (l Locator) TestID(id string) Locator {
	return l.add(step{kind: "testid", arg: id, desc: fmt.Sprintf("TestID(%q)", id)})
}

// CSS finds elements by a CSS selector inside the elements of l.
func (l Locator) CSS(selector string) Locator {
	return l.add(step{kind: "css", arg: selector, desc: fmt.Sprintf("CSS(%q)", selector)})
}

// Filter keeps the elements whose text contains text (after whitespace
// normalization, case sensitive), or matches "/pattern/flags".
func (l Locator) Filter(hasText string) Locator {
	l.p.t.Helper()
	return l.addMatch("filter", "Filter", hasText, true)
}

// Nth keeps the i-th visible match, from 0. A negative i counts from the end:
// -1 is the last.
func (l Locator) Nth(i int) Locator {
	return l.add(step{kind: "nth", n: i, desc: "Nth(" + strconv.Itoa(i) + ")"})
}

// First is Nth(0).
func (l Locator) First() Locator {
	return l.add(step{kind: "nth", n: 0, desc: "First()"})
}

// Last is Nth(-1).
func (l Locator) Last() Locator {
	return l.add(step{kind: "nth", n: -1, desc: "Last()"})
}

// IncludeHidden makes the locator match hidden elements too.
func (l Locator) IncludeHidden() Locator {
	n := l
	n.hidden = true
	return n
}

// WithTimeout sets how long actions and assertions on this locator wait.
func (l Locator) WithTimeout(d time.Duration) Locator {
	n := l
	n.timeout = d
	return n
}

func (l Locator) waitTime() time.Duration {
	if l.timeout > 0 {
		return l.timeout
	}
	return l.p.timeout
}
