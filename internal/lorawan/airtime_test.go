package lorawan

import (
	"testing"
	"time"
)

func TestTimeOnAirSF7BW125(t *testing.T) {
	// Hand-computed per Semtech AN1200.22 for SF7/BW125kHz/CR4-5, explicit
	// header, CRC on, 8-symbol preamble:
	//   Tsym = 2^7/125000 = 1.024ms
	//   Tpreamble = 12.25 * 1.024ms = 12.544ms
	// PL=13 (empty FRMPayload + 13B LoRaWAN overhead):
	//   payloadSymbNb = 8 + ceil((8*13-28+28+16)/28)*5 = 8 + 5*5 = 33
	//   Tpayload = 33 * 1.024ms = 33.792ms -> total 46.336ms
	// PL=23 (10B FRMPayload + 13B overhead):
	//   payloadSymbNb = 8 + ceil((8*23-28+28+16)/28)*5 = 8 + 8*5 = 48
	//   Tpayload = 48 * 1.024ms = 49.152ms -> total 61.696ms
	cases := []struct {
		phyBytes int
		want     time.Duration
	}{
		{13, 46336 * time.Microsecond},
		{23, 61696 * time.Microsecond},
	}

	const tolerance = 2 * time.Microsecond
	for _, c := range cases {
		got := TimeOnAir(7, 125000, c.phyBytes)
		diff := got - c.want
		if diff < -tolerance || diff > tolerance {
			t.Errorf("TimeOnAir(7, 125000, %d) = %s, want %s (+/- %s)", c.phyBytes, got, c.want, tolerance)
		}
	}
}

func TestTimeOnAirIncreasesWithPayload(t *testing.T) {
	small := TimeOnAir(7, 125000, 13)
	large := TimeOnAir(7, 125000, 100)
	if large <= small {
		t.Fatalf("expected airtime to increase with payload size: small=%s large=%s", small, large)
	}
}
