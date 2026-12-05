package httpapi

import (
	"net/http"
	"os"
	"strings"
)

// signupDisabled reports whether public self-registration is turned off.
// Leave DISABLE_SIGNUP unset to create the first admin account, then set
// DISABLE_SIGNUP=true; new members join by invitation (later through SSO).
func signupDisabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("DISABLE_SIGNUP"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// guardSignup wraps a registration handler and answers 403 while signup is disabled.
func guardSignup(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if signupDisabled() {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"type":"about:blank","title":"Signup disabled","status":403,"detail":"Self-registration is disabled on this server. Ask an administrator for an invitation."}`))
			return
		}
		next(w, r)
	}
}
