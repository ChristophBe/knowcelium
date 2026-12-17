package server

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	ingestionv1 "github.com/ChristophBe/knowcelium/modules/ingestion/api/go/ingestionv1"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/registry"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/secrets"
	"github.com/ChristophBe/knowcelium/platform/go/grpcserver"
)

// registryAdmin checks that the registry is served and the caller is a
// platform admin, and returns the caller.
func (s *Server) registryAdmin(ctx context.Context) (string, error) {
	if s.registry == nil || s.callers == nil {
		return "", status.Error(codes.Unimplemented, "the connector registry is not served")
	}
	return s.platformAdmin(ctx, "Only platform admins can manage connector services")
}

func (s *Server) CreateRegistrationToken(ctx context.Context, req *ingestionv1.CreateRegistrationTokenRequest) (*ingestionv1.CreateRegistrationTokenResponse, error) {
	admin, err := s.registryAdmin(ctx)
	if err != nil {
		return nil, err
	}
	t, raw, err := s.registry.CreateToken(ctx, admin, req.GetLabel(), time.Duration(req.GetTtlSeconds())*time.Second)
	if err != nil {
		return nil, s.registryStatus("create registration token", err)
	}
	return &ingestionv1.CreateRegistrationTokenResponse{Id: t.ID.String(), Token: raw, ExpireTime: timestamppb.New(t.ExpiresAt)}, nil
}

func (s *Server) RevokeRegistrationToken(ctx context.Context, req *ingestionv1.RevokeRegistrationTokenRequest) (*ingestionv1.RevokeRegistrationTokenResponse, error) {
	if _, err := s.registryAdmin(ctx); err != nil {
		return nil, err
	}
	id, err := parseUUID("id", req.GetId())
	if err != nil {
		return nil, err
	}
	if err := s.registry.RevokeToken(ctx, id); err != nil {
		return nil, s.registryStatus("revoke registration token", err)
	}
	return &ingestionv1.RevokeRegistrationTokenResponse{}, nil
}

func (s *Server) ListConnectorServices(ctx context.Context, _ *ingestionv1.ListConnectorServicesRequest) (*ingestionv1.ListConnectorServicesResponse, error) {
	if _, err := s.registryAdmin(ctx); err != nil {
		return nil, err
	}
	list, err := s.registry.ListServices(ctx)
	if err != nil {
		return nil, s.registryStatus("list connector services", err)
	}
	resp := &ingestionv1.ListConnectorServicesResponse{}
	for _, svc := range list {
		resp.Services = append(resp.Services, serviceToProto(svc))
	}
	return resp, nil
}

func (s *Server) ApproveConnectorService(ctx context.Context, req *ingestionv1.ApproveConnectorServiceRequest) (*ingestionv1.ApproveConnectorServiceResponse, error) {
	if _, err := s.registryAdmin(ctx); err != nil {
		return nil, err
	}
	id, err := parseUUID("id", req.GetId())
	if err != nil {
		return nil, err
	}
	svc, err := s.registry.Approve(ctx, id, req.GetAllowHttp())
	if err != nil {
		return nil, s.registryStatus("approve connector service", err)
	}
	return &ingestionv1.ApproveConnectorServiceResponse{Service: serviceToProto(svc)}, nil
}

func (s *Server) RejectConnectorService(ctx context.Context, req *ingestionv1.RejectConnectorServiceRequest) (*ingestionv1.RejectConnectorServiceResponse, error) {
	if _, err := s.registryAdmin(ctx); err != nil {
		return nil, err
	}
	id, err := parseUUID("id", req.GetId())
	if err != nil {
		return nil, err
	}
	svc, err := s.registry.Reject(ctx, id)
	if err != nil {
		return nil, s.registryStatus("reject connector service", err)
	}
	return &ingestionv1.RejectConnectorServiceResponse{Service: serviceToProto(svc)}, nil
}

func (s *Server) RemoveConnectorService(ctx context.Context, req *ingestionv1.RemoveConnectorServiceRequest) (*ingestionv1.RemoveConnectorServiceResponse, error) {
	if _, err := s.registryAdmin(ctx); err != nil {
		return nil, err
	}
	id, err := parseUUID("id", req.GetId())
	if err != nil {
		return nil, err
	}
	if err := s.registry.Remove(ctx, id); err != nil {
		return nil, s.registryStatus("remove connector service", err)
	}
	return &ingestionv1.RemoveConnectorServiceResponse{}, nil
}

func (s *Server) AddConnectorService(ctx context.Context, req *ingestionv1.AddConnectorServiceRequest) (*ingestionv1.AddConnectorServiceResponse, error) {
	admin, err := s.registryAdmin(ctx)
	if err != nil {
		return nil, err
	}
	svc, err := s.registry.Add(ctx, admin, req.GetUrl(), req.GetSecret(), req.GetAllowHttp())
	if err != nil {
		return nil, s.registryStatus("add connector service", err)
	}
	return &ingestionv1.AddConnectorServiceResponse{Service: serviceToProto(svc)}, nil
}

