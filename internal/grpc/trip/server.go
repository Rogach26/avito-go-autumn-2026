package trip

import (
	"context"

	tripv1 "github.com/Rogach26/avito-go-autumn-2026/internal/generated/trip/v1"
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/addposition"
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/create"
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/finish"
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/get"
	"github.com/Rogach26/avito-go-autumn-2026/internal/grpc/trip/listpositions"
)

type Server struct {
	tripv1.UnimplementedTripServiceServer
	create        *create.Handler
	get           *get.Handler
	finish        *finish.Handler
	addPosition   *addposition.Handler
	listPositions *listpositions.Handler
}

func NewServer(
	createHandler *create.Handler,
	getHandler *get.Handler,
	finishHandler *finish.Handler,
	addPositionHandler *addposition.Handler,
	listPositionsHandler *listpositions.Handler,
) *Server {
	return &Server{
		create:        createHandler,
		get:           getHandler,
		finish:        finishHandler,
		addPosition:   addPositionHandler,
		listPositions: listPositionsHandler,
	}
}

func (s *Server) CreateTrip(ctx context.Context, request *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	return s.create.Handle(ctx, request)
}

func (s *Server) GetTrip(ctx context.Context, request *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	return s.get.Handle(ctx, request)
}

func (s *Server) FinishTrip(ctx context.Context, request *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	return s.finish.Handle(ctx, request)
}

func (s *Server) AddPosition(ctx context.Context, request *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	return s.addPosition.Handle(ctx, request)
}

func (s *Server) ListPositions(ctx context.Context, request *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	return s.listPositions.Handle(ctx, request)
}
