// Package lorawan implements the small subset of LoRaWAN/LoRa PHY math this
// tool needs: estimating a frame's time-on-air from its spreading factor,
// bandwidth, and payload size, per Semtech's AN1200.22.
package lorawan

import (
	"math"
	"time"
)

// These are fixed by the LoRaWAN MAC layer, not selectable per frame the
// way spreading factor and bandwidth are.
const (
	preambleSymbols = 8.0 // standard LoRaWAN preamble length
	codingRate      = 1.0 // LoRaWAN always uses coding rate 4/5
	crcEnabled      = true
	explicitHeader  = true // LoRaWAN always uses an explicit PHY header

	// HeaderOverheadBytes is the fixed LoRaWAN MAC overhead around the
	// FRMPayload for an uplink with an empty FOpts and a present FPort:
	// MHDR(1) + DevAddr(4) + FCtrl(1) + FCnt(2) + FPort(1) + MIC(4).
	HeaderOverheadBytes = 13
)

// TimeOnAir returns the LoRa PHY transmission duration for a frame with the
// given spreading factor (7-12), bandwidth in Hz (e.g. 125000), and total
// PHY payload size in bytes. Low data rate optimization is applied
// automatically when required (SF11/12 at 125 kHz).
func TimeOnAir(spreadingFactor int, bandwidthHz float64, phyPayloadBytes int) time.Duration {
	sf := float64(spreadingFactor)
	symbolDuration := math.Pow(2, sf) / bandwidthHz // seconds
	preambleDuration := (preambleSymbols + 4.25) * symbolDuration

	lowDataRateOptimize := 0.0
	if spreadingFactor >= 11 && bandwidthHz == 125000 {
		lowDataRateOptimize = 1.0
	}
	crc := 0.0
	if crcEnabled {
		crc = 1.0
	}
	implicitHeader := 0.0
	if !explicitHeader {
		implicitHeader = 1.0
	}

	numerator := 8*float64(phyPayloadBytes) - 4*sf + 28 + 16*crc - 20*implicitHeader
	denominator := 4 * (sf - 2*lowDataRateOptimize)

	extraSymbols := 0.0
	if numerator > 0 {
		extraSymbols = math.Ceil(numerator/denominator) * (codingRate + 4)
	}
	payloadSymbols := 8 + extraSymbols

	totalSeconds := preambleDuration + payloadSymbols*symbolDuration
	return time.Duration(totalSeconds * float64(time.Second))
}
