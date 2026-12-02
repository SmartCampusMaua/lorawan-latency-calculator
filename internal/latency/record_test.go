package latency

import (
	"testing"
	"time"
)

func TestCheckOrder(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	inOrder := &Record{
		NSGatewayRxTime:        base,
		NSAppProcessedTime:     base.Add(5 * time.Millisecond),
		GatewayTopicArrival:    base.Add(10 * time.Millisecond),
		AppTopicArrival:        base.Add(60 * time.Millisecond),
		EndUserArrival:         base.Add(200 * time.Millisecond),
		EstimatedGatewayRxTime: base,
	}
	if ok, detail := inOrder.CheckOrder(); !ok {
		t.Fatalf("expected in-order record to pass, got detail %q", detail)
	}

	nsReversed := &Record{
		NSGatewayRxTime:     base,
		NSAppProcessedTime:  base.Add(-5 * time.Millisecond), // NS clock: processed before its own gatewayRx
		GatewayTopicArrival: base.Add(10 * time.Millisecond),
		AppTopicArrival:     base.Add(60 * time.Millisecond),
		EndUserArrival:      base.Add(200 * time.Millisecond),
	}
	if ok, _ := nsReversed.CheckOrder(); ok {
		t.Fatalf("expected NS-domain reversal to fail the order check")
	}

	localReversed := &Record{
		NSGatewayRxTime:     base,
		NSAppProcessedTime:  base.Add(5 * time.Millisecond),
		GatewayTopicArrival: base.Add(10 * time.Millisecond),
		AppTopicArrival:     base.Add(60 * time.Millisecond),
		EndUserArrival:      base.Add(30 * time.Millisecond), // local clock: before appTopicArrival
	}
	if ok, _ := localReversed.CheckOrder(); ok {
		t.Fatalf("expected local-domain reversal to fail the order check")
	}

	// A record where only the NS timestamps and a local gateway-topic
	// arrival have been observed so far (no app-topic/end-user arrival
	// yet) should still pass: there's nothing to compare across what
	// hasn't happened.
	partial := &Record{
		NSGatewayRxTime:     base,
		NSAppProcessedTime:  base.Add(5 * time.Millisecond),
		GatewayTopicArrival: base.Add(10 * time.Millisecond),
	}
	if ok, detail := partial.CheckOrder(); !ok {
		t.Fatalf("expected partial record with no violations to pass, got detail %q", detail)
	}
}

func TestCheckOrderNeverComparesClockDomains(t *testing.T) {
	// NS clock running far ahead of local clock (large skew) must not be
	// flagged: the two domains are never compared.
	nsNow := time.Date(2026, 1, 1, 12, 0, 10, 0, time.UTC) // "ahead" by 10s
	localNow := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	rec := &Record{
		NSGatewayRxTime:     nsNow,
		NSAppProcessedTime:  nsNow.Add(5 * time.Millisecond),
		GatewayTopicArrival: localNow,
		AppTopicArrival:     localNow.Add(10 * time.Millisecond),
		EndUserArrival:      localNow.Add(50 * time.Millisecond),
	}
	if ok, detail := rec.CheckOrder(); !ok {
		t.Fatalf("expected cross-domain skew to be ignored by CheckOrder, got detail %q", detail)
	}
}
