package controller

import (
	"encoding/json"
	"strings"
	"testing"
)

// Firmware v1.1.074 writes labels.json without uuid/version; a resubmit must keep that shape.
func TestLabelsKeepTheDeviceShape(t *testing.T) {
	var l LabelSet
	if err := json.Unmarshal([]byte(`{"data":[{"id":"ROOM_1","name":"D","geometry":[0,0,1,0,1,1],"graph":[]}]}`), &l); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(l)
	if strings.Contains(string(out), `"uuid"`) || strings.Contains(string(out), `"version"`) {
		t.Fatalf("added fields the device did not write: %s", out)
	}
	l.UUID, l.Version = "u", "1.0"
	out, _ = json.Marshal(l)
	if !strings.Contains(string(out), `"uuid":"u"`) || !strings.Contains(string(out), `"version":"1.0"`) {
		t.Fatalf("dropped fields a device did write: %s", out)
	}
}
