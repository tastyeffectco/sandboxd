// v1_dictation.go — local voice dictation (talk instead of typing). The
// recording is turned into text on this machine by internal/dictation; the
// audio and the text are never logged, audited or recorded as events.
package api

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/audit"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/dictation"
)

// maxDictationBytes caps one recording (25 MB is minutes of 16 kHz audio).
const maxDictationBytes = 25 << 20

const (
	msgDictationUnavailable = "Voice typing isn't available on this computer."
	msgDictationDownload    = "Dictation needs a one-time 18 MB download and it didn't finish: check the internet connection and try again."
	msgDictationNotWAV      = "That recording isn't a WAV file."
	msgDictationTooBig      = "That recording is too long. Try a shorter one."
	msgDictationFailed      = "Couldn't turn that recording into text. Try again."
)

type v1DictationStatus struct {
	Status          string   `json:"status"`
	Languages       []string `json:"languages"`
	DownloadBytes   int64    `json:"download_bytes"`
	DownloadedBytes int64    `json:"downloaded_bytes"`
	Error           string   `json:"error,omitempty"`
}

func (s *Server) dictationAvailable() bool { return s.Dictation != nil && s.Dictation.Supported() }

func (s *Server) dictationStatus() v1DictationStatus {
	st := s.Dictation.Status()
	out := v1DictationStatus{
		Status:          st.State,
		Languages:       dictation.Languages,
		DownloadBytes:   st.TotalBytes,
		DownloadedBytes: st.DownloadedBytes,
	}
	if st.State == dictation.StateFailed {
		// The raw cause is in the server log; the client gets plain words.
		out.Error = msgDictationDownload
	}
	return out
}

// v1GetDictation — GET /v1/dictation. Whether dictation is ready to use.
func (s *Server) v1GetDictation(w http.ResponseWriter, _ *http.Request) {
	if !s.dictationAvailable() {
		writeV1Err(w, http.StatusNotImplemented, "unsupported", msgDictationUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, s.dictationStatus())
}

// v1PrepareDictation — POST /v1/dictation/prepare. Starts the one-time
// download in the background (idempotent) and returns the status.
func (s *Server) v1PrepareDictation(w http.ResponseWriter, _ *http.Request) {
	if !s.dictationAvailable() {
		writeV1Err(w, http.StatusNotImplemented, "unsupported", msgDictationUnavailable)
		return
	}
	s.Dictation.Prepare()
	writeJSON(w, http.StatusAccepted, s.dictationStatus())
}

// v1Transcribe — POST /v1/transcribe?language=xx, body = a WAV recording.
// Downloads the model first if needed (the first call can take a few seconds).
func (s *Server) v1Transcribe(w http.ResponseWriter, r *http.Request) {
	if !s.dictationAvailable() {
		writeV1Err(w, http.StatusNotImplemented, "unsupported", msgDictationUnavailable)
		return
	}
	if r.ContentLength > maxDictationBytes {
		writeV1Err(w, http.StatusRequestEntityTooLarge, "too_large", msgDictationTooBig)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxDictationBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeV1Err(w, http.StatusRequestEntityTooLarge, "too_large", msgDictationTooBig)
			return
		}
		writeV1Err(w, http.StatusBadRequest, "invalid_request", "Couldn't read the recording. Try again.")
		return
	}
	if !dictation.IsWAV(body) {
		writeV1Err(w, http.StatusBadRequest, "invalid_request", msgDictationNotWAV)
		return
	}
	if err := s.Dictation.Ensure(r.Context()); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return // the client went away; the download carries on
		}
		writeV1Err(w, http.StatusConflict, "dictation_not_ready", msgDictationDownload)
		return
	}
	res, err := s.Dictation.Transcribe(r.Context(), body, r.URL.Query().Get("language"))
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		// err never carries the text; it is safe to log.
		if s.Log != nil {
			s.Log.Warn("dictation: transcribe failed", "bytes", len(body), "err", err.Error())
		}
		writeV1Err(w, http.StatusInternalServerError, "transcription_failed", msgDictationFailed)
		return
	}
	// Byte count only: never the audio or the text.
	s.auditAction(r, audit.Entry{Action: "dictation.transcribe", Detail: map[string]any{"bytes": len(body)}})
	writeJSON(w, http.StatusOK, res)
}
