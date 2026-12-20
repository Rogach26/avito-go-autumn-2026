package create_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	tripdomain "github.com/Rogach26/avito-go-autumn-2026/internal/domain/trip"
	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
	"github.com/Rogach26/avito-go-autumn-2026/internal/usecase/trip/create"
)

func TestUseCaseExecute(t *testing.T) {
	t.Parallel()

	controller := gomock.NewController(t)
	repository := NewMocktripRepository(controller)
	txManager := NewMocktxManager(controller)
	metrics := NewMocktripMetrics(controller)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	request := model.CreateTripRequest{
		UserID:     uuid.New(),
		DriverID:   uuid.New(),
		StartPoint: model.Coordinates{Latitude: 59.9, Longitude: 30.3},
		EndPoint:   model.Coordinates{Latitude: 59.8, Longitude: 30.4},
		Price:      100,
	}

	txManager.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) },
	)
	txManager.EXPECT().AfterCommit(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, fn func()) { fn() },
	)
	repository.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, value model.Trip) error {
			if value.UserID != request.UserID || value.Status != model.TripStatusActive {
				t.Fatalf("unexpected trip: %+v", value)
			}
			return nil
		},
	)
	repository.EXPECT().AppendStatusHistory(gomock.Any(), gomock.Any()).Return(nil)
	metrics.EXPECT().Created(gomock.Any())

	result, err := create.New(repository, txManager, metrics, logger).Execute(context.Background(), request)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if result.ID == uuid.Nil || result.DriverID != request.DriverID {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestUseCaseExecuteDriverBusy(t *testing.T) {
	t.Parallel()

	controller := gomock.NewController(t)
	repository := NewMocktripRepository(controller)
	txManager := NewMocktxManager(controller)
	metrics := NewMocktripMetrics(controller)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	request := model.CreateTripRequest{
		UserID:     uuid.New(),
		DriverID:   uuid.New(),
		StartPoint: model.Coordinates{Latitude: 59.9, Longitude: 30.3},
		EndPoint:   model.Coordinates{Latitude: 59.8, Longitude: 30.4},
		Price:      100,
	}

	txManager.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) },
	)
	repository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(tripdomain.ErrDriverBusy)

	_, err := create.New(repository, txManager, metrics, logger).Execute(context.Background(), request)
	if !errors.Is(err, tripdomain.ErrDriverBusy) {
		t.Fatalf("expected ErrDriverBusy, got %v", err)
	}
}

func TestUseCaseDefersCreatedSideEffectsUntilCommit(t *testing.T) {
	t.Parallel()

	controller := gomock.NewController(t)
	repository := NewMocktripRepository(controller)
	txManager := NewMocktxManager(controller)
	metrics := NewMocktripMetrics(controller)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	request := model.CreateTripRequest{
		UserID:     uuid.New(),
		DriverID:   uuid.New(),
		StartPoint: model.Coordinates{Latitude: 59.9, Longitude: 30.3},
		EndPoint:   model.Coordinates{Latitude: 59.8, Longitude: 30.4},
		Price:      100,
	}

	txManager.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) },
	)
	var afterCommit func()
	txManager.EXPECT().AfterCommit(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, fn func()) { afterCommit = fn },
	)
	repository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(nil)
	repository.EXPECT().AppendStatusHistory(gomock.Any(), gomock.Any()).Return(nil)
	metricCalled := false
	metrics.EXPECT().Created(gomock.Any()).Do(func(context.Context) { metricCalled = true })

	if _, err := create.New(repository, txManager, metrics, logger).Execute(t.Context(), request); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if afterCommit == nil {
		t.Fatal("after-commit callback was not registered")
	}
	if metricCalled || logs.Len() != 0 {
		t.Fatal("created side effects ran before commit")
	}

	afterCommit()
	if !metricCalled {
		t.Fatal("created metric did not run after commit")
	}
	if !strings.Contains(logs.String(), "trip created") {
		t.Fatalf("created log missing after commit: %q", logs.String())
	}
}
