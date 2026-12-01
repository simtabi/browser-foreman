package api

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/simtabi/browser-foreman/src/internal/store"
)

// Over HTTPS, the cookie that ends a session is Secure like the one that started it, so the browser lets it replace
// that cookie; over plain http it cannot be.
func TestSignOutClearsTheCookieWithTheSameSecureFlag(t *testing.T) {
	s := accountsServer(t)
	p := pw(t)
	addUser(t, s, "ada", store.RoleOwner, p)
	h := s.Handler()
	for _, overTLS := range []bool{true, false} {
		_, sess := signIn(t, h, "ada", p)
		r := httptest.NewRequest("POST", "/api/v1/auth/signout", nil)
		r.Host = host
		r.AddCookie(sess.cookie)
		if overTLS {
			r.TLS = &tls.ConnectionState{}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var cleared *http.Cookie
		for _, c := range w.Result().Cookies() {
			if c.Name == SessionCookie {
				cleared = c
			}
		}
		if w.Code != 204 || cleared == nil || cleared.MaxAge >= 0 || cleared.Secure != overTLS {
			t.Fatalf("over TLS %v: %d, cleared %+v; want the cookie removed with Secure %v", overTLS, w.Code, cleared, overTLS)
		}
	}
}
