package latency

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/SmartCampusMaua/lorawan-latency-calculator/internal/lorawan"
)

type recordingSink struct {
	records []*Record
}

func (s *recordingSink) Emit(r *Record) {
	s.records = append(s.records, r)
}

func TestCollectorEstimatesGatewayRxFromAirTime(t *testing.T) {
	sink := &recordingSink{}
	c := NewCollector("f8033201000385fa", 7, 125000, sink)

	c.OnGatewayTopicMessage() // establishes the local gatewayTopicArrival anchor

	frmPayload := make([]byte, 10)
	ev := map[string]any{
		"time": time.Now().UTC().Format(time.RFC3339Nano),
		"fCnt": 42,
		"data": base64.StdEncoding.EncodeToString(frmPayload),
		"deviceInfo": map[string]any{
			"devEui": "f8033201000385fa",
		},
		"rxInfo": []map[string]any{
			{"gatewayId": "f803320354bd0000", "nsTime": time.Now().UTC().Format(time.RFC3339Nano)},
		},
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	c.OnApplicationTopicMessage(payload)
	c.OnEndUserTopicMessage()

	if len(sink.records) != 1 {
		t.Fatalf("expected 1 emitted record, got %d", len(sink.records))
	}
	rec := sink.records[0]

	wantPHYBytes := lorawan.HeaderOverheadBytes + len(frmPayload)
	if rec.PHYPayloadBytes != wantPHYBytes {
		t.Errorf("PHYPayloadBytes = %d, want %d", rec.PHYPayloadBytes, wantPHYBytes)
	}
	wantAirTime := lorawan.TimeOnAir(7, 125000, wantPHYBytes)
	if rec.AirTime != wantAirTime {
		t.Errorf("AirTime = %s, want %s", rec.AirTime, wantAirTime)
	}
	if rec.EstimatedGatewayRxTime.IsZero() {
		t.Fatal("expected EstimatedGatewayRxTime to be set")
	}
	gotGap := rec.GatewayTopicArrival.Sub(rec.EstimatedGatewayRxTime)
	if gotGap != wantAirTime {
		t.Errorf("GatewayTopicArrival - EstimatedGatewayRxTime = %s, want %s (the air time)", gotGap, wantAirTime)
	}
	if !rec.Complete() {
		t.Error("expected record to be complete")
	}
}

func fixtureAppEvent(t *testing.T, fCnt uint32) []byte {
	t.Helper()
	ev := map[string]any{
		"time": time.Now().UTC().Format(time.RFC3339Nano),
		"fCnt": fCnt,
		"data": base64.StdEncoding.EncodeToString(make([]byte, 5)),
		"deviceInfo": map[string]any{
			"devEui": "f8033201000385fa",
		},
		"rxInfo": []map[string]any{
			{"gatewayId": "f803320354bd0000", "nsTime": time.Now().UTC().Format(time.RFC3339Nano)},
		},
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	return payload
}

func TestFCntNoteSequencing(t *testing.T) {
	sink := &recordingSink{}
	c := NewCollector("f8033201000385fa", 7, 125000, sink)

	c.OnApplicationTopicMessage(fixtureAppEvent(t, 10))
	c.OnEndUserTopicMessage()
	c.OnApplicationTopicMessage(fixtureAppEvent(t, 11)) // sequential
	c.OnEndUserTopicMessage()
	c.OnApplicationTopicMessage(fixtureAppEvent(t, 11)) // duplicate
	c.OnEndUserTopicMessage()
	c.OnApplicationTopicMessage(fixtureAppEvent(t, 15)) // gap (missed 12,13,14)
	c.OnEndUserTopicMessage()
	c.OnApplicationTopicMessage(fixtureAppEvent(t, 3)) // out of sequence (counter went backwards)
	c.OnEndUserTopicMessage()

	if len(sink.records) != 5 {
		t.Fatalf("expected 5 records, got %d", len(sink.records))
	}
	want := []string{
		"first uplink",
		"sequential (+1)",
		"duplicate (same fCnt=11 as previous)",
		"gap (missed 3 uplink(s), prev=11 cur=15)",
		"out of sequence (prev=15 cur=3)",
	}
	for i, w := range want {
		if got := sink.records[i].FCntNote; got != w {
			t.Errorf("record %d: FCntNote = %q, want %q", i, got, w)
		}
	}
}

func TestIntervalSincePrevious(t *testing.T) {
	sink := &recordingSink{}
	c := NewCollector("f8033201000385fa", 7, 125000, sink)

	c.OnApplicationTopicMessage(fixtureAppEvent(t, 1))
	c.OnEndUserTopicMessage()
	if _, ok := sink.records[0].IntervalSincePreviousDuration(); ok {
		t.Error("expected first record to have no interval-since-previous")
	}

	time.Sleep(5 * time.Millisecond)
	c.OnApplicationTopicMessage(fixtureAppEvent(t, 2))
	c.OnEndUserTopicMessage()
	d, ok := sink.records[1].IntervalSincePreviousDuration()
	if !ok {
		t.Fatal("expected second record to have an interval-since-previous")
	}
	if d < 4*time.Millisecond {
		t.Errorf("IntervalSincePrevious = %s, want at least ~5ms", d)
	}
}
