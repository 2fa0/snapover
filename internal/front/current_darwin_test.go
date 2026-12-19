//go:build darwin

package front

import (
	"sync"
	"testing"
)

func TestCurrentSourceConcurrentOnWorker(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = CurrentSource()
			}
		}()
	}
	wg.Wait()
}
