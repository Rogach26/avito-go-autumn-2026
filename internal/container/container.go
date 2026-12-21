package container

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Rogach26/avito-go-autumn-2026/internal/config"
	"github.com/Rogach26/avito-go-autumn-2026/internal/consumer/tripcommands"
	pushgateway "github.com/Rogach26/avito-go-autumn-2026/internal/gateway/push"
	grpcserver "github.com/Rogach26/avito-go-autumn-2026/internal/grpc"
	grpctrip "github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip"
	grpcaddposition "github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/addposition"
	grpccreate "github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/create"
	grpcfinish "github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/finish"
	grpcget "github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/get"
	grpclistpositions "github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/listpositions"
	httpapi "github.com/Rogach26/avito-go-autumn-2026/internal/http"
	createpositionhttp "github.com/Rogach26/avito-go-autumn-2026/internal/http/position/create"
	listpositionhttp "github.com/Rogach26/avito-go-autumn-2026/internal/http/position/list"
	createhttp "github.com/Rogach26/avito-go-autumn-2026/internal/http/trip/create"
	finishhttp "github.com/Rogach26/avito-go-autumn-2026/internal/http/trip/finish"
	gethttp "github.com/Rogach26/avito-go-autumn-2026/internal/http/trip/get"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/cache"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/kafka"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/postgres"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/postgres/transaction"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/ratelimit"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/retry"
	"github.com/Rogach26/avito-go-autumn-2026/internal/infra/telemetry"
	"github.com/Rogach26/avito-go-autumn-2026/internal/producer/tripevents"
	processedcommandrepository "github.com/Rogach26/avito-go-autumn-2026/internal/repository/processedcommand"
	triprepository "github.com/Rogach26/avito-go-autumn-2026/internal/repository/trip"
	createposition "github.com/Rogach26/avito-go-autumn-2026/internal/usecase/position/create"
	listposition "github.com/Rogach26/avito-go-autumn-2026/internal/usecase/position/list"
	createusecase "github.com/Rogach26/avito-go-autumn-2026/internal/usecase/trip/create"
	"github.com/Rogach26/avito-go-autumn-2026/internal/usecase/trip/createcommand"
	finishusecase "github.com/Rogach26/avito-go-autumn-2026/internal/usecase/trip/finish"
	getusecase "github.com/Rogach26/avito-go-autumn-2026/internal/usecase/trip/get"
	positionworker "github.com/Rogach26/avito-go-autumn-2026/internal/worker/positions"
)

type Container struct {
	httpServer  *http.Server
	grpcServer  *grpcserver.Server
	pool        *pgxpool.Pool
	push        *pushgateway.Client
	positions   *positionworker.WorkerPool
	consumer    *tripcommands.Consumer
	producer    *kafka.Producer
	tripCache   *cache.Cache
	cacheCancel context.CancelFunc
	cacheDone   chan struct{}
	telemetry   *telemetry.Telemetry
	logger      *slog.Logger
}

