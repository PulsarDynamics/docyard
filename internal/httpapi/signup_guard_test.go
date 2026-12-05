package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuardSignup(t *testing.T) {
	ok := guardSignup(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusCreated) })

	t.Setenv("DISABLE_SIGNUP", "")
	rec := httptest.NewRecorder()
	ok(rec, httptest.NewRequest(http.MethodPost, "/auth/register", nil))
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup enabled: got %d, want 201", rec.Code)
	}

	t.Setenv("DISABLE_SIGNUP", "true")
	rec = httptest.NewRecorder()
	ok(rec, httptest.NewRequest(http.MethodPost, "/auth/register", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("signup disabled: got %d, want 403", rec.Code)
	}
}
