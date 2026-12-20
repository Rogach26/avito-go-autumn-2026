package listpositions

import (
	"context"

	tripv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/trip/v1"
	tripconvert "github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/convert"
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/domainerror"
)

type Handler struct {
	useCase positionUseCase
}

func NewHandler(useCase positionUseCase) *Handler {
	return &Handler{useCase: useCase}
}

func (h *Handler) Handle(ctx context.Context, request *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	if request == nil {
		return nil, domainerror.ErrRequestRequired
	}
	id, err := tripconvert.ParseTripID(request.GetTripId())
	if err != nil {
		return nil, domainerror.InvalidArgument(err)
	}
	positions, err := h.useCase.Execute(ctx, id)
	if err != nil {
		return nil, domainerror.ToGRPC(err)
	}
	response := &tripv1.ListPositionsResponse{Positions: make([]*tripv1.Position, 0, len(positions))}
	for _, position := range positions {
		response.Positions = append(response.Positions, tripconvert.PositionToProto(position))
	}
	return response, nil
}
