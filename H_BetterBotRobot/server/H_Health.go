package main

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/software"
)

// An update proves itself by still serving 45 s after its start: its own status with its own version, and the page.
// One that doesn't within 2 minutes exits, and the boot loop goes back to the previous build.
const (
	healthyAfter = 45 * time.Second
	healthGiveUp = 2 * time.Minute
	healthEvery  = 3 * time.Second
)

// confirmWhenServing clears a new build's update marker once it serves. Nothing to do when no update is waiting.
func confirmWhenServing(addr string, updater *software.Installer, log *slog.Logger) {
	if !updater.Pending() {
		return
	}
	base, err := ownAddress(addr)
	if err != nil {
		log.Error("update health check: bad web address", "addr", addr, "err", err)
		return
	}
	client := &http.Client{Timeout: 5 * time.Second}
	for started := time.Now(); time.Since(started) < healthGiveUp; {
		time.Sleep(healthEvery)
		if serves(client, base, version) && time.Since(started) >= healthyAfter {
			updater.MarkGood()
			return
		}
	}
	log.Error("the updated build never served its page; exiting so the boot loop goes back to the previous one")
	os.Exit(1)
}

// ownAddress is where this program reaches its own web server: the address it listens on, or loopback when that is
// every address.
func ownAddress(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if host == "" || net.ParseIP(host).IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port), err
}

// serves says whether base answers as the build of this version: its status names the version and the page loads.
func serves(client *http.Client, base, version string) bool {
	resp, err := client.Get(base + "/api/robot")
	if err != nil {
		return false
	}
	var status struct {
		Version string `json:"version"`
	}
	err = json.NewDecoder(resp.Body).Decode(&status)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || status.Version != version {
		return false
	}
	page, err := client.Get(base + "/")
	if err != nil {
		return false
	}
	page.Body.Close()
	return page.StatusCode == http.StatusOK
}