func New(ctx context.Context, cfg config.Config) (*Container, error) {
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.OTelServiceName)
	telemetryProviders, err := telemetry.New(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("initialize telemetry: %w", err)
	}

	databaseTracer, err := postgres.NewTracer(
		telemetryProviders.TracerProvider(),
		telemetryProviders.MeterProvider(),
	)
	if err != nil {
		return nil, errors.Join(err, telemetryProviders.Shutdown(ctx))
	}
	pool, err := postgres.NewPool(ctx, cfg, databaseTracer)
	if err != nil {
		return nil, errors.Join(err, telemetryProviders.Shutdown(ctx))
	}

	repository := triprepository.NewRepository(pool, cfg.DatabaseQueryTimeout)
	activeTrips, err := repository.CountActive(ctx)
	if err != nil {
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, nil, nil)
	}

	meter := telemetryProviders.MeterProvider().Meter(cfg.OTelServiceName)
	tripMetrics, err := telemetry.NewTripMetrics(meter, activeTrips)
	if err != nil {
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, nil, nil)
	}
	httpMetrics, err := telemetry.NewHTTPMetrics(meter)
	if err != nil {
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, nil, nil)
	}
	positionMetrics, err := telemetry.NewPositionMetrics(meter)
	if err != nil {
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, nil, nil)
	}
	rpcMetrics, err := telemetry.NewRPCMetrics(meter)
	if err != nil {
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, nil, nil)
	}
	messagingMetrics, err := telemetry.NewMessagingMetrics(meter)
	if err != nil {
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, nil, nil)
	}

	resilienceMetrics, err := telemetry.NewResilienceMetrics(meter)
	if err != nil {
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, nil, nil)
	}
	cacheMetrics, err := telemetry.NewCacheMetrics(meter)
	if err != nil {
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, nil, nil)
	}

	retrier := retry.New(retry.Policy{
		MaxAttempts: cfg.PushRetryMaxAttempts,
		Initial:     cfg.PushBackoffInitial,
		Max:         cfg.PushBackoffMax,
		Multiplier:  cfg.PushBackoffMultiplier,
		Jitter:      cfg.PushBackoffJitter,
	}, logger, resilienceMetrics)
	brokerProducer, err := kafka.NewProducer(cfg.BrokerBrokers, cfg.BrokerRequestTimeout, retrier)
	if err != nil {
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, nil, nil)
	}
	eventProducer := tripevents.New(
		brokerProducer,
		messagingMetrics,
		telemetryProviders.TracerProvider(),
		cfg.TripEventsTopic,
	)

	pushClient, err := pushgateway.New(
		cfg.PushGRPCAddr,
		cfg.PushRequestTimeout,
		telemetryProviders.TracerProvider(),
		rpcMetrics,
		retrier,
		ratelimit.New(cfg.PushRateLimitRPS, cfg.PushRateLimitBurst),
		resilienceMetrics,
	)
	if err != nil {
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, brokerProducer, nil)
	}
	positionWorker, err := positionworker.New(
		repository,
		pushClient,
		positionMetrics,
		logger,
		telemetryProviders.TracerProvider(),
		cfg.PositionCheckInterval,
		cfg.PositionStaleAfter,
		cfg.PushRequestTimeout,
		cfg.PositionWorkers,
		cfg.PositionQueueSize,
	)
	if err != nil {
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, brokerProducer, pushClient)
	}

	txManager := transaction.NewManager(pool, cfg.DatabaseQueryTimeout, logger)
	tripCache := cache.New(repository, cacheMetrics, cfg.CacheShards, cfg.CacheMaxEntries, cfg.CacheTTL)
	createUseCase := createusecase.New(repository, txManager, tripMetrics, logger, tripCache)
	getUseCase := getusecase.New(tripCache)
	finishUseCase := finishusecase.New(repository, txManager, tripMetrics, eventProducer, logger, tripCache)
	createPositionUseCase := createposition.New(repository, txManager, positionMetrics, positionWorker, tripCache)
	listPositionUseCase := listposition.New(repository)

	processedCommandRepository := processedcommandrepository.NewRepository(pool, cfg.DatabaseQueryTimeout)
	createCommandUseCase := createcommand.New(processedCommandRepository, createUseCase, txManager)
	consumerClient, err := kafka.NewConsumerClient(
		cfg.BrokerBrokers,
		cfg.ConsumerGroup,
		cfg.TripCommandsTopic,
	)
	if err != nil {
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, brokerProducer, pushClient)
	}
	consumerLag := tripcommands.NewConsumerLag(
		consumerClient,
		cfg.ConsumerGroup,
		cfg.TripCommandsTopic,
		cfg.BrokerRequestTimeout,
		messagingMetrics.SetConsumerLag,
		logger,
	)
	commandHandler := tripcommands.NewHandler(
		createCommandUseCase,
		brokerProducer,
		cfg.TripCommandsDLQTopic,
		messagingMetrics,
		logger,
		telemetryProviders.TracerProvider(),
	)
	commandConsumer := tripcommands.NewConsumer(
		consumerClient,
		commandHandler,
		consumerLag.Run,
		logger,
		telemetryProviders.TracerProvider(),
		cfg.BrokerRequestTimeout,
	)

	httpHandler := httpapi.NewServer(
		createhttp.NewHandler(createUseCase, logger),
		gethttp.NewHandler(getUseCase, logger),
		finishhttp.NewHandler(finishUseCase, logger),
		createpositionhttp.NewHandler(createPositionUseCase, logger),
		listpositionhttp.NewHandler(listPositionUseCase, logger),
		pool,
		cfg.DatabaseQueryTimeout,
	)
	httpServer := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpapi.NewRouter(
			httpHandler,
			logger,
			telemetryProviders.TracerProvider(),
			httpMetrics,
		),
		ReadTimeout:       cfg.HTTPReadTimeout,
		ReadHeaderTimeout: cfg.HTTPReadHeaderTimeout,
		WriteTimeout:      cfg.HTTPWriteTimeout,
		IdleTimeout:       cfg.HTTPIdleTimeout,
	}

	grpcTripServer := grpctrip.NewServer(
		grpccreate.NewHandler(createUseCase),
		grpcget.NewHandler(getUseCase),
		grpcfinish.NewHandler(finishUseCase),
		grpcaddposition.NewHandler(createPositionUseCase),
		grpclistpositions.NewHandler(listPositionUseCase),
	)
	grpcServer, err := grpcserver.NewServer(
		cfg.GRPCAddr,
		grpcTripServer,
		logger,
		telemetryProviders.TracerProvider(),
		rpcMetrics,
	)
	if err != nil {
		consumerClient.Close()
		return nil, cleanupStartup(ctx, cfg.ShutdownTimeout, err, pool, telemetryProviders, brokerProducer, pushClient)
	}

	return &Container{
		httpServer: httpServer,
		grpcServer: grpcServer,
		pool:       pool,
		push:       pushClient,
		positions:  positionWorker,
		consumer:   commandConsumer,
		producer:   brokerProducer,
		tripCache:  tripCache,
		telemetry:  telemetryProviders,
		logger:     logger,
	}, nil
}

