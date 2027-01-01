package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A robot set up with allowCloudOff false keeps the cloud on; the refusal happens before the system is touched.
func TestCloudOffCanBeForbidden(t *testing.T) {
	put := func(allow bool) *httptest.ResponseRecorder {
		srv, d := newRigWith(t, func(d *Parts) { d.AllowCloudOff = allow })
		return ask(srv, "PUT", "/api/home/cloud", `{"enabled":false}`, signedIn(t, d))
	}
	if rec := put(false); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "This robot is set up to keep the cloud on.") {
		t.Errorf("forbidden: got %d %s, want 403 and the sentence", rec.Code, rec.Body.String())
	}
	// allowed, it reaches the system, which has no local cloud here: refused, nothing changed
	if rec := put(true); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "the local cloud isn't running") {
		t.Errorf("allowed: got %d %s, want 409 and the system's sentence", rec.Code, rec.Body.String())
	}
}
