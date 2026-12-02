// Package latency correlates MQTT message events across the ChirpStack
// network-server broker and the end-user broker into per-uplink latency
// records, assuming a single device behind a single gateway so messages on
// each topic can be paired strictly in arrival order.
package latency

import (
	"strings"
	"time"
)

// Record holds the timestamps for one uplink as it moves through the chain:
//
//  1. GatewayRxTime      - rxInfo[0].nsTime from the application event; the
//     network server's record of when the gateway received the LoRa frame.
//  2. GatewayTopicArrival - when the raw uplink event message arrived on the
//     network server's gateway MQTT topic (timestamp of arrival, not derived
//     from the payload).
//  3. AppProcessedTime   - the "time" field from the application event
//     payload; when ChirpStack finished processing/decoding the uplink.
//  4. AppTopicArrival    - when the application (device) event message
//     arrived on the network server's application MQTT topic.
//  5. EndUserArrival     - when the decoded message arrived on the end-user
//     broker's topic (timestamp of arrival, not derived from the payload).
type Record struct {
	Seq        int
	FCnt       *uint32
	GatewayEUI string

	GatewayRxTime       time.Time
	GatewayTopicArrival time.Time
	AppProcessedTime    time.Time
	AppTopicArrival     time.Time
	EndUserArrival      time.Time
}

// Complete reports whether every stage of the chain was observed.
func (r *Record) Complete() bool {
	return !r.GatewayRxTime.IsZero() &&
		!r.GatewayTopicArrival.IsZero() &&
		!r.AppProcessedTime.IsZero() &&
		!r.AppTopicArrival.IsZero() &&
		!r.EndUserArrival.IsZero()
}

// Segment latencies, in nanoseconds. A zero timestamp on either end makes
// the segment undefined; callers should check the corresponding ok bool.

func (r *Record) GatewayToTopic() (time.Duration, bool) {
	return diff(r.GatewayTopicArrival, r.GatewayRxTime)
}

func (r *Record) GatewayToAppProcessed() (time.Duration, bool) {
	return diff(r.AppProcessedTime, r.GatewayRxTime)
}

func (r *Record) AppProcessedToTopic() (time.Duration, bool) {
	return diff(r.AppTopicArrival, r.AppProcessedTime)
}

func (r *Record) AppTopicToEndUser() (time.Duration, bool) {
	return diff(r.EndUserArrival, r.AppTopicArrival)
}

func (r *Record) EndToEnd() (time.Duration, bool) {
	return diff(r.EndUserArrival, r.GatewayRxTime)
}

func diff(end, start time.Time) (time.Duration, bool) {
	if start.IsZero() || end.IsZero() {
		return 0, false
	}
	return end.Sub(start), true
}

// orderedStages lists the causal chain a well-formed record should follow:
// each stage should not time-stamp before the one preceding it. Gaps
// (zero timestamps) are skipped rather than flagged. A violation usually
// means clock skew between the machines involved rather than a real
// causality break.
var orderedStages = []struct {
	name string
	get  func(*Record) time.Time
}{
	{"gatewayRx", func(r *Record) time.Time { return r.GatewayRxTime }},
	{"appProcessed", func(r *Record) time.Time { return r.AppProcessedTime }},
	{"appTopicArrival", func(r *Record) time.Time { return r.AppTopicArrival }},
	{"endUserArrival", func(r *Record) time.Time { return r.EndUserArrival }},
}

// CheckOrder reports whether this record's timestamps are monotonically
// non-decreasing along the causal chain gatewayRx -> appProcessed ->
// appTopicArrival -> endUserArrival. GatewayTopicArrival is a side
// measurement off gatewayRx (not part of this chain) and is checked
// separately. ok is true when no violation was found (including when there
// isn't enough data to check). detail describes any violation found.
func (r *Record) CheckOrder() (ok bool, detail string) {
	var problems []string

	var prevName string
	var prev time.Time
	for _, stage := range orderedStages {
		t := stage.get(r)
		if t.IsZero() {
			continue
		}
		if !prev.IsZero() && t.Before(prev) {
			problems = append(problems, prevName+" -> "+stage.name)
		}
		prev, prevName = t, stage.name
	}

	if !r.GatewayRxTime.IsZero() && !r.GatewayTopicArrival.IsZero() && r.GatewayTopicArrival.Before(r.GatewayRxTime) {
		problems = append(problems, "gatewayRx -> gatewayTopicArrival")
	}

	if len(problems) == 0 {
		return true, ""
	}
	return false, strings.Join(problems, ", ")
}