func cleanupStartup(
	ctx context.Context,
	timeout time.Duration,
	cause error,
	pool *pgxpool.Pool,
	telemetryProviders *telemetry.Telemetry,
	producer *kafka.Producer,
	pushClient *pushgateway.Client,
) error {
	closeContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()

	var cleanupError error
	if producer != nil {
		cleanupError = errors.Join(cleanupError, producer.Close(closeContext))
	}
	if pushClient != nil {
		cleanupError = errors.Join(cleanupError, pushClient.Close())
	}
	pool.Close()
	return errors.Join(cause, cleanupError, telemetryProviders.Shutdown(closeContext))
}

func (c *Container) Start(ctx context.Context) {
	cacheContext, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c.cacheCancel = cancel
	c.cacheDone = make(chan struct{})
	go func() {
		defer close(c.cacheDone)
		c.logger.Info("trip cache cleanup started")
		c.tripCache.Run(cacheContext)
		c.logger.Info("trip cache cleanup stopped")
	}()
	c.positions.Start(ctx)
	c.consumer.Start(ctx)
}

func (c *Container) Run() error {
	c.logger.Info(
		"service started",
		"http_addr", c.httpServer.Addr,
		"grpc_addr", c.grpcServer.Address(),
	)

	serverErrors := make(chan error, 2)
	go func() {
		err := c.httpServer.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		} else if err != nil {
			err = fmt.Errorf("serve HTTP: %w", err)
		}
		serverErrors <- err
	}()
	go func() {
		err := c.grpcServer.Run()
		if err != nil {
			err = fmt.Errorf("serve gRPC: %w", err)
		}
		serverErrors <- err
	}()

	return <-serverErrors
}

func (c *Container) Shutdown(ctx context.Context) error {
	serverErrors := make(chan error, 2)
	go func() {
		var serverError error
		if err := c.httpServer.Shutdown(ctx); err != nil {
			serverError = fmt.Errorf("shutdown HTTP server: %w", err)
			if closeErr := c.httpServer.Close(); closeErr != nil {
				serverError = errors.Join(serverError, fmt.Errorf("close HTTP server: %w", closeErr))
			}
		}
		serverErrors <- serverError
	}()
	go func() {
		var serverError error
		if err := c.grpcServer.GracefulStop(ctx); err != nil {
			serverError = fmt.Errorf("shutdown gRPC server: %w", err)
		}
		serverErrors <- serverError
	}()

	var shutdownError error
	for range 2 {
		shutdownError = errors.Join(shutdownError, <-serverErrors)
	}
	c.cacheCancel()
	if err := c.consumer.Shutdown(ctx); err != nil {
		shutdownError = errors.Join(shutdownError, fmt.Errorf("shutdown trip command consumer: %w", err))
	}
	if err := c.positions.Shutdown(ctx); err != nil {
		shutdownError = errors.Join(shutdownError, fmt.Errorf("shutdown position worker: %w", err))
	}
	select {
	case <-c.cacheDone:
	case <-ctx.Done():
		shutdownError = errors.Join(shutdownError, fmt.Errorf("stop cache cleanup: %w", ctx.Err()))
	}
	if err := c.producer.Close(ctx); err != nil {
		shutdownError = errors.Join(shutdownError, fmt.Errorf("close Kafka producer: %w", err))
	}
	if err := c.push.Close(); err != nil {
		shutdownError = errors.Join(shutdownError, fmt.Errorf("close Push Service client: %w", err))
	}

	poolClosed := make(chan struct{})
	go func() {
		c.pool.Close()
		close(poolClosed)
	}()
	select {
	case <-poolClosed:
	case <-ctx.Done():
		shutdownError = errors.Join(shutdownError, fmt.Errorf("close database pool: %w", ctx.Err()))
	}

	if err := c.telemetry.Shutdown(ctx); err != nil {
		shutdownError = errors.Join(shutdownError, fmt.Errorf("shutdown telemetry: %w", err))
	}
	if shutdownError == nil {
		c.logger.Info("service stopped")
	}
	return shutdownError
}
