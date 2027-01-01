package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/roomorder"
)

// PUT /api/rooms/order saves the order and answers with the rooms in it; GET /api/rooms
// (the app and the web page) then lists them that way; through the tunnel too.
func TestRoomOrderRoute(t *testing.T) {
	_, d := newRig(t)
	order := &roomorder.Store{Path: filepath.Join(t.TempDir(), "room_order.json")}
	mapRooms := []bot.Room{{ID: "ROOM_001", Name: "Bathroom"}, {ID: "ROOM_002", Name: "Kitchen"}, {ID: "ROOM_009", Name: "Living room"}}
	d.RoomOrder = order
	d.Rooms = func() []bot.Room { return order.Apply(mapRooms) }
	srv := New(d)
	token := signedIn(t, d)
	do := func(method, path, body, from string) *httptest.ResponseRecorder {
		req := lanRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		req.RemoteAddr = from
		rec := serve(srv, req)
		return rec
	}
	names := func(rec *httptest.ResponseRecorder) string {
		var out []Room
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		var n []string
		for _, r := range out {
			n = append(n, r.Name)
		}
		return strings.Join(n, ",")
	}
	rec := do("PUT", "/api/rooms/order", `{"ids":["ROOM_009","ROOM_001"]}`, "127.0.0.1:5000") // away from home: through the tunnel
	if rec.Code != http.StatusOK || names(rec) != "Living room,Bathroom,Kitchen" {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if got := names(do("GET", "/api/rooms", "", "192.168.1.20:4000")); got != "Living room,Bathroom,Kitchen" {
		t.Fatalf("list: %s", got)
	}
	if rec := do("PUT", "/api/rooms/order", `{"ids":["ROOM_001","ROOM_001"]}`, "192.168.1.20:4000"); rec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate accepted: %d", rec.Code)
	}
	if got := names(do("GET", "/api/rooms", "", "192.168.1.20:4000")); got != "Living room,Bathroom,Kitchen" {
		t.Fatalf("a refused save changed the order: %s", got)
	}
}
