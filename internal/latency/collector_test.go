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
