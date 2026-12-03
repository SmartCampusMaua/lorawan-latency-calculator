package latency

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/SmartCampusMaua/lorawan-latency-calculator/internal/lorawan"
)

// uplinkEvent is the subset of the ChirpStack application "up" event we
// need. Unknown fields are ignored by encoding/json.
type uplinkEvent struct {
	Time       string  `json:"time"`
	FCnt       *uint32 `json:"fCnt"`
	Data       string  `json:"data"` // base64 FRMPayload, used only to size-estimate time-on-air
	DeviceInfo struct {
		DevEUI string `json:"devEui"`
	} `json:"deviceInfo"`
	RxInfo []struct {
		GatewayID string `json:"gatewayId"`
		NsTime    string `json:"nsTime"`
	} `json:"rxInfo"`
}

// Collector correlates events from the three MQTT subscriptions into
// Records and hands each completed (or abandoned) Record to a Sink.
//
// Correlation strategy: with exactly one device behind one gateway, every
// message observed on each topic during a run belongs to this uplink
// stream, so events are paired strictly in arrival order (FIFO) rather than
// by matching payload content.
type Collector struct {
	devEUI          string
	spreadingFactor int
	bandwidthHz     float64
	sink            Sink

	mu              sync.Mutex
	nextSeq         int
	gatewayArrivals []time.Time // topic1 arrivals awaiting a topic2 match
	pendingFinal    []*Record   // topic1+topic2 matched, awaiting end-user arrival

	// lastFCnt/lastAppTopicArrival track the previous application-topic
	// message seen, so each new one can be checked for a duplicate/gap/
	// out-of-sequence FCnt and have its actual inter-arrival interval
	// measured against the device's expected send interval.
	lastFCnt            *uint32
	lastAppTopicArrival time.Time
}

// Sink receives finished records: either fully complete, or abandoned at
// shutdown with whatever stages were observed.
type Sink interface {
	Emit(r *Record)
}

func NewCollector(devEUI string, spreadingFactor int, bandwidthHz float64, sink Sink) *Collector {
	return &Collector{devEUI: devEUI, spreadingFactor: spreadingFactor, bandwidthHz: bandwidthHz, sink: sink}
}

// OnGatewayTopicMessage records the arrival of a raw uplink event on the
// gateway's MQTT topic. The payload is intentionally not inspected: the
// timestamp of interest is the moment the message arrived, not anything
// encoded inside it.
func (c *Collector) OnGatewayTopicMessage() {
	t := time.Now()
	c.mu.Lock()
	c.gatewayArrivals = append(c.gatewayArrivals, t)
	c.mu.Unlock()
}

