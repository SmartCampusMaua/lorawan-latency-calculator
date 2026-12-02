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

// WriteHeader writes the report title and run metadata, followed by the
// column header of the per-uplink table that follows.
func (r *Reporter) WriteHeader(meta map[string]string, keys []string) {
	fmt.Fprintln(r.w, "# LoRaWAN Latency Report")
	fmt.Fprintln(r.w)
	fmt.Fprintf(r.w, "All timestamps are shown in %s.\n", DisplayLocation)
	fmt.Fprintln(r.w)
	for _, k := range keys {
		fmt.Fprintf(r.w, "- **%s:** %s\n", k, meta[k])
	}
	fmt.Fprintln(r.w)
	fmt.Fprintln(r.w, "## Per-uplink measurements")
	fmt.Fprintln(r.w)
	fmt.Fprintln(r.w, "| Seq | FCnt | Gateway Rx | Gateway Topic Arrival | App Processed | App Topic Arrival | End User Arrival | L1 gw→gwTopic (ns) | L2 gw→appProcessed (ns) | L3 appProcessed→appTopic (ns) | L4 appTopic→endUser (ns) | Total gw→endUser (ns) | Order |")
	fmt.Fprintln(r.w, "|---|---|---|---|---|---|---|---|---|---|---|---|---|")
}

func (r *Reporter) Emit(rec *Record) {
	r.rows = append(r.rows, rec)

	orderOK, orderDetail := rec.CheckOrder()
	order := "OK"
	if !orderOK {
		order = "OUT OF ORDER: " + orderDetail
	}

	fmt.Fprintf(r.w, "| %d | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n",
		rec.Seq,
		fcntStr(rec.FCnt),
		timeStr(rec.GatewayRxTime),
		timeStr(rec.GatewayTopicArrival),
		timeStr(rec.AppProcessedTime),
		timeStr(rec.AppTopicArrival),
		timeStr(rec.EndUserArrival),
		durStr(rec.GatewayToTopic()),
		durStr(rec.GatewayToAppProcessed()),
		durStr(rec.AppProcessedToTopic()),
		durStr(rec.AppTopicToEndUser()),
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
		{"L1 gateway-rx → gateway-topic-arrival", (*Record).GatewayToTopic},
		{"L2 gateway-rx → app-processed", (*Record).GatewayToAppProcessed},
		{"L3 app-processed → app-topic-arrival", (*Record).AppProcessedToTopic},
		{"L4 app-topic-arrival → end-user-arrival", (*Record).AppTopicToEndUser},
		{"total gateway-rx → end-user-arrival", (*Record).EndToEnd},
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