func (s *Server) ListConnectorInstances(ctx context.Context, _ *ingestionv1.ListConnectorInstancesRequest) (*ingestionv1.ListConnectorInstancesResponse, error) {
	if _, err := s.registryAdmin(ctx); err != nil {
		return nil, err
	}
	list, err := s.registry.ListInstances(ctx)
	if err != nil {
		return nil, s.registryStatus("list connector instances", err)
	}
	resp := &ingestionv1.ListConnectorInstancesResponse{}
	for _, i := range list {
		resp.Instances = append(resp.Instances, instanceToProto(i))
	}
	return resp, nil
}

func (s *Server) CreateConnectorInstance(ctx context.Context, req *ingestionv1.CreateConnectorInstanceRequest) (*ingestionv1.CreateConnectorInstanceResponse, error) {
	admin, err := s.registryAdmin(ctx)
	if err != nil {
		return nil, err
	}
	serviceID, err := parseUUID("service_id", req.GetServiceId())
	if err != nil {
		return nil, err
	}
	spec, err := specFromProto(req.GetSpec())
	if err != nil {
		return nil, err
	}
	i, err := s.registry.CreateInstance(ctx, admin, serviceID, spec)
	if err != nil {
		return nil, s.registryStatus("create connector instance", err)
	}
	return &ingestionv1.CreateConnectorInstanceResponse{Instance: instanceToProto(i)}, nil
}

func (s *Server) UpdateConnectorInstance(ctx context.Context, req *ingestionv1.UpdateConnectorInstanceRequest) (*ingestionv1.UpdateConnectorInstanceResponse, error) {
	if _, err := s.registryAdmin(ctx); err != nil {
		return nil, err
	}
	id, err := parseUUID("id", req.GetId())
	if err != nil {
		return nil, err
	}
	spec, err := specFromProto(req.GetSpec())
	if err != nil {
		return nil, err
	}
	i, err := s.registry.UpdateInstance(ctx, id, spec)
	if err != nil {
		return nil, s.registryStatus("update connector instance", err)
	}
	return &ingestionv1.UpdateConnectorInstanceResponse{Instance: instanceToProto(i)}, nil
}

func (s *Server) DeleteConnectorInstance(ctx context.Context, req *ingestionv1.DeleteConnectorInstanceRequest) (*ingestionv1.DeleteConnectorInstanceResponse, error) {
	if _, err := s.registryAdmin(ctx); err != nil {
		return nil, err
	}
	id, err := parseUUID("id", req.GetId())
	if err != nil {
		return nil, err
	}
	if err := s.registry.DeleteInstance(ctx, id); err != nil {
		return nil, s.registryStatus("delete connector instance", err)
	}
	return &ingestionv1.DeleteConnectorInstanceResponse{}, nil
}

func (s *Server) TestConnectorInstance(ctx context.Context, req *ingestionv1.TestConnectorInstanceRequest) (*ingestionv1.TestConnectorInstanceResponse, error) {
	if _, err := s.registryAdmin(ctx); err != nil {
		return nil, err
	}
	var serviceID, instanceID uuid.UUID
	var err error
	switch {
	case req.GetInstanceId() != "":
		instanceID, err = parseUUID("instance_id", req.GetInstanceId())
	case req.GetServiceId() != "":
		serviceID, err = parseUUID("service_id", req.GetServiceId())
	default:
		err = grpcserver.InvalidArgument(grpcserver.Violation("service_id", "Give a service_id, or the instance_id of the instance to test"))
	}
	if err != nil {
		return nil, err
	}
	problems, err := s.registry.Test(ctx, serviceID, instanceID, req.GetSettings().AsMap())
	if err != nil {
		return nil, s.registryStatus("test connector instance", err)
	}
	resp := &ingestionv1.TestConnectorInstanceResponse{Ok: len(problems) == 0}
	for _, p := range problems {
		resp.Problems = append(resp.Problems, &ingestionv1.SettingProblem{Setting: p.Setting, Message: p.Message})
	}
	return resp, nil
}

// ListManagedConnectors returns the instances with their secrets for the
// connector runtime. It is not routed through the gateway (module.yaml,
// internal), so only services on the network reach it.
func (s *Server) ListManagedConnectors(ctx context.Context, _ *ingestionv1.ListManagedConnectorsRequest) (*ingestionv1.ListManagedConnectorsResponse, error) {
	if s.registry == nil {
		return nil, status.Error(codes.Unimplemented, "the connector registry is not served")
	}
	list, err := s.registry.Managed(ctx)
	if err != nil {
		return nil, s.registryStatus("list managed connectors", err)
	}
	resp := &ingestionv1.ListManagedConnectorsResponse{}
	for _, m := range list {
		settings, err := structpb.NewStruct(m.Settings)
		if err != nil {
			return nil, s.toStatus("list managed connectors", err)
		}
		resp.Connectors = append(resp.Connectors, &ingestionv1.ManagedConnector{
			Instance: instanceToProto(m.Instance), ServiceUrl: m.Service.URL, ServiceSecret: m.ServiceSecret, Settings: settings,
			ServiceKind: m.Service.Kind, Complete: m.Service.Complete,
		})
	}
	return resp, nil
}

