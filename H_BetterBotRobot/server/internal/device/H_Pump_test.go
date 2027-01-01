package device

import (
	"testing"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/bot"
)

func TestLoadedPumpStepsReadsSweepbotLog(t *testing.T) {
	log := "[I] motor_module 蠕动泵4档 duty:200, open_time:400, close_time:15000\n" +
		"[I] motor_module 蠕动泵5档 duty:200, open_time:600, close_time:11000\n" +
		"unrelated line\n"
	got := loadedPumpSteps(log)
	if got[4] != (bot.PumpStep{Duty: 200, OnMs: 400, OffMs: 15000}) || got[5] != (bot.PumpStep{Duty: 200, OnMs: 600, OffMs: 11000}) || len(got) != 2 {
		t.Fatalf("parsed %+v", got)
	}
	if len(loadedPumpSteps("nothing here")) != 0 {
		t.Fatal("matched an unrelated log")
	}
}
