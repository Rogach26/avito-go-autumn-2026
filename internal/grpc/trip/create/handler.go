package create

import (
	"context"

	tripv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/trip/v1"
	tripconvert "github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/convert"
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/domainerror"
)

type Handler struct {
	useCase tripUseCase
}

func NewHandler(useCase tripUseCase) *Handler {
	return &Handler{useCase: useCase}
}

func (h *Handler) Handle(ctx context.Context, request *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	if request == nil {
		return nil, domainerror.ErrRequestRequired
	}
	params, err := tripconvert.CreateTripRequestFromProto(request)
	if err != nil {
		return nil, domainerror.InvalidArgument(err)
	}
	trip, err := h.useCase.Execute(ctx, params)
	if err != nil {
		return nil, domainerror.ToGRPC(err)
	}
	return tripconvert.TripToProto(trip), nil
}
