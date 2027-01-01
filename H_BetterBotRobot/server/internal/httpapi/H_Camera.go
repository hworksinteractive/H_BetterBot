package httpapi

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os/exec"
	"strconv"
	"sync/atomic"
	"time"
)

const (
	cameraDevice = "/dev/video1"
	frameWidth   = 640
	frameHeight  = 480
)

var cameraSlot = make(chan struct{}, 1)
var cameraSession atomic.Uint64

// cameraLive streams the camera as JPEG frames until the viewer leaves or signedOut says the password changed.
func cameraLive(w http.ResponseWriter, r *http.Request, signedOut func() bool, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		http.Error(w, "camera preview requires a same-origin request", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	select {
	case cameraSlot <- struct{}{}:
		defer func() { <-cameraSlot }()
	default:
		logger.Debug("camera request rejected", "reason", "capture already active")
		http.Error(w, "Somebody else is watching the camera right now.", http.StatusConflict)
		return
	}
	using.set(&using.camera, remoteCaller(r))
	defer using.clear(&using.camera)
	session := cameraSession.Add(1)
	w.Header().Set("X-Camera-Session", strconv.FormatUint(session, 10))
	log := logger.With("camera_session", session)
	started := time.Now()
	var frames int
	reason := "closed"
	var frameTimeout atomic.Bool
	log.Info("camera stream starting", "remote", remoteCaller(r))
	defer func() {
		if frameTimeout.Load() {
			reason = "capture watchdog expired"
		} else if r.Context().Err() != nil {
			reason = "client disconnected"
		}
		log.Info("camera stream ended", "reason", reason, "frames_sent", frames, "duration", time.Since(started))
	}()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	writer := http.NewResponseController(w)
	if err := writer.SetWriteDeadline(time.Now().Add(8 * time.Second)); err != nil {
		log.Warn("camera write deadline unavailable", "error", err)
	}
	// Close an abandoned capture even if its reader never receives a frame.
	watchdog := time.AfterFunc(6*time.Second, func() {
		frameTimeout.Store(true)
		cancel()
	})
	defer watchdog.Stop()
	probe := exec.CommandContext(ctx, "fuser", "-s", cameraDevice)
	var status *exec.ExitError
	if err := probe.Run(); !errors.As(err, &status) || status.ExitCode() != 1 || ctx.Err() != nil {
		reason = "camera device busy or unavailable"
		http.Error(w, "camera is busy or unavailable", http.StatusServiceUnavailable)
		return
	}
	capture := exec.CommandContext(ctx, "v4l2-ctl", "-d", cameraDevice, "--stream-mmap=3", "--stream-to=-")
	raw, err := capture.StdoutPipe()
	if err == nil {
		err = capture.Start()
	}
	if err != nil {
		reason = "capture start: " + err.Error()
		http.Error(w, "could not open camera", http.StatusServiceUnavailable)
		return
	}
	defer func() {
		cancel()
		_ = capture.Wait()
	}()
	frame := make([]byte, frameWidth*frameHeight*3/2)
	if _, err := io.ReadFull(raw, frame); err != nil {
		reason = "first frame: " + err.Error()
		http.Error(w, "camera did not return a frame", http.StatusServiceUnavailable)
		return
	}
	watchdog.Reset(6 * time.Second)
	pixels := frameWidth * frameHeight
	colorFrame := image.NewYCbCr(image.Rect(0, 0, frameWidth, frameHeight), image.YCbCrSubsampleRatio420)
	colorFrame.Y = frame[:pixels]
	// From outside the home: fewer, lighter frames (about half the data), so a
	// phone line keeps up and the relay never has to drop a viewer it can't feed.
	interval, quality := 125*time.Millisecond, 70
	if remoteCaller(r) {
		interval, quality = 166*time.Millisecond, 55
	}
	stream := multipart.NewWriter(w)
	defer stream.Close()
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary="+stream.Boundary())
	var next time.Time
	var encoded bytes.Buffer
	for {
		if now := time.Now(); !now.Before(next) {
			if signedOut() {
				reason = "the password was changed"
				return
			}
			watchdog.Reset(6 * time.Second)
			// NV12 stores alternating Cb/Cr samples after the full-size Y plane.
			for i := range colorFrame.Cb {
				colorFrame.Cb[i] = frame[pixels+2*i]
				colorFrame.Cr[i] = frame[pixels+2*i+1]
			}
			encoded.Reset()
			if err := jpeg.Encode(&encoded, colorFrame, &jpeg.Options{Quality: quality}); err != nil {
				reason = "JPEG encode: " + err.Error()
				return
			}
			next = now.Add(interval)
			if err := writer.SetWriteDeadline(now.Add(2 * time.Second)); err != nil && frames == 0 {
				log.Warn("camera cannot renew write deadline", "error", err)
			}
			// X-Frame-Time (unix ms) lets a viewer far away spot video that queued up on a slow line.
			part, err := stream.CreatePart(textproto.MIMEHeader{
				"Content-Type": {"image/jpeg"}, "Content-Length": {strconv.Itoa(encoded.Len())},
				"X-Frame-Time": {strconv.FormatInt(now.UnixMilli(), 10)},
			})
			if err != nil {
				reason = "HTTP frame header: " + err.Error()
				return
			}
			if _, err := encoded.WriteTo(part); err != nil {
				reason = "HTTP frame write: " + err.Error()
				return
			}
			if err := writer.Flush(); err != nil {
				reason = "HTTP flush: " + err.Error()
				return
			}
			frames++
		}
		if _, err := io.ReadFull(raw, frame); err != nil {
			reason = "camera pipe: " + err.Error()
			return
		}
	}
}
