package latency

import "sync"

// CountingSink wraps another Sink and closes the channel returned by Done
// once `target` fully-complete records have passed through. target <= 0
// disables the limit (Done never closes). Incomplete records (e.g. those
// flushed at shutdown) are forwarded but don't count toward the target.
type CountingSink struct {
	inner  Sink
	target int

	mu    sync.Mutex
	count int
	done  chan struct{}
	once  sync.Once
}

func NewCountingSink(inner Sink, target int) *CountingSink {
	return &CountingSink{inner: inner, target: target, done: make(chan struct{})}
}

func (s *CountingSink) Emit(r *Record) {
	s.inner.Emit(r)
	if !r.Complete() {
		return
	}

	s.mu.Lock()
	s.count++
	reached := s.target > 0 && s.count >= s.target
	s.mu.Unlock()

	if reached {
		s.once.Do(func() { close(s.done) })
	}
}

// Done returns a channel that closes once the packet-count target has been
// reached. If no target was set, it never closes.
func (s *CountingSink) Done() <-chan struct{} {
	return s.done
}
