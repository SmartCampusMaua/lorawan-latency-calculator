package latency

import (
	"fmt"
	"io"
	"text/tabwriter"
	"time"
)

const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

// Reporter implements Sink by streaming each record to a text report as it
// completes, and prints summary statistics once the run ends.
type Reporter struct {
	w    *tabwriter.Writer
	rows []*Record
}

func NewReporter(w io.Writer) *Reporter {
	return &Reporter{w: tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)}
}

// WriteHeader writes the run metadata and the column header for the row
// table that follows.
func (r *Reporter) WriteHeader(meta map[string]string, keys []string) {
	for _, k := range keys {
		fmt.Fprintf(r.w, "%s: %s\n", k, meta[k])
	}
	fmt.Fprintln(r.w)
	fmt.Fprintln(r.w, "seq\tfCnt\tgatewayRx\tgatewayTopicArrival\tappProcessed\tappTopicArrival\tendUserArrival\tL1_gw->gwTopic(ns)\tL2_gw->appProcessed(ns)\tL3_appProcessed->appTopic(ns)\tL4_appTopic->endUser(ns)\ttotal_gw->endUser(ns)")
	r.w.Flush()
}

func (r *Reporter) Emit(rec *Record) {
	r.rows = append(r.rows, rec)

	fmt.Fprintf(r.w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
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
	)
	r.w.Flush()
}

// WriteSummary writes aggregate statistics computed over fully-complete
// records only.
func (r *Reporter) WriteSummary() {
	fmt.Fprintln(r.w)
	fmt.Fprintf(r.w, "total records observed: %d\n", len(r.rows))

	complete := make([]*Record, 0, len(r.rows))
	for _, rec := range r.rows {
		if rec.Complete() {
			complete = append(complete, rec)
		}
	}
	fmt.Fprintf(r.w, "complete records (all 5 timestamps present): %d\n", len(complete))
	fmt.Fprintln(r.w)

	type segment struct {
		name string
		get  func(*Record) (time.Duration, bool)
	}
	segments := []segment{
		{"L1 gateway-rx -> gateway-topic-arrival", (*Record).GatewayToTopic},
		{"L2 gateway-rx -> app-processed", (*Record).GatewayToAppProcessed},
		{"L3 app-processed -> app-topic-arrival", (*Record).AppProcessedToTopic},
		{"L4 app-topic-arrival -> end-user-arrival", (*Record).AppTopicToEndUser},
		{"total gateway-rx -> end-user-arrival", (*Record).EndToEnd},
	}

	fmt.Fprintln(r.w, "segment\tcount\tmin(ns)\tavg(ns)\tmax(ns)")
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
			fmt.Fprintf(r.w, "%s\t0\t-\t-\t-\n", seg.name)
			continue
		}
		avg := sum / time.Duration(n)
		fmt.Fprintf(r.w, "%s\t%d\t%d\t%d\t%d\n", seg.name, n, min.Nanoseconds(), avg.Nanoseconds(), max.Nanoseconds())
	}
	r.w.Flush()
}

func timeStr(t time.Time) string {
	if t.IsZero() {
		return "N/A"
	}
	return t.Format(timeLayout)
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
