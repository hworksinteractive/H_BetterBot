package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

// A request field the robot doesn't know is refused, never dropped: an app sending a key the robot renamed would
// otherwise get a zero value with no error.
func TestUnknownRequestFieldsAreRefused(t *testing.T) {
	srv, _ := newRig(t)
	if rec := postAs(t, srv, "/api/home/password/first", `{"password":"correct-horse","pasword":"x"}`, ""); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "pasword") {
		t.Fatalf("setup with an unknown field: %d %s, want 400", rec.Code, rec.Body.String())
	}
	token := tokenIn(t, postAs(t, srv, "/api/home/password/first", `{"password":"correct-horse"}`, ""))
	if rec := postAs(t, srv, "/api/cleaning/rooms", `{"rooms":["1"],"romos":["2"]}`, token); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "romos") {
		t.Errorf("clean with an unknown field: %d %s, want 400", rec.Code, rec.Body.String())
	}
}
