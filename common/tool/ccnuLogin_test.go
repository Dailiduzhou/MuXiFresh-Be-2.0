package tool

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCCNULogin(t *testing.T) {
	for _, password := range []string{"ordinary", "a&b=c%20+d"} {
		t.Run(password, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					http.SetCookie(w, &http.Cookie{Name: "initial", Value: "yes"})
					io.WriteString(w, `<body id="cas"><script src="/cas/js;jsessionid=SESSION"></script><div class="logo"><input name="lt" value="lt-1"/></div></body>`)
					return
				}
				if _, err := r.Cookie("initial"); err != nil {
					t.Error(err)
				}
				if c, err := r.Cookie("JSESSIONID"); err != nil || c.Value != "SESSION" {
					t.Error(c, err)
				}
				if r.Method != "POST" || r.URL.Path != "/cas/login;jsessionid=SESSION" || r.PostFormValue("username") != "123" || r.PostFormValue("password") != password || r.PostFormValue("lt") != "lt-1" {
					t.Error("unexpected request")
				}
				http.SetCookie(w, &http.Cookie{Name: "authenticated", Value: "yes"})
			}))
			defer server.Close()
			if !ccnuLogin(context.Background(), server.URL, "123", password) {
				t.Fatal("login failed")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if CCNULoginWithContext(ctx, "123", "secret") {
		t.Fatal("cancelled login succeeded")
	}
}

func TestParseCasLogin(t *testing.T) {
	validHTML := `<html><body id="cas">` +
		`<script src="//cdnjs.cloudflare.com/ajax/libs/html5shiv/3.6.1/html5shiv.js"></script>` +
		`<script src="/cas/js/jquery.min.js;jsessionid=SESSION123"></script>` +
		`<script src="/cas/js/cas.js;jsessionid=SESSION123"></script>` +
		`<div class="logo"><input name="username"/><input name="password"/><input name="lt" value="LT-12345"/></div>` +
		`</body></html>`

	captchaHTML := `<html><body id="cas">` +
		`<script src="/cas/js/jquery.min.js;jsessionid=SESSION123"></script>` +
		`<script src="/cas/js/cas.js;jsessionid=SESSION123"></script>` +
		`<div class="logo"><input name="username"/><input name="password"/><input name="captcha"/><input name="lt" value="LT-999"/></div>` +
		`</body></html>`

	cases := []struct {
		name   string
		html   string
		ok     bool
		wantJS string
		wantST string
	}{
		{"empty", "", false, "", ""},
		{"short", "<html><body></body></html>", false, "", ""},
		{"no-cas", "<html><body><div>hello</div></body></html>", false, "", ""},
		{"no-jsessionid", `<html><body id="cas"><script src="/cas/js/cas.js"></script><div class="logo"><input name="lt" value="LT-1"/></div></body></html>`, false, "", ""},
		{"empty-jsessionid", `<html><body id="cas"><script src="/cas/js/cas.js;jsessionid="></script><div class="logo"><input name="lt" value="LT-1"/></div></body></html>`, false, "", ""},
		{"jsessionid-trailing", `<html><body id="cas"><script src="/cas/js/cas.js;jsessionid=S1;other=2"></script><div class="logo"><input name="lt" value="LT-1"/></div></body></html>`, true, "S1", "LT-1"},
		{"jsessionid-uppercase", `<html><body id="cas"><script src="/cas/js/cas.js;JSESSIONID=S9"></script><div class="logo"><input name="lt" value="LT-1"/></div></body></html>`, true, "S9", "LT-1"},
		{"jsessionid-query", `<html><body id="cas"><script src="/cas/js/cas.js;jsessionid=S1?foo=1"></script><div class="logo"><input name="lt" value="LT-1"/></div></body></html>`, true, "S1", "LT-1"},
		{"jsessionid-boundary", `<html><body id="cas"><script src="/cas/js/foojsessionid=BAD;jsessionid=GOOD"></script><div class="logo"><input name="lt" value="LT-1"/></div></body></html>`, true, "GOOD", "LT-1"},
		{"no-logo", `<html><body id="cas"><script src="/cas/js/cas.js;jsessionid=S1"></script><div>no logo</div></body></html>`, false, "", ""},
		{"no-lt", `<html><body id="cas"><script src="/cas/js/cas.js;jsessionid=S1"></script><div class="logo"><input/><input/><input value="x"/></div></body></html>`, false, "", ""},
		{"empty-lt-value", `<html><body id="cas"><script src="/cas/js/cas.js;jsessionid=S1"></script><div class="logo"><input name="lt" value=""/></div></body></html>`, false, "", ""},
		{"lt-no-value-attr", `<html><body id="cas"><script src="/cas/js/cas.js;jsessionid=S1"></script><div class="logo"><input name="lt"/></div></body></html>`, false, "", ""},
		{"valid", validHTML, true, "SESSION123", "LT-12345"},
		{"captcha-shift", captchaHTML, true, "SESSION123", "LT-999"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			js, st, ok := parseCasLogin(tc.html)
			if ok != tc.ok {
				t.Fatalf("expected ok=%v, got %v (js=%q st=%q)", tc.ok, ok, js, st)
			}
			if tc.ok && (js != tc.wantJS || st != tc.wantST) {
				t.Fatalf("expected js=%q st=%q, got js=%q st=%q", tc.wantJS, tc.wantST, js, st)
			}
		})
	}
}