func parseUUID(field, raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, grpcserver.InvalidArgument(grpcserver.Violation(field, "Invalid id"))
	}
	return id, nil
}

func specFromProto(p *ingestionv1.ConnectorInstanceSpec) (registry.InstanceSpec, error) {
	teams, violations := parseTeamIDs(p.GetTeamIds())
	if len(violations) > 0 {
		return registry.InstanceSpec{}, grpcserver.InvalidArgument(violations...)
	}
	return registry.InstanceSpec{
		Name: p.GetName(), Public: p.GetPublic(), TeamIDs: teams, Sync: p.GetSync(), LiveSearch: p.GetLiveSearch(),
		Interval: p.GetIntervalSeconds(), Settings: p.GetSettings().AsMap(),
	}, nil
}

// registryStatus maps a registry error to a gRPC status. Messages never carry
// settings or secrets.
func (s *Server) registryStatus(op string, err error) error {
	var inv *registry.InvalidError
	switch {
	case errors.As(err, &inv):
		violations := make([]*errdetails.BadRequest_FieldViolation, 0, len(inv.Violations))
		for _, v := range inv.Violations {
			violations = append(violations, grpcserver.Violation(v.Field, v.Description))
		}
		return grpcserver.InvalidArgument(violations...)
	case errors.Is(err, registry.ErrNotFound):
		return status.Error(codes.NotFound, "Not found")
	case errors.Is(err, registry.ErrURLTaken):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, registry.ErrNotPending):
		return failedPrecondition("CONNECTOR_SERVICE_NOT_PENDING", err)
	case errors.Is(err, registry.ErrNotApproved):
		return failedPrecondition("CONNECTOR_SERVICE_NOT_APPROVED", err)
	case errors.Is(err, registry.ErrNoSecretsKey):
		return failedPrecondition("SECRETS_KEY_MISSING", err)
	case errors.Is(err, secrets.ErrDecrypt):
		s.log.Error(op, "error", err)
		return failedPrecondition("SECRETS_UNREADABLE", err)
	}
	return s.toStatus(op, err)
}

func serviceToProto(s registry.Service) *ingestionv1.ConnectorService {
	out := &ingestionv1.ConnectorService{
		Id: s.ID.String(), Name: s.Title, Url: s.URL, Kind: s.Kind, Description: s.Description, Version: s.Version,
		Status: serviceStatus(s.Status), Registered: s.Registered, AllowHttp: s.AllowHTTP,
		Capabilities: s.Capabilities, Complete: s.Complete, CreateTime: timestamppb.New(s.CreatedAt),
	}
	if schema, err := structpb.NewStruct(s.SettingsSchema); err == nil {
		out.SettingsSchema = schema
	}
	if !s.LastSeen.IsZero() {
		out.LastSeenTime = timestamppb.New(s.LastSeen)
	}
	return out
}

func serviceStatus(s registry.Status) ingestionv1.ConnectorServiceStatus {
	switch s {
	case registry.StatusPending:
		return ingestionv1.ConnectorServiceStatus_CONNECTOR_SERVICE_STATUS_PENDING
	case registry.StatusApproved:
		return ingestionv1.ConnectorServiceStatus_CONNECTOR_SERVICE_STATUS_APPROVED
	case registry.StatusRejected:
		return ingestionv1.ConnectorServiceStatus_CONNECTOR_SERVICE_STATUS_REJECTED
	}
	return ingestionv1.ConnectorServiceStatus_CONNECTOR_SERVICE_STATUS_UNSPECIFIED
}

// instanceToProto leaves the secrets out: SecretKeys names them.
func instanceToProto(i registry.Instance) *ingestionv1.ConnectorInstance {
	out := &ingestionv1.ConnectorInstance{
		Id: i.ID.String(), ServiceId: i.ServiceID.String(), Name: i.Name, OwnerId: i.OwnerID, Public: i.Public,
		Sync: i.Sync, LiveSearch: i.LiveSearch, IntervalSeconds: i.Interval, SecretKeys: i.SecretKeys,
		CreateTime: timestamppb.New(i.CreatedAt), UpdateTime: timestamppb.New(i.UpdatedAt),
	}
	for _, t := range i.TeamIDs {
		out.TeamIds = append(out.TeamIds, t.String())
	}
	if settings, err := structpb.NewStruct(i.Settings); err == nil {
		out.Settings = settings
	}
	return out
}
