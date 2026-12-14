package intervals

import (
	"context"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/bs-tools/trailrunn.ing/internal/authn"
	"github.com/bs-tools/trailrunn.ing/internal/errreport"
	intervalsv1 "github.com/bs-tools/trailrunn.ing/internal/gen/intervals/v1"
	"github.com/bs-tools/trailrunn.ing/internal/gen/intervals/v1/intervalsv1connect"
	"github.com/bs-tools/trailrunn.ing/internal/intervals"
	"github.com/bs-tools/trailrunn.ing/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var _ intervalsv1connect.IntervalsServiceHandler = (*Service)(nil)

// syncTimeout bounds a sync the user asked for, which takes a few requests.
const syncTimeout = 30 * time.Second

// maxAPIKeyLength bounds the API keys accepted. intervals.icu's are about
// 25 characters.
const maxAPIKeyLength = 200

// Service implements the IntervalsService.
type Service struct {
	report *errreport.Reporter
	repo   Repository
	syncer *Syncer
}

// NewService creates a Service.
func NewService(report *errreport.Reporter, repo Repository, syncer *Syncer) *Service {
	return &Service{report: report, repo: repo, syncer: syncer}
}

func (s *Service) GetIntervalsConnection(ctx context.Context, req *intervalsv1.GetIntervalsConnectionRequest) (*intervalsv1.GetIntervalsConnectionResponse, error) {
	userID, ok := authn.GetUserID(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	conn, err := s.connection(ctx, userID)
	if err != nil {
		return nil, err
	}
	return intervalsv1.GetIntervalsConnectionResponse_builder{Connection: conn}.Build(), nil
}

func (s *Service) ConnectIntervals(ctx context.Context, req *intervalsv1.ConnectIntervalsRequest) (*intervalsv1.ConnectIntervalsResponse, error) {
	// Connections are credentials, so only the web app's session may set
	// them.
	user, err := authn.GetSessionUser(ctx)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(req.GetApiKey())
	if key == "" || len(key) > maxAPIKeyLength {
		return nil, connect.NewError(connect.CodeInvalidArgument, "api_key is required: copy it from Developer Settings at the bottom of your intervals.icu settings page")
	}
	syncCtx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	if err := s.syncer.Connect(syncCtx, user.ID(), key); err != nil {
		switch {
		case errors.Is(err, ErrInvalidKey):
			return nil, connect.NewError(connect.CodeInvalidArgument, "intervals.icu rejected the API key; copy it again from Developer Settings at the bottom of your intervals.icu settings page")
		case errors.Is(err, intervals.ErrRateLimited):
			return nil, connect.NewError(connect.CodeResourceExhausted, "intervals.icu's rate limit was reached; try again in a few minutes")
		}
		s.report.Report(ctx, "Failed to connect intervals.icu", err)
		return nil, connect.NewError(connect.CodeUnavailable, "failed to reach intervals.icu; try again").WithCause(err)
	}
	conn, err := s.connection(ctx, user.ID())
	if err != nil {
		return nil, err
	}
	return intervalsv1.ConnectIntervalsResponse_builder{Connection: conn}.Build(), nil
}

func (s *Service) SyncIntervals(ctx context.Context, req *intervalsv1.SyncIntervalsRequest) (*intervalsv1.SyncIntervalsResponse, error) {
	userID, ok := authn.GetUserID(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	syncCtx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	if err := s.syncer.SyncUser(syncCtx, userID); err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return nil, connect.NewError(connect.CodeFailedPrecondition, "no intervals.icu account is connected; connect it in the browser on the settings page")
		case errors.Is(err, intervals.ErrUnauthorized):
			return nil, connect.NewError(connect.CodeFailedPrecondition, "intervals.icu rejected the API key; connect intervals.icu again with a new key on the settings page")
		case errors.Is(err, intervals.ErrRateLimited):
			return nil, connect.NewError(connect.CodeResourceExhausted, "intervals.icu's rate limit was reached; the sync is retried within the hour")
		}
		// The sync records what failed in the connection's message, which
		// the response returns.
		s.report.Report(ctx, "Failed to sync intervals.icu, retrying within the hour", err)
	}
	conn, err := s.connection(ctx, userID)
	if err != nil {
		return nil, err
	}
	return intervalsv1.SyncIntervalsResponse_builder{Connection: conn}.Build(), nil
}

func (s *Service) DisconnectIntervals(ctx context.Context, req *intervalsv1.DisconnectIntervalsRequest) (*intervalsv1.DisconnectIntervalsResponse, error) {
	user, err := authn.GetSessionUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.syncer.Disconnect(ctx, user.ID()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, "no intervals.icu account is connected")
		}
		s.report.Report(ctx, "Failed to disconnect intervals.icu", err)
		return nil, connect.NewError(connect.CodeInternal, "failed to disconnect intervals.icu; try again").WithCause(err)
	}
	return &intervalsv1.DisconnectIntervalsResponse{}, nil
}

// connection returns the status of the user's connection.
func (s *Service) connection(ctx context.Context, userID pgtype.UUID) (*intervalsv1.IntervalsConnection, error) {
	conn, err := s.repo.GetIntervalsConnection(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return intervalsv1.IntervalsConnection_builder{}.Build(), nil
	}
	if err != nil {
		s.report.Report(ctx, "Failed to get intervals.icu connection", err)
		return nil, connect.NewError(connect.CodeInternal, "failed to get the intervals.icu connection").WithCause(err)
	}
	b := intervalsv1.IntervalsConnection_builder{
		Connected:           true,
		AthleteName:         conn.AthleteName,
		AthleteId:           conn.AthleteID,
		ZwiftConnected:      conn.ZwiftConnected,
		ZwiftUploadWorkouts: conn.ZwiftUploadWorkouts,
		SyncMessage:         conn.SyncMessage,
	}
	if !conn.SyncTime.IsZero() {
		b.SyncTime = timestamppb.New(conn.SyncTime)
	}
	return b.Build(), nil
}
