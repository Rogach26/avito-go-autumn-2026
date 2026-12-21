package config

import (
	"fmt"
	"log/slog"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr                string
	LogLevel                slog.Level
	ShutdownTimeout         time.Duration
	DatabaseURL             string
	DatabaseMaxConns        int32
	DatabaseMinConns        int32
	DatabaseMaxConnLifetime time.Duration
	DatabaseConnectTimeout  time.Duration
	DatabaseQueryTimeout    time.Duration
	HTTPReadTimeout         time.Duration
	HTTPReadHeaderTimeout   time.Duration
	HTTPWriteTimeout        time.Duration
	HTTPIdleTimeout         time.Duration
	OTelServiceName         string
	OTelExporterEndpoint    string
	OTelExporterProtocol    string
	OTelResourceAttributes  string
	OTelTracesSampler       string
	PositionCheckInterval   time.Duration
	PositionStaleAfter      time.Duration
	PositionWorkers         int
	PositionQueueSize       int
	PushHTTPURL             string
	PushRequestTimeout      time.Duration
	GRPCAddr                string
	PushGRPCAddr            string
	BrokerBrokers           []string
	BrokerRequestTimeout    time.Duration
	TripEventsTopic         string
	TripCommandsTopic       string
	TripCommandsDLQTopic    string
	ConsumerGroup           string
	PushRetryMaxAttempts    int
	PushBackoffInitial      time.Duration
	PushBackoffMax          time.Duration
	PushBackoffMultiplier   float64
	PushBackoffJitter       float64
	PushRateLimitRPS        int
	PushRateLimitBurst      int
	CacheTTL                time.Duration
	CacheMaxEntries         int
	CacheShards             int
}

type grpcAndKafkaConfig struct {
	grpcAddr             string
	pushGRPCAddr         string
	brokerBrokers        []string
	brokerRequestTimeout time.Duration
	tripEventsTopic      string
	tripCommandsTopic    string
	tripCommandsDLQ      string
	consumerGroup        string
}

