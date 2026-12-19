package webclip

import (
	"io"
	"net/http"
	"time"
)

func (s *Service) notifyLocked() {
	if s.changed != nil {
		close(s.changed)
		s.changed = nil
	}
}

// The stream carries only invalidations. Reading the new state goes through
// the usual authenticated endpoints and never extends an idle session.
func (s *Service) events(w http.ResponseWriter, r *http.Request) {
	if s.opts.ListChanged == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	select {
	case s.watchers <- struct{}{}:
		defer func() { <-s.watchers }()
	default:
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	controller := http.NewResponseController(w)
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	event := "data: refresh\n\n"
	for s.allowed(r, false) {
		history := s.opts.ListChanged()
		s.mu.Lock()
		if s.changed == nil {
			s.changed = make(chan struct{})
		}
		changed := s.changed
		s.mu.Unlock()
		_ = controller.SetWriteDeadline(time.Now().Add(20 * time.Second))
		if _, err := io.WriteString(w, event); err != nil || controller.Flush() != nil {
			return
		}
		event = "data: refresh\n\n"
		select {
		case <-r.Context().Done():
			return
		case <-history:
		case <-changed:
		case <-ticker.C:
			event = ": heartbeat\n\n"
		}
	}
}
