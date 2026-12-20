package createcommand

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	tripdomain "github.com/Rogach26/avito-go-autumn-2026/internal/domain/trip"
	"github.com/Rogach26/avito-go-autumn-2026/internal/model"
)

func TestExecuteCreatesAndRegistersCommand(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	repository := NewMockcommandRepository(ctrl)
	creator := NewMocktripCreator(ctrl)
	txManager := NewMocktxManager(ctrl)
	allowTransaction(t, txManager)

	commandID := uuid.New()
	request := model.CreateTripRequest{}
	trip := model.Trip{ID: uuid.New()}
	repository.EXPECT().Find(gomock.Any(), commandID).Return(uuid.Nil, false, nil)
	creator.EXPECT().Execute(gomock.Any(), request).Return(trip, nil)
	repository.EXPECT().Save(gomock.Any(), commandID, trip.ID).Return(true, nil)

	created, result, err := New(repository, creator, txManager).Execute(t.Context(), commandID, request)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if result != ResultCreated || created.ID != trip.ID {
		t.Fatalf("unexpected result: trip=%+v result=%q", created, result)
	}
}

func TestExecuteReturnsDuplicateWithoutCreating(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	repository := NewMockcommandRepository(ctrl)
	creator := NewMocktripCreator(ctrl)
	txManager := NewMocktxManager(ctrl)
	allowTransaction(t, txManager)

	commandID := uuid.New()
	repository.EXPECT().Find(gomock.Any(), commandID).Return(uuid.New(), true, nil)

	_, result, err := New(repository, creator, txManager).Execute(t.Context(), commandID, model.CreateTripRequest{})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if result != ResultDuplicate {
		t.Fatalf("result = %q, want %q", result, ResultDuplicate)
	}
}

func TestExecuteReturnsDuplicateAfterConcurrentInsert(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	repository := NewMockcommandRepository(ctrl)
	creator := NewMocktripCreator(ctrl)
	txManager := NewMocktxManager(ctrl)
	allowTransaction(t, txManager)

	commandID := uuid.New()
	request := model.CreateTripRequest{}
	trip := model.Trip{ID: uuid.New()}
	repository.EXPECT().Find(gomock.Any(), commandID).Return(uuid.Nil, false, nil)
	creator.EXPECT().Execute(gomock.Any(), request).Return(trip, nil)
	repository.EXPECT().Save(gomock.Any(), commandID, trip.ID).Return(false, nil)

	_, result, err := New(repository, creator, txManager).Execute(t.Context(), commandID, request)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if result != ResultDuplicate {
		t.Fatalf("result = %q, want %q", result, ResultDuplicate)
	}
}

func TestExecuteRechecksCommandAfterDriverBusy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		found      bool
		wantResult Result
		wantErr    error
	}{
		{name: "concurrent duplicate", found: true, wantResult: ResultDuplicate},
		{name: "driver already busy", wantErr: tripdomain.ErrDriverBusy},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctrl := gomock.NewController(t)
			repository := NewMockcommandRepository(ctrl)
			creator := NewMocktripCreator(ctrl)
			txManager := NewMocktxManager(ctrl)
			ctx := t.Context()
			txContext, cancel := context.WithCancel(ctx)
			defer cancel()
			commandID := uuid.New()
			request := model.CreateTripRequest{}

			gomock.InOrder(
				txManager.EXPECT().Do(ctx, gomock.Any()).DoAndReturn(
					func(_ context.Context, fn func(context.Context) error) error {
						defer cancel()
						return fn(txContext)
					},
				),
				repository.EXPECT().Find(txContext, commandID).Return(uuid.Nil, false, nil),
				creator.EXPECT().Execute(txContext, request).Return(model.Trip{}, tripdomain.ErrDriverBusy),
				repository.EXPECT().Find(ctx, commandID).DoAndReturn(
					func(context.Context, uuid.UUID) (uuid.UUID, bool, error) {
						if txContext.Err() == nil {
							t.Fatal("command rechecked before transaction ended")
						}
						return uuid.Nil, test.found, nil
					},
				),
			)

			_, result, err := New(repository, creator, txManager).Execute(ctx, commandID, request)
			if result != test.wantResult || !errors.Is(err, test.wantErr) {
				t.Fatalf("execute = (%q, %v), want (%q, %v)", result, err, test.wantResult, test.wantErr)
			}
		})
	}
}

func TestExecuteWrapsCreationError(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	repository := NewMockcommandRepository(ctrl)
	creator := NewMocktripCreator(ctrl)
	txManager := NewMocktxManager(ctrl)
	allowTransaction(t, txManager)

	commandID := uuid.New()
	request := model.CreateTripRequest{}
	want := errors.New("create failed")
	repository.EXPECT().Find(gomock.Any(), commandID).Return(uuid.Nil, false, nil)
	creator.EXPECT().Execute(gomock.Any(), request).Return(model.Trip{}, want)

	_, _, err := New(repository, creator, txManager).Execute(t.Context(), commandID, request)
	if !errors.Is(err, want) {
		t.Fatalf("execute error = %v, want %v", err, want)
	}
}

func allowTransaction(t *testing.T, txManager *MocktxManager) {
	t.Helper()
	txManager.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		},
	)
}
