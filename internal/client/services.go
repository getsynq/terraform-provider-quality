package client

import (
	"buf.build/gen/go/getsynq/api/grpc/go/synq/alerts/services/v2/servicesv2grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/dataproducts/v2/dataproductsv2grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/domains/members/v1/membersv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/domains/v2/domainsv2grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/entities/coordinates/v1/coordinatesv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/entities/entities/v1/entitiesv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/entities/folders/v1/foldersv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/entities/resolve/v1/resolvev1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/integrations/v1/integrationsv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/owners/v1/ownersv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/queries/v1/queriesv1grpc"
	"buf.build/gen/go/getsynq/api/grpc/go/synq/users/v1/usersv1grpc"
)

// The service clients share the connection of c, so they also share its
// interceptors. A service client is cheap to make: make it for each call.

// Owners returns the client of synq.owners.v1.OwnersService.
func (c *Client) Owners() ownersv1grpc.OwnersServiceClient {
	return ownersv1grpc.NewOwnersServiceClient(c.Conn)
}

// Dataproducts returns the client of synq.dataproducts.v2.DataproductsService.
func (c *Client) Dataproducts() dataproductsv2grpc.DataproductsServiceClient {
	return dataproductsv2grpc.NewDataproductsServiceClient(c.Conn)
}

// Domains returns the client of synq.domains.v2.DomainsService.
func (c *Client) Domains() domainsv2grpc.DomainsServiceClient {
	return domainsv2grpc.NewDomainsServiceClient(c.Conn)
}

// DomainMembers returns the client of synq.domains.members.v1.DomainMembersService.
func (c *Client) DomainMembers() membersv1grpc.DomainMembersServiceClient {
	return membersv1grpc.NewDomainMembersServiceClient(c.Conn)
}

// Alerts returns the client of synq.alerts.services.v2.AlertsService.
func (c *Client) Alerts() servicesv2grpc.AlertsServiceClient {
	return servicesv2grpc.NewAlertsServiceClient(c.Conn)
}

// Users returns the client of synq.users.v1.UsersService.
func (c *Client) Users() usersv1grpc.UsersServiceClient {
	return usersv1grpc.NewUsersServiceClient(c.Conn)
}

// Resolve returns the client of synq.entities.resolve.v1.IdentifierResolveService.
func (c *Client) Resolve() resolvev1grpc.IdentifierResolveServiceClient {
	return resolvev1grpc.NewIdentifierResolveServiceClient(c.Conn)
}

// Queries returns the client of synq.queries.v1.QueriesService.
func (c *Client) Queries() queriesv1grpc.QueriesServiceClient {
	return queriesv1grpc.NewQueriesServiceClient(c.Conn)
}

// Coordinates returns the client of synq.entities.coordinates.v1.DatabaseCoordinatesService.
func (c *Client) Coordinates() coordinatesv1grpc.DatabaseCoordinatesServiceClient {
	return coordinatesv1grpc.NewDatabaseCoordinatesServiceClient(c.Conn)
}

// Entities returns the client of synq.entities.entities.v1.EntitiesService.
func (c *Client) Entities() entitiesv1grpc.EntitiesServiceClient {
	return entitiesv1grpc.NewEntitiesServiceClient(c.Conn)
}

// Folders returns the client of synq.entities.folders.v1.FoldersService.
func (c *Client) Folders() foldersv1grpc.FoldersServiceClient {
	return foldersv1grpc.NewFoldersServiceClient(c.Conn)
}

// Integrations returns the client of synq.integrations.v1.IntegrationsService.
func (c *Client) Integrations() integrationsv1grpc.IntegrationsServiceClient {
	return integrationsv1grpc.NewIntegrationsServiceClient(c.Conn)
}
