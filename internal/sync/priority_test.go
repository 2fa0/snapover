package sync

import (
	"sync"
	"testing"
	"time"

	"github.com/2fa0/snapover/internal/wire"
)

func TestControlFramesPreemptQueuedBulkChunks(t *testing.T) {
	s := &Session{done: make(chan struct{})}
	var seqMu sync.Mutex
	var seq []byte
	firstEntered := make(chan struct{})
	releaseFirst := make(chan struct{})

	var wg sync.WaitGroup
	// Occupy the lane with one in-flight bulk chunk.
	wg.Add(1)
	go func() {
		defer wg.Done()
		release := s.acquireWrite(wire.TypeFileChunk)
		defer release()
		seqMu.Lock()
		seq = append(seq, wire.TypeFileChunk)
		seqMu.Unlock()
		close(firstEntered)
		<-releaseFirst
	}()
	<-firstEntered

	// Queue two more bulk chunks behind it.
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release := s.acquireWrite(wire.TypeFolderChunk)
			defer release()
			seqMu.Lock()
			seq = append(seq, wire.TypeFolderChunk)
			seqMu.Unlock()
		}()
	}

	// Enqueue a control ping and wait until it is registered in ctrlWaiting.
	ctrlStart := time.Now()
	var ctrlWait time.Duration
	wg.Add(1)
	go func() {
		defer wg.Done()
		release := s.acquireWrite(wire.TypePing)
		defer release()
		seqMu.Lock()
		seq = append(seq, wire.TypePing)
		seqMu.Unlock()
		ctrlWait = time.Since(ctrlStart)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		s.writeMu.Lock()
		waiting := s.ctrlWaiting
		s.writeMu.Unlock()
		if waiting == 1 {
			break
		}
		if time.Now().After(deadline) {
			close(releaseFirst)
			t.Fatal("control frame did not enter ctrlWaiting in time")
		}
		time.Sleep(time.Millisecond)
	}
	close(releaseFirst)
	wg.Wait()

	if len(seq) != 4 || seq[0] != wire.TypeFileChunk || seq[1] != wire.TypePing {
		t.Fatalf("expected Ping to preempt queued bulk chunks, got order %v", seq)
	}
	t.Logf("control frame preempted bulk queue in %v (order=%v)", ctrlWait, seq)
}
