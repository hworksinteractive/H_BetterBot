package httpapi

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/startup"
)

// inUse is a Home Assistant connection with settings already in use.
type inUse struct {
	noBroker
	got *startup.MQTT
}

func (inUse) CurrentMQTT() startup.MQTT {
	return startup.MQTT{Broker: "tcp://old:1883", Password: "secret", BaseTopic: "hbetterbot", DiscoveryPrefix: "homeassistant",
		ClientID: "hbetterbot-switchbot_s20"}
}

func (m inUse) Reconfigure(s startup.MQTT) { *m.got = s }

// Blank fields keep what is in use, and the saved file says so: a blank topic in that file would mean an older
// version's default topic at the next start.
func TestSavingMQTTKeepsBlankFieldsAsTheyAre(t *testing.T) {
	runtime := filepath.Join(t.TempDir(), "runtime.json")
	var applied startup.MQTT
	srv, _ := newRigWith(t, func(d *Parts) {
		d.SavedMQTTFile = runtime
		d.MQTT = inUse{got: &applied}
	})
	token := tokenIn(t, postAs(t, srv, "/api/home/password/first", `{"password":"correct-horse"}`, ""))
	rec := ask(srv, "PUT", "/api/home/mqtt", `{"broker":"tcp://ha:1883","username":"u","password":"","baseTopic":"","discoveryPrefix":""}`, token)
	if rec.Code != 200 {
		t.Fatalf("PUT answered %d: %s", rec.Code, rec.Body)
	}
	want := startup.MQTT{Broker: "tcp://ha:1883", Username: "u", Password: "secret", BaseTopic: "hbetterbot", DiscoveryPrefix: "homeassistant",
		ClientID: "hbetterbot-switchbot_s20"}
	saved, err := startup.ReadSavedMQTT(runtime)
	if err != nil || saved != want || applied != want {
		t.Errorf("saved %+v (%v), applied %+v, want %+v", saved, err, applied, want)
	}
	if body := rec.Body.String(); !strings.Contains(body, `"baseTopic":"hbetterbot"`) || strings.Contains(body, "secret") || strings.Contains(body, "client") {
		t.Errorf("answer %s", rec.Body)
	}
}