func Load() (Config, error) {
	httpAddr, err := readRequiredStringEnv("HTTP_ADDR")
	if err != nil {
		return Config{}, err
	}
	logLevel, err := readLogLevelEnv("LOG_LEVEL")
	if err != nil {
		return Config{}, err
	}
	shutdownTimeout, err := readDurationEnv("SHUTDOWN_TIMEOUT")
	if err != nil {
		return Config{}, err
	}
	databaseURL, err := readRequiredStringEnv("DATABASE_URL")
	if err != nil {
		return Config{}, err
	}
	databaseMaxConns, err := readInt32Env("DATABASE_MAX_CONNS")
	if err != nil {
		return Config{}, err
	}
	databaseMinConns, err := readInt32Env("DATABASE_MIN_CONNS")
	if err != nil {
		return Config{}, err
	}
	if databaseMaxConns <= 0 {
		return Config{}, fmt.Errorf("DATABASE_MAX_CONNS must be greater than zero")
	}
	if databaseMinConns < 0 {
		return Config{}, fmt.Errorf("DATABASE_MIN_CONNS must not be negative")
	}
	if databaseMinConns > databaseMaxConns {
		return Config{}, fmt.Errorf("DATABASE_MIN_CONNS must not exceed DATABASE_MAX_CONNS")
	}
	databaseMaxConnLifetime, err := readDurationEnv("DATABASE_MAX_CONN_LIFETIME")
	if err != nil {
		return Config{}, err
	}
	databaseConnectTimeout, err := readDurationEnv("DATABASE_CONNECT_TIMEOUT")
	if err != nil {
		return Config{}, err
	}
	databaseQueryTimeout, err := readDurationEnv("DATABASE_QUERY_TIMEOUT")
	if err != nil {
		return Config{}, err
	}
	httpReadTimeout, err := readDurationEnv("HTTP_READ_TIMEOUT")
	if err != nil {
		return Config{}, err
	}
	httpReadHeaderTimeout, err := readDurationEnv("HTTP_READ_HEADER_TIMEOUT")
	if err != nil {
		return Config{}, err
	}
	httpWriteTimeout, err := readDurationEnv("HTTP_WRITE_TIMEOUT")
	if err != nil {
		return Config{}, err
	}
	httpIdleTimeout, err := readDurationEnv("HTTP_IDLE_TIMEOUT")
	if err != nil {
		return Config{}, err
	}
	otelServiceName, err := readRequiredStringEnv("OTEL_SERVICE_NAME")
	if err != nil {
		return Config{}, err
	}
	otelExporterEndpoint, err := readRequiredStringEnv("OTEL_EXPORTER_OTLP_ENDPOINT")
	if err != nil {
		return Config{}, err
	}
	otelExporterProtocol, err := readRequiredStringEnv("OTEL_EXPORTER_OTLP_PROTOCOL")
	if err != nil {
		return Config{}, err
	}
	if otelExporterProtocol != "http/protobuf" {
		return Config{}, fmt.Errorf("OTEL_EXPORTER_OTLP_PROTOCOL must be http/protobuf")
	}
	otelResourceAttributes, err := readRequiredStringEnv("OTEL_RESOURCE_ATTRIBUTES")
	if err != nil {
		return Config{}, err
	}
	otelTracesSampler, err := readRequiredStringEnv("OTEL_TRACES_SAMPLER")
	if err != nil {
		return Config{}, err
	}
	if otelTracesSampler != "parentbased_always_on" {
		return Config{}, fmt.Errorf("OTEL_TRACES_SAMPLER must be parentbased_always_on")
	}
	positionCheckInterval, err := readDurationEnv("POSITION_CHECK_INTERVAL")
	if err != nil {
		return Config{}, err
	}
	positionStaleAfter, err := readDurationEnv("POSITION_STALE_AFTER")
	if err != nil {
		return Config{}, err
	}
	positionWorkers, err := readPositiveIntEnv("POSITION_WORKERS")
	if err != nil {
		return Config{}, err
	}
	positionQueueSize, err := readPositiveIntEnv("POSITION_QUEUE_SIZE")
	if err != nil {
		return Config{}, err
	}
	pushHTTPURL := strings.TrimSpace(os.Getenv("PUSH_HTTP_URL"))
	grpcAndKafka, err := loadGRPCAndKafkaConfig()
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		HTTPAddr:                httpAddr,
		LogLevel:                logLevel,
		ShutdownTimeout:         shutdownTimeout,
		DatabaseURL:             databaseURL,
		DatabaseMaxConns:        databaseMaxConns,
		DatabaseMinConns:        databaseMinConns,
		DatabaseMaxConnLifetime: databaseMaxConnLifetime,
		DatabaseConnectTimeout:  databaseConnectTimeout,
		DatabaseQueryTimeout:    databaseQueryTimeout,
		HTTPReadTimeout:         httpReadTimeout,
		HTTPReadHeaderTimeout:   httpReadHeaderTimeout,
		HTTPWriteTimeout:        httpWriteTimeout,
		HTTPIdleTimeout:         httpIdleTimeout,
		OTelServiceName:         otelServiceName,
		OTelExporterEndpoint:    otelExporterEndpoint,
		OTelExporterProtocol:    otelExporterProtocol,
		OTelResourceAttributes:  otelResourceAttributes,
		OTelTracesSampler:       otelTracesSampler,
		PositionCheckInterval:   positionCheckInterval,
		PositionStaleAfter:      positionStaleAfter,
		PositionWorkers:         positionWorkers,
		PositionQueueSize:       positionQueueSize,
		PushHTTPURL:             pushHTTPURL,
		GRPCAddr:                grpcAndKafka.grpcAddr,
		PushGRPCAddr:            grpcAndKafka.pushGRPCAddr,
		BrokerBrokers:           grpcAndKafka.brokerBrokers,
		BrokerRequestTimeout:    grpcAndKafka.brokerRequestTimeout,
		TripEventsTopic:         grpcAndKafka.tripEventsTopic,
		TripCommandsTopic:       grpcAndKafka.tripCommandsTopic,
		TripCommandsDLQTopic:    grpcAndKafka.tripCommandsDLQ,
		ConsumerGroup:           grpcAndKafka.consumerGroup,
	}
	if err := cfg.loadResilienceAndCache(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func loadGRPCAndKafkaConfig() (grpcAndKafkaConfig, error) {
	grpcAddr, err := readRequiredStringEnv("GRPC_ADDR")
	if err != nil {
		return grpcAndKafkaConfig{}, err
	}
	pushGRPCAddr, err := readRequiredStringEnv("PUSH_GRPC_ADDR")
	if err != nil {
		return grpcAndKafkaConfig{}, err
	}
	brokerBrokers, err := readStringListEnv("BROKER_BROKERS")
	if err != nil {
		return grpcAndKafkaConfig{}, err
	}
	brokerRequestTimeout, err := readDurationEnv("BROKER_REQUEST_TIMEOUT")
	if err != nil {
		return grpcAndKafkaConfig{}, err
	}
	tripEventsTopic, err := readRequiredStringEnv("TRIP_EVENTS_TOPIC")
	if err != nil {
		return grpcAndKafkaConfig{}, err
	}
	tripCommandsTopic, err := readRequiredStringEnv("TRIP_COMMANDS_TOPIC")
	if err != nil {
		return grpcAndKafkaConfig{}, err
	}
	tripCommandsDLQ, err := readRequiredStringEnv("TRIP_COMMANDS_DLQ_TOPIC")
	if err != nil {
		return grpcAndKafkaConfig{}, err
	}
	consumerGroup, err := readRequiredStringEnv("CONSUMER_GROUP")
	if err != nil {
		return grpcAndKafkaConfig{}, err
	}

	return grpcAndKafkaConfig{
		grpcAddr:             grpcAddr,
		pushGRPCAddr:         pushGRPCAddr,
		brokerBrokers:        brokerBrokers,
		brokerRequestTimeout: brokerRequestTimeout,
		tripEventsTopic:      tripEventsTopic,
		tripCommandsTopic:    tripCommandsTopic,
		tripCommandsDLQ:      tripCommandsDLQ,
		consumerGroup:        consumerGroup,
	}, nil
}

func (c *Config) loadResilienceAndCache() error {
	var err error
	if c.PushRequestTimeout, err = readDurationEnv("PUSH_REQUEST_TIMEOUT"); err != nil {
		return err
	}
	if c.PushRetryMaxAttempts, err = readPositiveIntEnv("PUSH_RETRY_MAX_ATTEMPTS"); err != nil {
		return err
	}
	if c.PushBackoffInitial, err = readDurationEnv("PUSH_BACKOFF_INITIAL"); err != nil {
		return err
	}
	if c.PushBackoffMax, err = readDurationEnv("PUSH_BACKOFF_MAX"); err != nil {
		return err
	}
	if c.PushBackoffMax < c.PushBackoffInitial {
		return fmt.Errorf("PUSH_BACKOFF_MAX must be at least PUSH_BACKOFF_INITIAL")
	}
	if c.PushBackoffMultiplier, err = readFloatEnv("PUSH_BACKOFF_MULTIPLIER"); err != nil {
		return err
	}
	if c.PushBackoffMultiplier <= 1 {
		return fmt.Errorf("PUSH_BACKOFF_MULTIPLIER must be greater than one")
	}
	if c.PushBackoffJitter, err = readFloatEnv("PUSH_BACKOFF_JITTER"); err != nil {
		return err
	}
	if c.PushBackoffJitter <= 0 || c.PushBackoffJitter > 1 {
		return fmt.Errorf("PUSH_BACKOFF_JITTER must be in (0, 1]")
	}
	if c.PushRateLimitRPS, err = readPositiveIntEnv("PUSH_RATE_LIMIT_RPS"); err != nil {
		return err
	}
	if c.PushRateLimitBurst, err = readPositiveIntEnv("PUSH_RATE_LIMIT_BURST"); err != nil {
		return err
	}
	if c.CacheTTL, err = readDurationEnv("CACHE_TTL"); err != nil {
		return err
	}
	if c.CacheMaxEntries, err = readPositiveIntEnv("CACHE_MAX_ENTRIES"); err != nil {
		return err
	}
	if c.CacheShards, err = readPositiveIntEnv("CACHE_SHARDS"); err != nil {
		return err
	}
	if c.CacheShards > c.CacheMaxEntries {
		return fmt.Errorf("CACHE_SHARDS must not exceed CACHE_MAX_ENTRIES")
	}
	return nil
}

func readRequiredStringEnv(name string) (string, error) {
	value, ok := os.LookupEnv(name)
	value = strings.TrimSpace(value)
	if !ok || value == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return value, nil
}

func readStringListEnv(name string) ([]string, error) {
	value, err := readRequiredStringEnv(name)
	if err != nil {
		return nil, err
	}

	parts := strings.Split(value, ",")
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("%s contains an empty value", name)
		}
		values = append(values, part)
	}
	return values, nil
}

func readDurationEnv(name string) (time.Duration, error) {
	value, err := readRequiredStringEnv(name)
	if err != nil {
		return 0, err
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("%s must be greater than zero", name)
	}
	return parsed, nil
}

func readInt32Env(name string) (int32, error) {
	value, err := readRequiredStringEnv(name)
	if err != nil {
		return 0, err
	}
	parsed, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	return int32(parsed), nil
}

func readPositiveIntEnv(name string) (int, error) {
	value, err := readRequiredStringEnv(name)
	if err != nil {
		return 0, err
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("%s must be greater than zero", name)
	}
	return parsed, nil
}

func readFloatEnv(name string) (float64, error) {
	value, err := readRequiredStringEnv(name)
	if err != nil {
		return 0, err
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	if math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return 0, fmt.Errorf("%s must be a finite number", name)
	}
	return parsed, nil
}

func readLogLevelEnv(name string) (slog.Level, error) {
	value, err := readRequiredStringEnv(name)
	if err != nil {
		return 0, err
	}
	switch strings.ToLower(value) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("parse %s: unsupported level %q", name, value)
	}
}
