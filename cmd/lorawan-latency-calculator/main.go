// Command lorawan-latency-calculator measures, end to end and in
// nanoseconds, how long a LoRaWAN uplink takes to travel from gateway
// reception to final consumption by an end-user MQTT subscriber.
//
// It assumes a single device behind a single gateway, which lets it pair
// messages observed on each of the three subscribed topics strictly by
// arrival order instead of by decoding and matching payload content.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SmartCampusMaua/lorawan-latency-calculator/internal/config"
	"github.com/SmartCampusMaua/lorawan-latency-calculator/internal/latency"
	"github.com/SmartCampusMaua/lorawan-latency-calculator/internal/mqttclient"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	var (
		configPath   = flag.String("config", "config.yaml", "path to YAML config file (missing file falls back to defaults/flags)")
		devEUI       = flag.String("dev-eui", "", "device EUI to measure (overrides config)")
		gatewayEUI   = flag.String("gateway-eui", "", "gateway EUI to measure (overrides config)")
		duration     = flag.Float64("duration", -1, "how long to run, in minutes (overrides config; stops the run when reached; use 0 to disable this stop condition)")
		packets      = flag.Int("packets", -1, "stop once this many complete uplinks have been measured (overrides config; whichever of -duration/-packets is reached first wins; use 0 to disable this stop condition)")
		output       = flag.String("output", "", "path to write the latency report to (overrides config)")
		endUserTopic = flag.String("end-user-topic", "", "topic on the end-user broker to subscribe to (overrides config)")
	)
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	if *devEUI != "" {
		cfg.DevEUI = *devEUI
	}
	if *gatewayEUI != "" {
		cfg.GatewayEUI = *gatewayEUI
	}
	if *duration >= 0 {
		cfg.DurationMinutes = *duration
	}
	if *packets >= 0 {
		cfg.PacketCount = *packets
	}
	if *output != "" {
		cfg.OutputFile = *output
	}
	if *endUserTopic != "" {
		cfg.EndUser.Topic = *endUserTopic
	}

	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}

	return runSession(cfg)
}

func runSession(cfg config.Config) error {
	reportFile, err := os.Create(cfg.OutputFile)
	if err != nil {
		return fmt.Errorf("creating report file: %w", err)
	}
	defer reportFile.Close()

	reporter := latency.NewReporter(reportFile)
	sink := latency.NewCountingSink(reporter, cfg.PacketCount)
	collector := latency.NewCollector(cfg.DevEUI, cfg.SpreadingFactor, cfg.BandwidthHz, sink)

	gatewayTopic := cfg.GatewayTopic()
	appTopic := cfg.ApplicationTopic()

	plannedDuration := "unlimited"
	if d := cfg.Duration(); d > 0 {
		plannedDuration = d.String()
	}
	packetCountLimit := "unlimited"
	if cfg.PacketCount > 0 {
		packetCountLimit = fmt.Sprintf("%d", cfg.PacketCount)
	}

	startedAt := time.Now()
	reporter.WriteHeader(map[string]string{
		"devEUI":              cfg.DevEUI,
		"gatewayEUI":          cfg.GatewayEUI,
		"applicationID":       cfg.ApplicationID,
		"networkServerBroker": cfg.NetworkServer.Addr(),
		"gatewayTopic":        gatewayTopic,
		"applicationTopic":    appTopic,
		"endUserBroker":       cfg.EndUser.Addr(),
		"endUserTopic":        cfg.EndUser.Topic,
		"startedAt":           startedAt.In(latency.DisplayLocation).Format(time.RFC3339),
		"plannedDuration":     plannedDuration,
		"packetCountLimit":    packetCountLimit,
	}, []string{
		"devEUI", "gatewayEUI", "applicationID",
		"networkServerBroker", "gatewayTopic", "applicationTopic",
		"endUserBroker", "endUserTopic",
		"startedAt", "plannedDuration", "packetCountLimit",
	})

	nsClient, err := mqttclient.Connect(cfg.NetworkServer, "lorawan-latency-ns")
	if err != nil {
		return fmt.Errorf("network server broker: %w", err)
	}
	defer nsClient.Disconnect()

	if err := nsClient.Subscribe(gatewayTopic, func(_ []byte) {
		collector.OnGatewayTopicMessage()
	}); err != nil {
		return fmt.Errorf("subscribing to gateway topic: %w", err)
	}
	log.Printf("subscribed to %s on %s", gatewayTopic, cfg.NetworkServer.Addr())

	if err := nsClient.Subscribe(appTopic, func(payload []byte) {
		collector.OnApplicationTopicMessage(payload)
	}); err != nil {
		return fmt.Errorf("subscribing to application topic: %w", err)
	}
	log.Printf("subscribed to %s on %s", appTopic, cfg.NetworkServer.Addr())

	endUserClient, err := mqttclient.Connect(cfg.EndUser.Broker, "lorawan-latency-enduser")
	if err != nil {
		return fmt.Errorf("end-user broker: %w", err)
	}
	defer endUserClient.Disconnect()

	if err := endUserClient.Subscribe(cfg.EndUser.Topic, func(_ []byte) {
		collector.OnEndUserTopicMessage()
	}); err != nil {
		return fmt.Errorf("subscribing to end-user topic: %w", err)
	}
	log.Printf("subscribed to %s on %s", cfg.EndUser.Topic, cfg.EndUser.Addr())

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var timeout <-chan time.Time
	if d := cfg.Duration(); d > 0 {
		timeout = time.After(d)
	}

	log.Printf("running until duration=%s or packetCount=%s is reached (Ctrl+C to stop early)", plannedDuration, packetCountLimit)
	select {
	case <-timeout:
		log.Printf("duration elapsed, stopping")
	case <-sink.Done():
		log.Printf("packet count limit (%d) reached, stopping", cfg.PacketCount)
	case <-ctx.Done():
		log.Printf("interrupted, stopping")
	}

	collector.Flush()
	reporter.WriteSummary()
	log.Printf("report written to %s", cfg.OutputFile)
	return nil
}
