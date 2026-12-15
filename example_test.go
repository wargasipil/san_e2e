package san_e2e_test

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/wargasipil/san_e2e"
)

// The package's TestMain (in main_test.go) calls san_e2e.Main, so every test
// of the binary shares one browser. In your own package write:
//
//	func TestMain(m *testing.M) { os.Exit(san_e2e.Main(m, san_e2e.Options{})) }

// exampleApp is a tiny app with a login form, an API and a dashboard. A real
// app would be its built SPA served with san_e2e.SPAHandler.
func exampleApp() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Email, Password string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.Password != "secret" {
			http.Error(w, "wrong password", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"token": "tok-" + in.Email})
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, examplePage)
	})
	return mux
}

const examplePage = `<!doctype html>
<html><head><meta charset="utf-8"><title>Shop</title></head>
<body>
<div id="app"></div>
<script>
const app = document.getElementById('app');
function render() {
  const token = localStorage.getItem('token');
  if (location.pathname === '/dashboard' && token) {
    app.innerHTML = '<h1>Dashboard</h1><p role="status">Signed in with ' + token + '</p>';
    return;
  }
  app.innerHTML = '<h1>Sign in</h1><form>' +
    '<label for="email">Email</label><input id="email" type="email">' +
    '<label for="pw">Password</label><input id="pw" type="password">' +
    '<button>Sign in</button><p role="alert"></p></form>';
  app.querySelector('form').onsubmit = async (e) => {
    e.preventDefault();
    const res = await fetch('/api/login', {method: 'POST', body: JSON.stringify({
      Email: document.getElementById('email').value, Password: document.getElementById('pw').value})});
    if (!res.ok) { app.querySelector('[role=alert]').textContent = await res.text(); return; }
    localStorage.setItem('token', (await res.json()).token);
    history.pushState({}, '', '/dashboard');
    render();
  };
}
render();
</script>
</body></html>`

// TestExampleLogin logs in through the form, like a user.
func TestExampleLogin(t *testing.T) {
	t.Parallel()
	base := san_e2e.ServeHandler(t, exampleApp())
	p := san_e2e.NewPage(t, san_e2e.PageOptions{BaseURL: base, FailOnConsoleError: true})

	p.Goto("/")
	p.Label("Email").Fill("owner@example.com")
	p.Label("Password").Fill("wrong")
	p.Role("button", "Sign in").Click()
	san_e2e.Expect(p.Role("alert", "")).ToHaveText("wrong password")

	p.Label("Password").Fill("secret")
	p.Label("Password").Press("Enter")
	p.ExpectURL(`/dashboard$`)
	san_e2e.Expect(p.Role("heading", "Dashboard")).ToBeVisible()
	san_e2e.Expect(p.Role("status", "")).ToContainText("tok-owner@example.com")
}

// TestExampleSeededLogin skips the form: the token goes into localStorage
// before the app's first script runs, as if the user had logged in.
func TestExampleSeededLogin(t *testing.T) {
	t.Parallel()
	base := san_e2e.ServeHandler(t, exampleApp())
	p := san_e2e.NewPage(t, san_e2e.PageOptions{
		BaseURL:      base,
		LocalStorage: map[string]string{"token": "tok-seeded"},
		Viewport:     san_e2e.Phone,
	})
	p.Goto("/dashboard")
	san_e2e.Expect(p.Role("status", "")).ToHaveText("Signed in with tok-seeded")
}
