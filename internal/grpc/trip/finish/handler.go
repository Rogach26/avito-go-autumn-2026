package finish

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

func (h *Handler) Handle(ctx context.Context, request *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	if request == nil {
		return nil, domainerror.ErrRequestRequired
	}
	id, err := tripconvert.ParseTripID(request.GetTripId())
	if err != nil {
		return nil, domainerror.InvalidArgument(err)
	}
	trip, err := h.useCase.Execute(ctx, id)
	if err != nil {
		return nil, domainerror.ToGRPC(err)
	}
	return tripconvert.TripToProto(trip), nil
}
