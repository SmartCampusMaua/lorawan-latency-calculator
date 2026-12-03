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
		Seq:                    1,
		PHYPayloadBytes:        13,
		AirTime:                46336 * time.Microsecond,
		NSGatewayRxTime:        utcTime,
		NSAppProcessedTime:     utcTime.Add(5 * time.Millisecond),
		GatewayTopicArrival:    utcTime.Add(10 * time.Millisecond),
		AppTopicArrival:        utcTime.Add(60 * time.Millisecond),
		EndUserArrival:         utcTime.Add(200 * time.Millisecond),
		EstimatedGatewayRxTime: utcTime.Add(10*time.Millisecond - 46336*time.Microsecond),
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
		NSGatewayRxTime:     base,
		NSAppProcessedTime:  base.Add(5 * time.Millisecond),
		GatewayTopicArrival: base.Add(10 * time.Millisecond),
		AppTopicArrival:     base.Add(60 * time.Millisecond),
		EndUserArrival:      base.Add(30 * time.Millisecond), // local clock skew: before appTopicArrival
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

func TestPercentileOfOneToHundredMilliseconds(t *testing.T) {
	// 100 evenly spaced samples: 1ms, 2ms, ..., 100ms.
	var sorted []time.Duration
	for i := 1; i <= 100; i++ {
		sorted = append(sorted, time.Duration(i)*time.Millisecond)
	}

	const tolerance = 10 * time.Nanosecond
	check := func(label string, got, want time.Duration) {
		if d := got - want; d < -tolerance || d > tolerance {
			t.Errorf("%s = %s, want %s (+/- %s)", label, got, want, tolerance)
		}
	}
	check("p50", percentile(sorted, 50), 50500*time.Microsecond)
	check("p95", percentile(sorted, 95), 95050*time.Microsecond)
	check("p99", percentile(sorted, 99), 99010*time.Microsecond)
	check("p100", percentile(sorted, 100), 100*time.Millisecond)
}

func TestReportSummaryIncludesPercentilesStdDevAndFCntCounts(t *testing.T) {
	var buf strings.Builder
	r := NewReporter(&buf)
	r.WriteHeader(map[string]string{}, []string{})

	base := time.Now()
	fcntNotes := []string{
		"first uplink",
		"duplicate (same fCnt=1 as previous)",
		"gap (missed 2 uplink(s), prev=1 cur=4)",
		"out of sequence (prev=4 cur=2)",
	}
	for i, note := range fcntNotes {
		t := base.Add(time.Duration(i) * time.Minute)
		rec := &Record{
			Seq:                    i + 1,
			FCntNote:               note,
			NSGatewayRxTime:        t,
			NSAppProcessedTime:     t.Add(5 * time.Millisecond),
			GatewayTopicArrival:    t.Add(10 * time.Millisecond),
			AppTopicArrival:        t.Add(60 * time.Millisecond),
			EndUserArrival:         t.Add(200 * time.Millisecond),
			EstimatedGatewayRxTime: t,
		}
		r.Emit(rec)
	}
	r.WriteSummary()

	out := buf.String()
	for _, want := range []string{
		"| Segment | Count | Min (ns) | Avg (ns) | P95 (ns) | P99 (ns) | Max (ns) | Std Dev (ns) |",
		"Duplicate FCnt (repeat delivery of the same uplink):** 1",
		"FCnt gaps (uplink(s) sent but never observed here):** 1",
		"Out-of-sequence FCnt (counter went backwards):** 1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected summary to contain %q, got:\n%s", want, out)
		}
	}
}
