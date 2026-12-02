package latency

import (
	"testing"
	"time"
)

func TestCheckOrder(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	inOrder := &Record{
		GatewayRxTime:       base,
		GatewayTopicArrival: base.Add(10 * time.Millisecond),
		AppProcessedTime:    base.Add(50 * time.Millisecond),
		AppTopicArrival:     base.Add(60 * time.Millisecond),
		EndUserArrival:      base.Add(200 * time.Millisecond),
	}
	if ok, detail := inOrder.CheckOrder(); !ok {
		t.Fatalf("expected in-order record to pass, got detail %q", detail)
	}

	appProcessedBeforeGatewayRx := &Record{
		GatewayRxTime:       base,
		GatewayTopicArrival: base.Add(10 * time.Millisecond),
		AppProcessedTime:    base.Add(-5 * time.Millisecond), // clock skew: before gateway rx
		AppTopicArrival:     base.Add(60 * time.Millisecond),
		EndUserArrival:      base.Add(200 * time.Millisecond),
	}
	if ok, _ := appProcessedBeforeGatewayRx.CheckOrder(); ok {
		t.Fatalf("expected appProcessed-before-gatewayRx record to fail the order check")
	}

	endUserBeforeAppTopic := &Record{
		GatewayRxTime:       base,
		GatewayTopicArrival: base.Add(10 * time.Millisecond),
		AppProcessedTime:    base.Add(50 * time.Millisecond),
		AppTopicArrival:     base.Add(60 * time.Millisecond),
		EndUserArrival:      base.Add(30 * time.Millisecond), // before appTopicArrival
	}
	if ok, _ := endUserBeforeAppTopic.CheckOrder(); ok {
		t.Fatalf("expected endUser-before-appTopic record to fail the order check")
	}

	partial := &Record{
		GatewayRxTime:    base,
		AppProcessedTime: base.Add(50 * time.Millisecond),
		// AppTopicArrival and EndUserArrival not yet observed.
	}
	if ok, detail := partial.CheckOrder(); !ok {
		t.Fatalf("expected partial record with no violations to pass, got detail %q", detail)
	}
}
