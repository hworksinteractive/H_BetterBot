package homeassistant

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/startup"
)

// The robot page saves what the hub reports as in use. A saved file without a client id reads as an older
// version's, so a robot set up for the first time must save its own client id, and keep its names at the next start.
func TestFirstMQTTSetupSavesTheNamesInUse(t *testing.T) {
	dir := t.TempDir()
	runtime := filepath.Join(dir, "runtime.json")
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(fmt.Sprintf(`{"runtimePath":%q}`, runtime)), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := startup.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PassesPath = filepath.Join(dir, "passes")
	inUse := New(cfg, nil, nil, nil, nil, nil).CurrentMQTT()
	if inUse.ClientID != "hbetterbot-switchbot_s20" || inUse.BaseTopic != "hbetterbot" {
		t.Fatalf("in use before any setup: %+v", inUse)
	}
	inUse.Broker = "tcp://ha:1883"
	if err := startup.SaveMQTT(runtime, inUse); err != nil {
		t.Fatal(err)
	}
	next, err := startup.Read(path)
	if err != nil || next.MQTTClientID != "hbetterbot-switchbot_s20" || next.BaseTopic != "hbetterbot" || next.BrokerURL != "tcp://ha:1883" {
		t.Errorf("after the restart: topic %q client %q broker %q (%v)", next.BaseTopic, next.MQTTClientID, next.BrokerURL, err)
	}
}