// OnApplicationTopicMessage records the arrival of the decoded device
// uplink event, parses the network-server-clock timestamps out of it,
// estimates the frame's LoRa time-on-air to anchor a gateway-reception
// estimate onto the local clock, and pairs the record with the oldest
// unmatched gateway-topic arrival.
func (c *Collector) OnApplicationTopicMessage(payload []byte) {
	t2 := time.Now()

	var ev uplinkEvent
	if err := json.Unmarshal(payload, &ev); err != nil {
		log.Printf("application event: invalid JSON payload: %v", err)
		return
	}
	if ev.DeviceInfo.DevEUI != "" && ev.DeviceInfo.DevEUI != c.devEUI {
		// Defensive only: the topic is already scoped to this devEUI.
		log.Printf("application event: unexpected devEUI %q, ignoring", ev.DeviceInfo.DevEUI)
		return
	}
	if len(ev.RxInfo) == 0 {
		log.Printf("application event: payload has no rxInfo, ignoring")
		return
	}

	nsAppProcessed, err := time.Parse(time.RFC3339Nano, ev.Time)
	if err != nil {
		log.Printf("application event: invalid time %q: %v", ev.Time, err)
		return
	}
	nsGatewayRx, err := time.Parse(time.RFC3339Nano, ev.RxInfo[0].NsTime)
	if err != nil {
		log.Printf("application event: invalid rxInfo[0].nsTime %q: %v", ev.RxInfo[0].NsTime, err)
		return
	}

	frmPayloadLen := 0
	if ev.Data != "" {
		if decoded, err := base64.StdEncoding.DecodeString(ev.Data); err != nil {
			log.Printf("application event seq: invalid base64 in data field, assuming empty FRMPayload for time-on-air: %v", err)
		} else {
			frmPayloadLen = len(decoded)
		}
	}
	phyPayloadBytes := lorawan.HeaderOverheadBytes + frmPayloadLen
	airTime := lorawan.TimeOnAir(c.spreadingFactor, c.bandwidthHz, phyPayloadBytes)

	c.mu.Lock()
	defer c.mu.Unlock()

	c.nextSeq++
	rec := &Record{
		Seq:                c.nextSeq,
		FCnt:               ev.FCnt,
		GatewayEUI:         ev.RxInfo[0].GatewayID,
		PHYPayloadBytes:    phyPayloadBytes,
		AirTime:            airTime,
		NSGatewayRxTime:    nsGatewayRx,
		NSAppProcessedTime: nsAppProcessed,
		AppTopicArrival:    t2,
		FCntNote:           fcntNote(c.lastFCnt, ev.FCnt),
	}
	if !c.lastAppTopicArrival.IsZero() {
		rec.IntervalSincePrevious = t2.Sub(c.lastAppTopicArrival)
		rec.hasIntervalSincePrevious = true
	}
	c.lastFCnt = ev.FCnt
	c.lastAppTopicArrival = t2

	if len(c.gatewayArrivals) > 0 {
		rec.GatewayTopicArrival = c.gatewayArrivals[0]
		c.gatewayArrivals = c.gatewayArrivals[1:]
		rec.EstimatedGatewayRxTime = rec.GatewayTopicArrival.Add(-airTime)
	} else {
		log.Printf("application event seq %d: no pending gateway-topic arrival to pair with", rec.Seq)
	}

	c.pendingFinal = append(c.pendingFinal, rec)
}

// fcntNote compares an uplink's FCnt against the previous one observed on
// the application topic. It can only check within that single topic's
// stream: the raw gateway topic and the end-user topic aren't parsed for
// FCnt, so there's nothing there to cross-reference it against.
func fcntNote(prev, cur *uint32) string {
	if cur == nil {
		return "unknown (no fCnt in payload)"
	}
	if prev == nil {
		return "first uplink"
	}
	switch {
	case *cur == *prev:
		return fmt.Sprintf("duplicate (same fCnt=%d as previous)", *cur)
	case *cur == *prev+1:
		return "sequential (+1)"
	case *cur > *prev+1:
		return fmt.Sprintf("gap (missed %d uplink(s), prev=%d cur=%d)", *cur-*prev-1, *prev, *cur)
	default: // *cur < *prev
		return fmt.Sprintf("out of sequence (prev=%d cur=%d)", *prev, *cur)
	}
}

// OnEndUserTopicMessage records the arrival of the decoded message on the
// end-user broker and completes the oldest pending Record, if any.
func (c *Collector) OnEndUserTopicMessage() {
	t4 := time.Now()

	c.mu.Lock()
	if len(c.pendingFinal) == 0 {
		c.mu.Unlock()
		log.Printf("end-user topic message arrived with no pending record to complete")
		return
	}
	rec := c.pendingFinal[0]
	c.pendingFinal = c.pendingFinal[1:]
	c.mu.Unlock()

	rec.EndUserArrival = t4
	c.sink.Emit(rec)
}

// Flush emits every record still waiting on a later stage (incomplete) when
// the run ends, so stragglers show up in the report instead of being
// silently dropped.
func (c *Collector) Flush() {
	c.mu.Lock()
	remaining := c.pendingFinal
	c.pendingFinal = nil
	orphanGatewayArrivals := len(c.gatewayArrivals)
	c.gatewayArrivals = nil
	c.mu.Unlock()

	for _, rec := range remaining {
		c.sink.Emit(rec)
	}
	if orphanGatewayArrivals > 0 {
		log.Printf("%d gateway-topic arrival(s) never matched to an application event", orphanGatewayArrivals)
	}
}
