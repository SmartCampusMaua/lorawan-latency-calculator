// Package latency correlates MQTT message events across the ChirpStack
// network-server broker and the end-user broker into per-uplink latency
// records, assuming a single device behind a single gateway so messages on
// each topic can be paired strictly in arrival order.
package latency

import (
	"strings"
	"time"
)

// Record holds the timestamps for one uplink as it moves through the
// chain, split into two clock domains that must never be subtracted from
// one another:
//
//   - NS clock domain (NSGatewayRxTime, NSAppProcessedTime): both stamped
//     by the network server's own clock. Their difference is meaningful
//     (it's the NS's own reported processing time), but neither is
//     comparable to anything in the local domain below unless the network
//     server's clock happens to be NTP-synced with this machine -- which
//     this tool has no way to verify.
//   - Local clock domain (GatewayTopicArrival, AppTopicArrival,
//     EndUserArrival): all three are timestamped by this process, on this
//     machine's single clock, while subscribed to all three MQTT topics in
//     parallel. They are directly comparable with each other.
//
// Because the true gateway-reception instant can only be observed through
// the (untrusted-for-cross-comparison) NS clock, EstimatedGatewayRxTime
// anchors it onto the local clock instead: GatewayTopicArrival minus the
// calculated LoRa time-on-air for the frame. It's a physics-based
// estimate, not a direct measurement.
type Record struct {
	Seq        int
	FCnt       *uint32
	GatewayEUI string

	PHYPayloadBytes int
	AirTime         time.Duration

	NSGatewayRxTime    time.Time // rxInfo[0].nsTime
	NSAppProcessedTime time.Time // "time" field

	GatewayTopicArrival time.Time
	AppTopicArrival     time.Time
	EndUserArrival      time.Time

	EstimatedGatewayRxTime time.Time

	// FCntNote describes how this uplink's FCnt compares to the previous
	// application-topic message's FCnt: "first uplink", "sequential (+1)",
	// "duplicate (same fCnt as previous)", "gap (missed N uplink(s))", or
	// "out of sequence" (counter went backwards, e.g. a device rejoin).
	// This can only be checked within the application topic's own stream:
	// the raw gateway topic and the end-user topic are not parsed for
	// FCnt, so there's nothing to cross-reference it against there.
	FCntNote string

	// IntervalSincePrevious is the local-clock gap between this uplink's
	// AppTopicArrival and the previous application-topic message's, i.e.
	// how far apart two uplinks were actually observed arriving. Compare
	// against the device's expected send interval to spot duplicate
	// deliveries or unexpected extra uplinks. Zero/false for the first
	// uplink observed in a run.
	IntervalSincePrevious    time.Duration
	hasIntervalSincePrevious bool
}

// IntervalSincePreviousDuration returns IntervalSincePrevious and whether
// it's defined (false only for the first uplink observed in a run).
func (r *Record) IntervalSincePreviousDuration() (time.Duration, bool) {
	return r.IntervalSincePrevious, r.hasIntervalSincePrevious
}

// Complete reports whether every stage of the chain was observed.
func (r *Record) Complete() bool {
	return !r.NSGatewayRxTime.IsZero() &&
		!r.NSAppProcessedTime.IsZero() &&
		!r.GatewayTopicArrival.IsZero() &&
		!r.AppTopicArrival.IsZero() &&
		!r.EndUserArrival.IsZero()
}

// NSProcessingDuration is how long the network server itself reports it
// took to process the uplink (NSAppProcessedTime - NSGatewayRxTime). Both
// ends are the NS's own clock, so this is valid regardless of any skew
// between the NS and this machine.
func (r *Record) NSProcessingDuration() (time.Duration, bool) {
	return diff(r.NSAppProcessedTime, r.NSGatewayRxTime)
}

// RawTopicToProcessedTopic is how long it took, as observed on this
// machine's single clock, between the raw gateway event and the decoded
// application event showing up on the network server's two MQTT topics.
func (r *Record) RawTopicToProcessedTopic() (time.Duration, bool) {
	return diff(r.AppTopicArrival, r.GatewayTopicArrival)
}

// ProcessedTopicToEndUser is how long it took, as observed on this
// machine's single clock, between the decoded application event and its
// arrival on the end-user topic.
func (r *Record) ProcessedTopicToEndUser() (time.Duration, bool) {
	return diff(r.EndUserArrival, r.AppTopicArrival)
}

// EndToEnd is the full pipeline latency, from the physics-estimated
// gateway-reception instant to the end-user's arrival, entirely on the
// local clock (EstimatedGatewayRxTime is itself derived from a local-clock
// timestamp).
func (r *Record) EndToEnd() (time.Duration, bool) {
	return diff(r.EndUserArrival, r.EstimatedGatewayRxTime)
}

func diff(end, start time.Time) (time.Duration, bool) {
	if start.IsZero() || end.IsZero() {
		return 0, false
	}
	return end.Sub(start), true
}

// CheckOrder reports whether this record's timestamps are monotonic within
// each clock domain. It deliberately never compares the NS clock domain
// against the local clock domain: those two are not known to be
// synchronized, so an apparent "reversal" between them would be clock skew,
// not a real anomaly. A genuine violation here means either MQTT messages
// were delivered out of the normal pipeline order, or the network server
// itself reported processing finishing before the uplink arrived.
func (r *Record) CheckOrder() (ok bool, detail string) {
	var problems []string

	if !r.NSGatewayRxTime.IsZero() && !r.NSAppProcessedTime.IsZero() && r.NSAppProcessedTime.Before(r.NSGatewayRxTime) {
		problems = append(problems, "ns.gatewayRx -> ns.appProcessed")
	}
	if !r.GatewayTopicArrival.IsZero() && !r.AppTopicArrival.IsZero() && r.AppTopicArrival.Before(r.GatewayTopicArrival) {
		problems = append(problems, "local.gatewayTopicArrival -> local.appTopicArrival")
	}
	if !r.AppTopicArrival.IsZero() && !r.EndUserArrival.IsZero() && r.EndUserArrival.Before(r.AppTopicArrival) {
		problems = append(problems, "local.appTopicArrival -> local.endUserArrival")
	}

	if len(problems) == 0 {
		return true, ""
	}
	return false, strings.Join(problems, ", ")
}
