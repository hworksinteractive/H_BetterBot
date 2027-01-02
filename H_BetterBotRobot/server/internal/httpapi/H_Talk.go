package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

// Speaker is the robot's loudspeaker (speaker.Speaker on the robot). A drive takes it: the robot's own voice is silent
// until the drive gives it back, and the driver's can be played.
type Speaker interface {
	Take() error
	GiveBack()
	// Talk plays what is written to it: 16-bit mono sound at 16 kHz.
	Talk() (io.WriteCloser, error)
}

// talkSilence is how long a talk may send nothing: the apps send the microphone all the time, pauses too.
const talkSilence = 10 * time.Second

// talk plays the driver's voice through the robot while somebody drives. The robot answers "talking" when it can be
// heard, then every message is a piece of sound, answered with "heard". Its own connection, so a stop never waits behind
// the sound; through a relay both share one line, so the apps send no more than what is soon answered.
func talk(w http.ResponseWriter, r *http.Request, speaker Speaker, signedOut func() bool, log *slog.Logger) {
	if speaker == nil {
		refuseDrive(w, "This robot's speaker can't be used.")
		return
	}
	if !driving() {
		refuseDrive(w, "Turn on Arm controls first.")
		return
	}
	upgrader := websocket.Upgrader{}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(16 << 10)
	say := func(word string) error {
		_ = ws.SetWriteDeadline(time.Now().Add(2 * time.Second))
		return ws.WriteMessage(websocket.TextMessage, []byte(word))
	}
	voice, err := speaker.Talk()
	if err != nil {
		log.Warn("talk", "err", err)
		_ = say("ended: The robot's speaker can't be used right now. Try again, or disarm the controls and arm them again.")
		return
	}
	defer voice.Close()
	if say("talking") != nil {
		return
	}
	log.Info("talking through the speaker", "remote", isRemoteCaller(r))
	for {
		_ = ws.SetReadDeadline(time.Now().Add(talkSilence))
		kind, sound, err := ws.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage || signedOut() {
			return
		}
		if _, err := voice.Write(sound); err != nil {
			_ = say("ended: The robot stopped playing your voice. Turn on Talk again.")
			return
		}
		if say("heard") != nil {
			return
		}
	}
}
