package latency

import (
	"fmt"
	"io"
	"time"
)

// DisplayLocation is the timezone every timestamp in the report is
// rendered in, regardless of the timezone the underlying clock (the
// measuring machine, or a timestamp embedded in a payload) used. Brazil
// has not observed DST since 2019, so São Paulo time is a fixed UTC-3
// offset.
var DisplayLocation = time.FixedZone("America/Sao_Paulo", -3*60*60)

const timeLayout = "2006-01-02 15:04:05.000000000 -0700"

// Reporter implements Sink by streaming each record to a Markdown report as
// it completes, and appends summary statistics once the run ends.
type Reporter struct {
	w    io.Writer
	rows []*Record
}

func NewReporter(w io.Writer) *Reporter {
	return &Reporter{w: w}
}

// WriteHeader writes the report title, an explanation of the two clock
// domains involved and why some timestamps are estimated, the run
// metadata, and the column header of the per-uplink table that follows.
func (r *Reporter) WriteHeader(meta map[string]string, keys []string) {
	fmt.Fprintln(r.w, "# LoRaWAN Latency Report")
	fmt.Fprintln(r.w)
	fmt.Fprintf(r.w, "All timestamps are shown in %s.\n", DisplayLocation)
	fmt.Fprintln(r.w)
	fmt.Fprintln(r.w, "**Clock domains:** `rxInfo[0].nsTime` and the application event's `time`")
	fmt.Fprintln(r.w, "field (the \"NS\" columns below) are both stamped by the network server's")
	fmt.Fprintln(r.w, "own clock. The gateway-topic, application-topic, and end-user arrival")
	fmt.Fprintln(r.w, "timestamps (the \"local\" columns) are all stamped by this machine's clock,")
	fmt.Fprintln(r.w, "in this single process, while subscribed to all three topics in parallel —")
	fmt.Fprintln(r.w, "so they are directly comparable with each other. Because there is no")
	fmt.Fprintln(r.w, "guarantee the network server's clock is NTP-synced with this machine, NS")
	fmt.Fprintln(r.w, "and local timestamps are never subtracted from one another below. The")
	fmt.Fprintln(r.w, "actual instant the gateway received the LoRa radio frame can't be observed")
	fmt.Fprintln(r.w, "on this machine's clock, so **Est. Gateway Rx** estimates it instead, as")
	fmt.Fprintln(r.w, "`gatewayTopicArrival - airTime`, where airTime is calculated from the")
	fmt.Fprintln(r.w, "LoRaWAN PHY parameters (spreading factor, bandwidth, actual payload size")
	fmt.Fprintln(r.w, "per uplink) rather than measured.")
	fmt.Fprintln(r.w)
	for _, k := range keys {
		fmt.Fprintf(r.w, "- **%s:** %s\n", k, meta[k])
	}
	fmt.Fprintln(r.w)
	fmt.Fprintln(r.w, "## Per-uplink measurements")
	fmt.Fprintln(r.w)
	fmt.Fprintln(r.w, "| Seq | FCnt | PHY size (B) | Air time (ns) | Est. Gateway Rx (local, calc.) | Gateway Topic Arrival (local) | App Topic Arrival (local) | End User Arrival (local) | NS Gateway Rx (nsTime) | NS App Processed (time) | L_raw→processed (ns) | L_processed→endUser (ns) | NS processing (ns) | Total est.gwRx→endUser (ns) | Order |")
	fmt.Fprintln(r.w, "|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|")
}

func (r *Reporter) Emit(rec *Record) {
	r.rows = append(r.rows, rec)

	orderOK, orderDetail := rec.CheckOrder()
	order := "OK"
	if !orderOK {
		order = "OUT OF ORDER: " + orderDetail
	}

	fmt.Fprintf(r.w, "| %d | %s | %d | %d | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n",
		rec.Seq,
		fcntStr(rec.FCnt),
		rec.PHYPayloadBytes,
		rec.AirTime.Nanoseconds(),
		timeStr(rec.EstimatedGatewayRxTime),
		timeStr(rec.GatewayTopicArrival),
		timeStr(rec.AppTopicArrival),
		timeStr(rec.EndUserArrival),
		timeStr(rec.NSGatewayRxTime),
		timeStr(rec.NSAppProcessedTime),
		durStr(rec.RawTopicToProcessedTopic()),
		durStr(rec.ProcessedTopicToEndUser()),
		durStr(rec.NSProcessingDuration()),
		durStr(rec.EndToEnd()),
		order,
	)
}

// WriteSummary writes aggregate statistics computed over fully-complete
// records, plus a count of any ordering anomalies found.
func (r *Reporter) WriteSummary() {
	fmt.Fprintln(r.w)
	fmt.Fprintln(r.w, "## Summary")
	fmt.Fprintln(r.w)

	complete := make([]*Record, 0, len(r.rows))
	outOfOrder := 0
	for _, rec := range r.rows {
		if rec.Complete() {
			complete = append(complete, rec)
		}
		if ok, _ := rec.CheckOrder(); !ok {
			outOfOrder++
		}
	}
	fmt.Fprintf(r.w, "- **Total records observed:** %d\n", len(r.rows))
	fmt.Fprintf(r.w, "- **Complete records (all 5 timestamps present):** %d\n", len(complete))
	fmt.Fprintf(r.w, "- **Records with ordering anomalies:** %d\n", outOfOrder)
	fmt.Fprintln(r.w)

	type segment struct {
		name string
		get  func(*Record) (time.Duration, bool)
	}
	segments := []segment{
		{"NS processing (ns.gatewayRx → ns.appProcessed; NS clock only)", (*Record).NSProcessingDuration},
		{"L_raw→processed (local.gatewayTopicArrival → local.appTopicArrival)", (*Record).RawTopicToProcessedTopic},
		{"L_processed→endUser (local.appTopicArrival → local.endUserArrival)", (*Record).ProcessedTopicToEndUser},
		{"Total (est.gatewayRx → local.endUserArrival)", (*Record).EndToEnd},
	}

	fmt.Fprintln(r.w, "| Segment | Count | Min (ns) | Avg (ns) | Max (ns) |")
	fmt.Fprintln(r.w, "|---|---|---|---|---|")
	for _, seg := range segments {
		var n int
		var sum, min, max time.Duration
		for _, rec := range r.rows {
			d, ok := seg.get(rec)
			if !ok {
				continue
			}
			if n == 0 || d < min {
				min = d
			}
			if n == 0 || d > max {
				max = d
			}
			sum += d
			n++
		}
		if n == 0 {
			fmt.Fprintf(r.w, "| %s | 0 | - | - | - |\n", seg.name)
			continue
		}
		avg := sum / time.Duration(n)
		fmt.Fprintf(r.w, "| %s | %d | %d | %d | %d |\n", seg.name, n, min.Nanoseconds(), avg.Nanoseconds(), max.Nanoseconds())
	}
}

func timeStr(t time.Time) string {
	if t.IsZero() {
		return "N/A"
	}
	return t.In(DisplayLocation).Format(timeLayout)
}

func durStr(d time.Duration, ok bool) string {
	if !ok {
		return "N/A"
	}
	return fmt.Sprintf("%d", d.Nanoseconds())
}

func fcntStr(f *uint32) string {
	if f == nil {
		return "N/A"
	}
	return fmt.Sprintf("%d", *f)
}
