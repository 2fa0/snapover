package main

import (
	"fmt"
	"math"
	"time"
)

const (
	speedSampleMinInterval = 150 * time.Millisecond
	speedETAMinElapsed     = time.Second
	speedStallTimeout      = 4 * time.Second
	speedEMAAlpha          = 0.3
)

// speedTracker computes an EMA-smoothed byte rate from local progress events.
// It stays quiet until enough time and samples have accumulated, and resets on
// pause, reconnect, or backward offsets.
type speedTracker struct {
	startAt  time.Time
	lastAt   time.Time
	lastDone int64
	rate     float64
	samples  int
}

func (s *speedTracker) Reset() {
	*s = speedTracker{}
}

func (s *speedTracker) Sample(now time.Time, done int64) {
	if done < 0 {
		return
	}
	if s.lastAt.IsZero() || done < s.lastDone {
		s.startAt = now
		s.lastAt = now
		s.lastDone = done
		s.rate = 0
		s.samples = 0
		return
	}
	if done == s.lastDone {
		return
	}
	dt := now.Sub(s.lastAt)
	if dt < speedSampleMinInterval {
		return
	}
	if dt > speedStallTimeout {
		// Treat a long pause between callbacks as a fresh sampling window.
		s.startAt = now
		s.lastAt = now
		s.lastDone = done
		s.rate = 0
		s.samples = 0
		return
	}
	inst := float64(done-s.lastDone) / dt.Seconds()
	if s.samples == 0 {
		s.rate = inst
	} else {
		s.rate = speedEMAAlpha*inst + (1-speedEMAAlpha)*s.rate
	}
	s.samples++
	s.lastAt = now
	s.lastDone = done
}

func (s *speedTracker) Rate(now time.Time) (float64, bool) {
	if s.samples < 1 || s.rate <= 0 || s.lastAt.IsZero() || now.Sub(s.lastAt) > speedStallTimeout {
		return 0, false
	}
	return s.rate, true
}

func (s *speedTracker) StallIn(now time.Time) (time.Duration, bool) {
	if _, ok := s.Rate(now); !ok {
		return 0, false
	}
	d := s.lastAt.Add(speedStallTimeout).Sub(now)
	if d <= 0 {
		return 0, false
	}
	return d + 50*time.Millisecond, true
}

func (s *speedTracker) ETA(now time.Time, done, total int64) (time.Duration, bool) {
	rate, ok := s.Rate(now)
	if !ok || s.samples < 2 || total <= done || now.Sub(s.startAt) < speedETAMinElapsed {
		return 0, false
	}
	seconds := float64(total-done) / rate
	if seconds <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return 0, false
	}
	return time.Duration(math.Ceil(seconds)) * time.Second, true
}

func (s *speedTracker) Suffix(now time.Time, done, total int64, en bool) string {
	if total > 0 && done >= total {
		return ""
	}
	rate, ok := s.Rate(now)
	if !ok {
		return ""
	}
	out := " · " + formatSpeed(rate)
	if eta, ok := s.ETA(now, done, total); ok {
		out += " · " + formatETA(eta, en)
	}
	return out
}

func formatBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	if n < 1024*1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
	return fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024))
}

func formatSpeed(bytesPerSec float64) string {
	if bytesPerSec < 1024 {
		return fmt.Sprintf("%.0f B/s", bytesPerSec)
	}
	if bytesPerSec < 1024*1024 {
		return fmt.Sprintf("%.1f KB/s", bytesPerSec/1024)
	}
	if bytesPerSec < 1024*1024*1024 {
		return fmt.Sprintf("%.1f MB/s", bytesPerSec/(1024*1024))
	}
	return fmt.Sprintf("%.2f GB/s", bytesPerSec/(1024*1024*1024))
}

func formatETA(d time.Duration, en bool) string {
	secs := int64(math.Ceil(d.Seconds()))
	if secs < 1 {
		secs = 1
	}
	if secs < 60 {
		if en {
			return fmt.Sprintf("%ds left", secs)
		}
		return fmt.Sprintf("剩余 %d 秒", secs)
	}
	mins := secs / 60
	remSecs := secs % 60
	if mins < 60 {
		if en {
			if remSecs == 0 {
				return fmt.Sprintf("%dm left", mins)
			}
			return fmt.Sprintf("%dm %ds left", mins, remSecs)
		}
		if remSecs == 0 {
			return fmt.Sprintf("剩余 %d 分", mins)
		}
		return fmt.Sprintf("剩余 %d 分 %d 秒", mins, remSecs)
	}
	hours := mins / 60
	remMins := mins % 60
	if en {
		if remMins == 0 {
			return fmt.Sprintf("%dh left", hours)
		}
		return fmt.Sprintf("%dh %dm left", hours, remMins)
	}
	if remMins == 0 {
		return fmt.Sprintf("剩余 %d 小时", hours)
	}
	return fmt.Sprintf("剩余 %d 小时 %d 分", hours, remMins)
}
