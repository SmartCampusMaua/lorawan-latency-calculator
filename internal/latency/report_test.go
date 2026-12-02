package latency

import (
	"strings"
	"testing"
	"time"
)

func TestReportNormalizesTimezoneAndFlagsOrder(t *testing.T) {
	var buf strings.Builder
	r := NewReporter(&buf)
	r.WriteHeader(map[string]string{"devEUI": "f8033201000385fa"}, []string{"devEUI"})

	utcTime := time.Date(2026, 6, 15, 18, 30, 0, 0, time.UTC) // 15:30 in -03:00
	rec := &Record{
		Seq:                 1,
		GatewayRxTime:       utcTime,
		GatewayTopicArrival: utcTime.Add(10 * time.Millisecond),
		AppProcessedTime:    utcTime.Add(50 * time.Millisecond),
		AppTopicArrival:     utcTime.Add(60 * time.Millisecond),
		EndUserArrival:      utcTime.Add(200 * time.Millisecond),
	}
	r.Emit(rec)
	r.WriteSummary()

	out := buf.String()
	if !strings.Contains(out, "2026-06-15 15:30:00.000000000 -0300") {
		t.Fatalf("expected UTC timestamp normalized to -03:00 in output, got:\n%s", out)
	}
	if !strings.Contains(out, "| 1 |") {
		t.Fatalf("expected row for seq 1 in output:\n%s", out)
	}
	if !strings.Contains(out, "| OK |") {
		t.Fatalf("expected in-order record to report OK, got:\n%s", out)
	}
	if !strings.Contains(out, "Records with ordering anomalies:** 0") {
		t.Fatalf("expected 0 ordering anomalies in summary, got:\n%s", out)
	}
}

func TestReportFlagsOutOfOrderRecord(t *testing.T) {
	var buf strings.Builder
	r := NewReporter(&buf)
	r.WriteHeader(map[string]string{}, []string{})

	base := time.Now()
	rec := &Record{
		Seq:                 1,
		GatewayRxTime:       base,
		GatewayTopicArrival: base.Add(10 * time.Millisecond),
		AppProcessedTime:    base.Add(50 * time.Millisecond),
		AppTopicArrival:     base.Add(60 * time.Millisecond),
		EndUserArrival:      base.Add(30 * time.Millisecond), // clock skew: before appTopicArrival
	}
	r.Emit(rec)
	r.WriteSummary()

	out := buf.String()
	if !strings.Contains(out, "OUT OF ORDER") {
		t.Fatalf("expected out-of-order record to be flagged, got:\n%s", out)
	}
	if !strings.Contains(out, "Records with ordering anomalies:** 1") {
		t.Fatalf("expected 1 ordering anomaly in summary, got:\n%s", out)
	}
}
